// Copyright (C) 2015 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package db_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/syncthing/syncthing/lib/db"
	"github.com/syncthing/syncthing/lib/fs"
	"github.com/syncthing/syncthing/lib/protocol"
)

var files, oneFile, firstHalf, secondHalf, changed100, unchanged100 []protocol.FileInfo

func lazyInitBenchFiles() {
	if files != nil {
		return
	}

	files = make([]protocol.FileInfo, 0, 1000)
	for i := 0; i < 1000; i++ {
		files = append(files, protocol.FileInfo{
			Name:    fmt.Sprintf("file%d", i),
			Version: protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: 1000}}},
			Blocks:  genBlocks(i),
		})
	}

	middle := len(files) / 2
	firstHalf = files[:middle]
	secondHalf = files[middle:]
	oneFile = firstHalf[middle-1 : middle]

	unchanged100 := files[100:200]
	changed100 := append([]protocol.FileInfo{}, unchanged100...)
	for i := range changed100 {
		changed100[i].Version = changed100[i].Version.Copy().Update(myID)
	}
}

func getBenchFileSet(b testing.TB) (*db.Lowlevel, *db.FileSet) {
	lazyInitBenchFiles()

	ldb := newLowlevelMemory(b)
	benchS := newFileSet(b, "test)", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	replace(benchS, remoteDevice0, files)
	replace(benchS, protocol.LocalDeviceID, firstHalf)

	return ldb, benchS
}

func BenchmarkReplaceAll(b *testing.B) {
	ldb := newLowlevelMemory(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m := newFileSet(b, "test)", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
		replace(m, protocol.LocalDeviceID, files)
	}

	b.ReportAllocs()
}

func BenchmarkUpdateOneChanged(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	changed := make([]protocol.FileInfo, 1)
	changed[0] = oneFile[0]
	changed[0].Version = changed[0].Version.Copy().Update(myID)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			benchS.Update(protocol.LocalDeviceID, changed)
		} else {
			benchS.Update(protocol.LocalDeviceID, oneFile)
		}
	}

	b.ReportAllocs()
}

func BenchmarkUpdate100Changed(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			benchS.Update(protocol.LocalDeviceID, changed100)
		} else {
			benchS.Update(protocol.LocalDeviceID, unchanged100)
		}
	}

	b.ReportAllocs()
}

func setup10Remotes(benchS *db.FileSet) {
	idBase := remoteDevice1.String()[1:]
	first := 'J'
	for i := 0; i < 10; i++ {
		id, _ := protocol.DeviceIDFromString(fmt.Sprintf("%v%s", first+rune(i), idBase))
		if i%2 == 0 {
			benchS.Update(id, changed100)
		} else {
			benchS.Update(id, unchanged100)
		}
	}
}

func BenchmarkUpdate100Changed10Remotes(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	setup10Remotes(benchS)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			benchS.Update(protocol.LocalDeviceID, changed100)
		} else {
			benchS.Update(protocol.LocalDeviceID, unchanged100)
		}
	}

	b.ReportAllocs()
}

func BenchmarkUpdate100ChangedRemote(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			benchS.Update(remoteDevice0, changed100)
		} else {
			benchS.Update(remoteDevice0, unchanged100)
		}
	}

	b.ReportAllocs()
}

func BenchmarkUpdate100ChangedRemote10Remotes(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			benchS.Update(remoteDevice0, changed100)
		} else {
			benchS.Update(remoteDevice0, unchanged100)
		}
	}

	b.ReportAllocs()
}

func BenchmarkUpdateOneUnchanged(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchS.Update(protocol.LocalDeviceID, oneFile)
	}

	b.ReportAllocs()
}

func BenchmarkNeedHalf(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithNeed(protocol.LocalDeviceID, func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(secondHalf) {
			b.Errorf("wrong length %d != %d", count, len(secondHalf))
		}
	}

	b.ReportAllocs()
}

func BenchmarkNeedHalfRemote(b *testing.B) {
	ldb := newLowlevelMemory(b)
	defer ldb.Close()
	fset := newFileSet(b, "test)", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	replace(fset, remoteDevice0, firstHalf)
	replace(fset, protocol.LocalDeviceID, files)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, fset)
		snap.WithNeed(remoteDevice0, func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(secondHalf) {
			b.Errorf("wrong length %d != %d", count, len(secondHalf))
		}
	}

	b.ReportAllocs()
}

