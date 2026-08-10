// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package db

import (
	"reflect"
	"testing"
	"time"

	"github.com/syncthing/syncthing/lib/fs"
	"github.com/syncthing/syncthing/lib/pathorder"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestGlobalPathOrderChildrenStopsBeforeDeepDescendants(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	entries := []protocol.FileInfo{
		globalPathOrderFileInfo("a", protocol.FileInfoTypeDirectory, time.Unix(1, 0)),
		globalPathOrderFileInfo("a/file.txt", protocol.FileInfoTypeFile, time.Unix(2, 0)),
		globalPathOrderFileInfo("a/link", protocol.FileInfoTypeSymlink, time.Unix(3, 0)),
		globalPathOrderFileInfo("a/special", protocol.FileInfoTypeFile, time.Unix(4, 0)),
		globalPathOrderFileInfo("a/dir", protocol.FileInfoTypeDirectory, time.Unix(5, 0)),
		globalPathOrderFileInfo("a/z-later", protocol.FileInfoTypeDirectory, time.Unix(6, 0)),
		globalPathOrderFileInfo("a/dir/deep.txt", protocol.FileInfoTypeFile, time.Unix(7, 0)),
		globalPathOrderFileInfo("b/file.txt", protocol.FileInfoTypeFile, time.Unix(8, 0)),
	}

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	for _, entry := range entries {
		keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, entry)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer ro.close()

	var got []string
	err = ro.withGlobalPathOrderChildren(folder, []byte("a"), func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"a/file.txt", "a/link", "a/special", "a/dir", "a/z-later"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderRootChildrenStopsBeforeDeepDescendants(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	entries := []protocol.FileInfo{
		globalPathOrderFileInfo("a.txt", protocol.FileInfoTypeFile, time.Unix(1, 0)),
		globalPathOrderFileInfo("b.txt", protocol.FileInfoTypeFile, time.Unix(2, 0)),
		globalPathOrderFileInfo("dir", protocol.FileInfoTypeDirectory, time.Unix(3, 0)),
		globalPathOrderFileInfo("zdir", protocol.FileInfoTypeDirectory, time.Unix(4, 0)),
		globalPathOrderFileInfo("dir/deep.txt", protocol.FileInfoTypeFile, time.Unix(5, 0)),
	}

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	for _, entry := range entries {
		keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, entry)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer ro.close()

	var got []string
	err = ro.withGlobalPathOrderChildren(folder, nil, func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"a.txt", "b.txt", "dir", "zdir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("root children = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderDeletesBothFileAndDirectoryClasses(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	file := globalPathOrderFileInfo("a/conflict", protocol.FileInfoTypeFile, time.Unix(1, 0))
	dir := globalPathOrderFileInfo("a/conflict", protocol.FileInfoTypeDirectory, time.Unix(2, 0))

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	if keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, file); err != nil {
		t.Fatal(err)
	}
	if keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, dir); err != nil {
		t.Fatal(err)
	}
	if keyBuf, err = txn.deleteGlobalPathOrderByNameClasses(keyBuf, folder, []byte("a/conflict")); err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer ro.close()

	var got []string
	err = ro.withGlobalPathOrderChildren(folder, []byte("a"), func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("children = %#v, want empty", got)
	}
}

func TestGlobalPathOrderSkipsDeletedAndInvalid(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	deleted := globalPathOrderFileInfo("a/deleted.txt", protocol.FileInfoTypeFile, time.Unix(1, 0))
	deleted.Deleted = true
	invalid := globalPathOrderFileInfo("a/invalid.txt", protocol.FileInfoTypeFile, time.Unix(2, 0))
	invalid.RawInvalid = true
	visible := globalPathOrderFileInfo("a/visible.txt", protocol.FileInfoTypeFile, time.Unix(3, 0))

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	for _, entry := range []protocol.FileInfo{deleted, invalid, visible} {
		keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, entry)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer ro.close()

	var got []string
	err = ro.withGlobalPathOrderChildren(folder, []byte("a"), func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/visible.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderIncludesMustRescanLiveEntries(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	mustRescan := globalPathOrderFileInfo("a/hidden-missing.txt", protocol.FileInfoTypeFile, time.Unix(1, 0))
	mustRescan.LocalFlags = protocol.FlagLocalMustRescan

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := txn.putGlobalPathOrder(nil, folder, mustRescan); err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer ro.close()

	var got []string
	err = ro.withGlobalPathOrderChildren(folder, []byte("a"), func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a/hidden-missing.txt"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderMaintainedByFileSetUpdate(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	files := fileList{
		globalPathOrderFileInfo("a", protocol.FileInfoTypeDirectory, time.Unix(1, 0)),
		globalPathOrderFileInfo("a/file.txt", protocol.FileInfoTypeFile, time.Unix(2, 0)),
		globalPathOrderFileInfo("a/dir", protocol.FileInfoTypeDirectory, time.Unix(3, 0)),
		globalPathOrderFileInfo("a/dir/deep.txt", protocol.FileInfoTypeFile, time.Unix(4, 0)),
	}
	for i := range files {
		files[i].Version = protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: uint64(i + 1)}}}
		files[i].Sequence = int64(i + 1)
	}

	set := newFileSet(t, "folder", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	set.Update(protocol.LocalDeviceID, files)

	got := globalPathOrderSnapshotChildren(t, set, "a")
	want := []string{"a/file.txt", "a/dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children after update = %#v, want %#v", got, want)
	}

	deleted := files[1]
	deleted.Deleted = true
	deleted.Version = deleted.Version.Update(myID)
	deleted.Sequence = 10
	set.Update(protocol.LocalDeviceID, []protocol.FileInfo{deleted})

	got = globalPathOrderSnapshotChildren(t, set, "a")
	want = []string{"a/dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children after delete = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderCheckDetectsMissingExtraAndMismatch(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	files := globalPathOrderTestFiles()
	set := newFileSet(t, string(folder), fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	set.Update(protocol.LocalDeviceID, files)

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	keyBuf, err = txn.deleteGlobalPathOrderByFile(keyBuf, folder, files[1])
	if err != nil {
		t.Fatal(err)
	}
	keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, globalPathOrderFileInfo("a/extra.txt", protocol.FileInfoTypeFile, time.Unix(9, 0)))
	if err != nil {
		t.Fatal(err)
	}
	keyBuf, err = txn.deleteGlobalPathOrderByFile(keyBuf, folder, files[2])
	if err != nil {
		t.Fatal(err)
	}
	wrongKey, err := txn.keyer.GenerateGlobalPathOrderKey(keyBuf, folder, pathorder.Entry{Path: "a/wrong-key.txt", Kind: pathorder.KindDirectory})
	if err != nil {
		t.Fatal(err)
	}
	wrongValue := globalPathOrderTruncated(files[2])
	bs, err := wrongValue.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err := txn.Put(wrongKey, bs); err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	result, err := ro.checkGlobalPathOrder(folder)
	if err != nil {
		t.Fatal(err)
	}
	ro.close()

	if result.OK() {
		t.Fatalf("check result OK, want corruption: %#v", result)
	}
	if !containsString(result.Missing, globalPathOrderCheckKey(globalPathOrderEntry(files[1]))) {
		t.Fatalf("missing = %#v, want %q", result.Missing, globalPathOrderCheckKey(globalPathOrderEntry(files[1])))
	}
	if !containsString(result.Extra, globalPathOrderCheckKey(pathorder.Entry{Path: "a/extra.txt", Kind: pathorder.KindFile})) {
		t.Fatalf("extra = %#v, want a/extra.txt", result.Extra)
	}
	if !containsString(result.Mismatched, globalPathOrderCheckKey(pathorder.Entry{Path: "a/wrong-key.txt", Kind: pathorder.KindDirectory})) {
		t.Fatalf("mismatched = %#v, want a/wrong-key.txt", result.Mismatched)
	}
}

func TestGlobalPathOrderRebuildRestoresIndex(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	files := globalPathOrderTestFiles()
	set := newFileSet(t, string(folder), fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	set.Update(protocol.LocalDeviceID, files)

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	keyBuf, err = txn.deleteGlobalPathOrderByFile(keyBuf, folder, files[1])
	if err != nil {
		t.Fatal(err)
	}
	keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, globalPathOrderFileInfo("a/extra.txt", protocol.FileInfoTypeFile, time.Unix(9, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	txn, err = ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	count, err := txn.rebuildGlobalPathOrder(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()
	if count != len(files) {
		t.Fatalf("rebuilt %d entries, want %d", count, len(files))
	}

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	result, err := ro.checkGlobalPathOrder(folder)
	if err != nil {
		t.Fatal(err)
	}
	ro.close()
	if !result.OK() {
		t.Fatalf("check after rebuild = %#v, want OK", result)
	}
	got := globalPathOrderSnapshotChildren(t, set, "a")
	want := []string{"a/file.txt", "a/dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children after rebuild = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderRepairedByMetadataCheck(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	folder := []byte("folder")
	files := globalPathOrderTestFiles()
	set := newFileSet(t, string(folder), fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	set.Update(protocol.LocalDeviceID, files)

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	keyBuf, err = txn.deleteGlobalPathOrderByFile(keyBuf, folder, files[1])
	if err != nil {
		t.Fatal(err)
	}
	keyBuf, err = txn.putGlobalPathOrder(keyBuf, folder, globalPathOrderFileInfo("a/extra.txt", protocol.FileInfoTypeFile, time.Unix(9, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	if _, err := ldb.getMetaAndCheck(string(folder)); err != nil {
		t.Fatal(err)
	}

	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	result, err := ro.checkGlobalPathOrder(folder)
	if err != nil {
		t.Fatal(err)
	}
	ro.close()
	if !result.OK() {
		t.Fatalf("check after metadata repair = %#v, want OK", result)
	}
	got := globalPathOrderSnapshotChildren(t, set, "a")
	want := []string{"a/file.txt", "a/dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children after metadata repair = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderRepairedByFileSet(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	files := globalPathOrderTestFiles()
	set := newFileSet(t, "folder", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	set.Update(protocol.LocalDeviceID, files)

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	keyBuf, err = txn.deleteGlobalPathOrderByFile(keyBuf, []byte(set.folder), files[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	if err := set.RepairGlobalPathOrderIndex(); err != nil {
		t.Fatal(err)
	}

	got := globalPathOrderSnapshotChildren(t, set, "a")
	want := []string{"a/file.txt", "a/dir"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("children after fileset repair = %#v, want %#v", got, want)
	}
}

func TestGlobalPathOrderHealthReportsRepair(t *testing.T) {
	ldb := newLowlevelMemory(t)
	defer ldb.Close()

	files := globalPathOrderTestFiles()
	set := newFileSet(t, "folder", fs.NewFilesystem(fs.FilesystemTypeBasic, "."), ldb)
	set.Update(protocol.LocalDeviceID, files)

	txn, err := ldb.newReadWriteTransaction()
	if err != nil {
		t.Fatal(err)
	}
	var keyBuf []byte
	keyBuf, err = txn.deleteGlobalPathOrderByFile(keyBuf, []byte(set.folder), files[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := txn.Commit(); err != nil {
		t.Fatal(err)
	}
	txn.close()

	health := set.GlobalPathOrderHealth()
	if health.State != "missing_or_stale" || !health.RepairAttempted || health.Missing != 1 || health.Rebuilt == 0 {
		t.Fatalf("health = %#v", health)
	}

	healthy := set.GlobalPathOrderHealth()
	if healthy.State != "healthy" || healthy.RepairAttempted {
		t.Fatalf("healthy after repair = %#v", healthy)
	}
}

func globalPathOrderChildren(t *testing.T, ldb *Lowlevel, folder, dir []byte) []string {
	t.Helper()
	ro, err := ldb.newReadOnlyTransaction()
	if err != nil {
		t.Fatal(err)
	}
	defer ro.close()

	var got []string
	err = ro.withGlobalPathOrderChildren(folder, dir, func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func globalPathOrderSnapshotChildren(t *testing.T, set *FileSet, dir string) []string {
	t.Helper()
	snap := snapshot(t, set)
	defer snap.Release()

	var got []string
	snap.WithGlobalPathOrderChildren(dir, func(file protocol.FileIntf) bool {
		got = append(got, file.FileName())
		return true
	})
	return got
}

func globalPathOrderFileInfo(name string, typ protocol.FileInfoType, modTime time.Time) protocol.FileInfo {
	return protocol.FileInfo{
		Name:       name,
		Type:       typ,
		Size:       1,
		ModifiedS:  modTime.Unix(),
		ModifiedNs: modTime.Nanosecond(),
		Version:    protocol.Vector{Counters: []protocol.Counter{{ID: 1, Value: 1}}},
	}
}

func globalPathOrderTestFiles() fileList {
	files := fileList{
		globalPathOrderFileInfo("a", protocol.FileInfoTypeDirectory, time.Unix(1, 0)),
		globalPathOrderFileInfo("a/file.txt", protocol.FileInfoTypeFile, time.Unix(2, 0)),
		globalPathOrderFileInfo("a/dir", protocol.FileInfoTypeDirectory, time.Unix(3, 0)),
		globalPathOrderFileInfo("a/dir/deep.txt", protocol.FileInfoTypeFile, time.Unix(4, 0)),
	}
	for i := range files {
		files[i].Version = protocol.Vector{Counters: []protocol.Counter{{ID: myID, Value: uint64(i + 1)}}}
		files[i].Sequence = int64(i + 1)
	}
	return files
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