func BenchmarkHave(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithHave(protocol.LocalDeviceID, func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(firstHalf) {
			b.Errorf("wrong length %d != %d", count, len(firstHalf))
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobal(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithGlobal(func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(files) {
			b.Errorf("wrong length %d != %d", count, len(files))
		}
	}

	b.ReportAllocs()
}

func BenchmarkNeedHalfTruncated(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithNeedTruncated(protocol.LocalDeviceID, func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(secondHalf) {
			b.Errorf("wrong length %d != %d", count, len(secondHalf))
		}
	}

	b.ReportAllocs()
}

func BenchmarkHaveTruncated(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithHaveTruncated(protocol.LocalDeviceID, func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(firstHalf) {
			b.Errorf("wrong length %d != %d", count, len(firstHalf))
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalTruncated(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithGlobalTruncated(func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != len(files) {
			b.Errorf("wrong length %d != %d", count, len(files))
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPathOrderChildrenDeepTree(b *testing.B) {
	ldb, benchS := getBenchPathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithGlobalPathOrderChildren("root", func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != benchPathOrderDirectChildren {
			b.Errorf("wrong length %d != %d", count, benchPathOrderDirectChildren)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPrefixDirectChildrenDeepTree(b *testing.B) {
	ldb, benchS := getBenchPathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithPrefixedGlobalTruncated("root", func(fi protocol.FileIntf) bool {
			if benchIsDirectChild(fi.FileName(), "root") {
				count++
			}
			return true
		})
		snap.Release()
		if count != benchPathOrderDirectChildren {
			b.Errorf("wrong length %d != %d", count, benchPathOrderDirectChildren)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPathOrderChildrenLargeTree(b *testing.B) {
	ldb, benchS := getBenchLargePathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithGlobalPathOrderChildren("root", func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != benchLargePathOrderDirectChildren {
			b.Errorf("wrong length %d != %d", count, benchLargePathOrderDirectChildren)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPrefixDirectChildrenLargeTree(b *testing.B) {
	ldb, benchS := getBenchLargePathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithPrefixedGlobalTruncated("root", func(fi protocol.FileIntf) bool {
			if benchIsDirectChild(fi.FileName(), "root") {
				count++
			}
			return true
		})
		snap.Release()
		if count != benchLargePathOrderDirectChildren {
			b.Errorf("wrong length %d != %d", count, benchLargePathOrderDirectChildren)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPathOrderChildrenHugeTree(b *testing.B) {
	ldb, benchS := getBenchHugePathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithGlobalPathOrderChildren("root", func(fi protocol.FileIntf) bool {
			count++
			return true
		})
		snap.Release()
		if count != benchHugePathOrderDirectChildren {
			b.Errorf("wrong length %d != %d", count, benchHugePathOrderDirectChildren)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPrefixDirectChildrenHugeTree(b *testing.B) {
	ldb, benchS := getBenchHugePathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithPrefixedGlobalTruncated("root", func(fi protocol.FileIntf) bool {
			if benchIsDirectChild(fi.FileName(), "root") {
				count++
			}
			return true
		})
		snap.Release()
		if count != benchHugePathOrderDirectChildren {
			b.Errorf("wrong length %d != %d", count, benchHugePathOrderDirectChildren)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPrefixSubtreeLargeTree(b *testing.B) {
	ldb, benchS := getBenchLargePathOrderTreeFileSet(b)
	defer ldb.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		snap := snapshot(b, benchS)
		snap.WithPrefixedGlobalTruncated("root", func(fi protocol.FileIntf) bool {
			if fi.FileName() != "root" {
				count++
			}
			return true
		})
		snap.Release()
		if count != benchLargePathOrderSubtreeEntries {
			b.Errorf("wrong length %d != %d", count, benchLargePathOrderSubtreeEntries)
		}
	}

	b.ReportAllocs()
}

func BenchmarkGlobalPathStatLargeTree(b *testing.B) {
	ldb, benchS := getBenchLargePathOrderTreeFileSet(b)
	defer ldb.Close()
	target := fmt.Sprintf("root/dir-%05d/deep-%05d.txt", benchLargePathOrderDirectDirs-1, benchLargePathOrderFilesPerDir-1)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := snapshot(b, benchS)
		_, ok := snap.GetGlobal(target)
		snap.Release()
		if !ok {
			b.Fatalf("missing %s", target)
		}
	}

	b.ReportAllocs()
}

func BenchmarkNeedCount(b *testing.B) {
	ldb, benchS := getBenchFileSet(b)
	defer ldb.Close()

	benchS.Update(protocol.LocalDeviceID, changed100)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := snapshot(b, benchS)
		_ = snap.NeedSize(protocol.LocalDeviceID)
		snap.Release()
	}

	b.ReportAllocs()
}

const (
	benchPathOrderDirectFiles    = 100
	benchPathOrderDirectDirs     = 100
	benchPathOrderFilesPerDir    = 100
	benchPathOrderDirectChildren = benchPathOrderDirectFiles + benchPathOrderDirectDirs
)

const (
	benchLargePathOrderDirectFiles    = 1000
	benchLargePathOrderDirectDirs     = 1000
	benchLargePathOrderFilesPerDir    = 100
	benchLargePathOrderDirectChildren = benchLargePathOrderDirectFiles + benchLargePathOrderDirectDirs
	benchLargePathOrderSubtreeEntries = benchLargePathOrderDirectFiles + benchLargePathOrderDirectDirs + benchLargePathOrderDirectDirs*benchLargePathOrderFilesPerDir
)

const (
	benchHugePathOrderDirectFiles    = 5000
	benchHugePathOrderDirectDirs     = 5000
	benchHugePathOrderFilesPerDir    = 100
	benchHugePathOrderDirectChildren = benchHugePathOrderDirectFiles + benchHugePathOrderDirectDirs
	benchHugePathOrderSubtreeEntries = benchHugePathOrderDirectFiles + benchHugePathOrderDirectDirs + benchHugePathOrderDirectDirs*benchHugePathOrderFilesPerDir
)

func getBenchPathOrderTreeFileSet(b testing.TB) (*db.Lowlevel, *db.FileSet) {
	ldb := newLowlevelMemory(b)
	benchS := newFileSet(b, "pathorder-tree", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	replace(benchS, protocol.LocalDeviceID, benchPathOrderTreeFiles())
	return ldb, benchS
}

func getBenchLargePathOrderTreeFileSet(b testing.TB) (*db.Lowlevel, *db.FileSet) {
	ldb := newLowlevelMemory(b)
	benchS := newFileSet(b, "pathorder-large-tree", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	replace(benchS, protocol.LocalDeviceID, benchLargePathOrderTreeFiles())
	return ldb, benchS
}

func getBenchHugePathOrderTreeFileSet(b testing.TB) (*db.Lowlevel, *db.FileSet) {
	ldb := newLowlevelMemory(b)
	benchS := newFileSet(b, "pathorder-huge-tree", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	replace(benchS, protocol.LocalDeviceID, benchHugePathOrderTreeFiles())
	return ldb, benchS
}

func benchPathOrderTreeFiles() fileList {
	return benchPathOrderTreeFilesFor(benchPathOrderDirectFiles, benchPathOrderDirectDirs, benchPathOrderFilesPerDir, 1000, 2000)
}

func benchLargePathOrderTreeFiles() fileList {
	return benchPathOrderTreeFilesFor(benchLargePathOrderDirectFiles, benchLargePathOrderDirectDirs, benchLargePathOrderFilesPerDir, 10000, 20000)
}

func benchHugePathOrderTreeFiles() fileList {
	return benchPathOrderTreeFilesFor(benchHugePathOrderDirectFiles, benchHugePathOrderDirectDirs, benchHugePathOrderFilesPerDir, 100000, 200000)
}

func benchPathOrderTreeFilesFor(directFiles, directDirs, filesPerDir, dirVersionBase, fileVersionBase int) fileList {
	files := make(fileList, 0, 1+directFiles+directDirs*(filesPerDir+1))
	files = append(files, protocol.FileInfo{
		Name:    "root",
		Type:    protocol.FileInfoTypeDirectory,
		Version: protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: 1}}},
	})
	for i := 0; i < directFiles; i++ {
		files = append(files, protocol.FileInfo{
			Name:    fmt.Sprintf("root/file-%05d.txt", i),
			Version: protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: uint64(i + 2)}}},
		})
	}
	for dir := 0; dir < directDirs; dir++ {
		files = append(files, protocol.FileInfo{
			Name:    fmt.Sprintf("root/dir-%05d", dir),
			Type:    protocol.FileInfoTypeDirectory,
			Version: protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: uint64(dir + dirVersionBase)}}},
		})
		for file := 0; file < filesPerDir; file++ {
			files = append(files, protocol.FileInfo{
				Name:    fmt.Sprintf("root/dir-%05d/deep-%05d.txt", dir, file),
				Version: protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: uint64(dir*filesPerDir + file + fileVersionBase)}}},
			})
		}
	}
	return files
}

func benchIsDirectChild(name, dir string) bool {
	if name == dir {
		return false
	}
	prefix := dir + "/"
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	return !strings.Contains(strings.TrimPrefix(name, prefix), "/")
}
