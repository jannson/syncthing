// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package db

import (
	"fmt"
	"sort"

	"github.com/syncthing/syncthing/lib/pathorder"
	"github.com/syncthing/syncthing/lib/protocol"
)

type globalPathOrderCheckResult struct {
	GlobalVisible int
	IndexVisible  int
	Missing       []string
	Extra         []string
	Mismatched    []string
}

type GlobalPathOrderHealth struct {
	State           string
	Reason          string
	GlobalVisible   int
	IndexVisible    int
	Missing         int
	Extra           int
	Mismatched      int
	RepairAttempted bool
	Rebuilt         int
	ErrorClass      string
}

func (r globalPathOrderCheckResult) OK() bool {
	return len(r.Missing) == 0 && len(r.Extra) == 0 && len(r.Mismatched) == 0
}

func (r globalPathOrderCheckResult) Health(rebuilt int) GlobalPathOrderHealth {
	health := GlobalPathOrderHealth{
		State:         "healthy",
		GlobalVisible: r.GlobalVisible,
		IndexVisible:  r.IndexVisible,
		Missing:       len(r.Missing),
		Extra:         len(r.Extra),
		Mismatched:    len(r.Mismatched),
		Rebuilt:       rebuilt,
	}
	if !r.OK() {
		health.State = "missing_or_stale"
		health.RepairAttempted = true
		health.Reason = fmt.Sprintf("pathorder index repaired from stale state: missing=%d extra=%d mismatched=%d", len(r.Missing), len(r.Extra), len(r.Mismatched))
	}
	return health
}

func (db *Lowlevel) checkRepairGlobalPathOrder(folder []byte) (globalPathOrderCheckResult, int, error) {
	ro, err := db.newReadOnlyTransaction()
	if err != nil {
		return globalPathOrderCheckResult{}, 0, err
	}
	result, err := ro.checkGlobalPathOrder(folder)
	ro.close()
	if err != nil {
		return globalPathOrderCheckResult{}, 0, err
	}
	if result.OK() {
		return result, 0, nil
	}

	t, err := db.newReadWriteTransaction()
	if err != nil {
		return result, 0, err
	}
	defer t.close()

	rebuilt, err := t.rebuildGlobalPathOrder(folder)
	if err != nil {
		return result, 0, err
	}
	if err := t.Commit(); err != nil {
		return result, 0, err
	}
	return result, rebuilt, nil
}

func globalPathOrderEntry(file protocol.FileIntf) pathorder.Entry {
	return pathorder.Entry{
		Path: file.FileName(),
		Kind: globalPathOrderKind(file),
	}
}

func globalPathOrderKind(file protocol.FileIntf) pathorder.Kind {
	switch {
	case file.IsDirectory():
		return pathorder.KindDirectory
	case file.IsSymlink():
		return pathorder.KindSymlink
	default:
		return pathorder.KindFile
	}
}

func globalPathOrderVisible(file protocol.FileIntf) bool {
	return !file.IsDeleted() && (!file.IsInvalid() || file.MustRescan())
}

func globalPathOrderTruncated(file protocol.FileIntf) FileInfoTruncated {
	switch f := file.(type) {
	case FileInfoTruncated:
		return f
	case protocol.FileInfo:
		return FileInfoTruncated{
			Name:          f.Name,
			Size:          f.Size,
			ModifiedS:     f.ModifiedS,
			ModifiedBy:    f.ModifiedBy,
			Version:       f.Version,
			Sequence:      f.Sequence,
			SymlinkTarget: f.SymlinkTarget,
			BlocksHash:    f.BlocksHash,
			Type:          f.Type,
			Permissions:   f.Permissions,
			ModifiedNs:    f.ModifiedNs,
			RawBlockSize:  f.RawBlockSize,
			LocalFlags:    f.LocalFlags,
			VersionHash:   f.VersionHash,
			Deleted:       f.Deleted,
			RawInvalid:    f.RawInvalid,
			NoPermissions: f.NoPermissions,
		}
	default:
		modTime := file.ModTime()
		return FileInfoTruncated{
			Name:          file.FileName(),
			Size:          file.FileSize(),
			ModifiedS:     modTime.Unix(),
			ModifiedBy:    file.FileModifiedBy(),
			Version:       file.FileVersion(),
			Sequence:      file.SequenceNo(),
			Type:          file.FileType(),
			Permissions:   file.FilePermissions(),
			ModifiedNs:    modTime.Nanosecond(),
			RawBlockSize:  file.BlockSize(),
			LocalFlags:    file.FileLocalFlags(),
			Deleted:       file.IsDeleted(),
			RawInvalid:    file.IsInvalid() && file.FileLocalFlags()&protocol.LocalInvalidFlags == 0,
			NoPermissions: !file.HasPermissionBits(),
		}
	}
}

func (t readWriteTransaction) putGlobalPathOrder(keyBuf, folder []byte, file protocol.FileIntf) ([]byte, error) {
	if !globalPathOrderVisible(file) {
		return t.deleteGlobalPathOrderByNameClasses(keyBuf, folder, []byte(file.FileName()))
	}
	keyBuf, err := t.keyer.GenerateGlobalPathOrderKey(keyBuf, folder, globalPathOrderEntry(file))
	if err != nil {
		return nil, err
	}
	truncated := globalPathOrderTruncated(file)
	bs, err := truncated.Marshal()
	if err != nil {
		return nil, err
	}
	return keyBuf, t.Put(keyBuf, bs)
}

func (t readWriteTransaction) deleteGlobalPathOrderByFile(keyBuf, folder []byte, file protocol.FileIntf) ([]byte, error) {
	return t.deleteGlobalPathOrderByNameClasses(keyBuf, folder, []byte(file.FileName()))
}

func (t readWriteTransaction) deleteGlobalPathOrderByNameClasses(keyBuf, folder, name []byte) ([]byte, error) {
	for _, kind := range []pathorder.Kind{pathorder.KindFile, pathorder.KindDirectory} {
		var err error
		keyBuf, err = t.keyer.GenerateGlobalPathOrderKey(keyBuf, folder, pathorder.Entry{
			Path: string(name),
			Kind: kind,
		})
		if err != nil {
			return nil, err
		}
		if err := t.Delete(keyBuf); err != nil {
			return nil, err
		}
	}
	return keyBuf, nil
}

func (t readWriteTransaction) rebuildGlobalPathOrder(folder []byte) (int, error) {
	prefix, err := t.globalPathOrderFolderPrefix(folder)
	if err != nil {
		return 0, err
	}
	if err := t.deleteKeyPrefix(prefix); err != nil {
		return 0, err
	}

	var keyBuf []byte
	count := 0
	err = t.withGlobal(folder, nil, true, func(file protocol.FileIntf) bool {
		if !globalPathOrderVisible(file) {
			return true
		}
		keyBuf, err = t.putGlobalPathOrder(keyBuf, folder, file)
		if err != nil {
			return false
		}
		count++
		return true
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (t readOnlyTransaction) checkGlobalPathOrder(folder []byte) (globalPathOrderCheckResult, error) {
	global := make(map[string]string)
	err := t.withGlobal(folder, nil, true, func(file protocol.FileIntf) bool {
		if globalPathOrderVisible(file) {
			global[globalPathOrderCheckKey(globalPathOrderEntry(file))] = globalPathOrderSummary(file)
		}
		return true
	})
	if err != nil {
		return globalPathOrderCheckResult{}, err
	}

	result := globalPathOrderCheckResult{}
	index := make(map[string]string)
	err = t.withGlobalPathOrder(folder, func(keyPath pathorder.KeyPath, file FileInfoTruncated) bool {
		if globalPathOrderVisible(file) {
			key := globalPathOrderCheckKey(pathorder.Entry{
				Path: file.FileName(),
				Kind: globalPathOrderKind(file),
			})
			if pathorder.NormalizePath(file.Name) != keyPath.Path || pathorder.KindClass(globalPathOrderKind(file)) != keyPath.Class {
				resultKey := globalPathOrderCheckKeyPath(keyPath)
				result.Mismatched = append(result.Mismatched, resultKey)
			}
			index[key] = globalPathOrderSummary(file)
		}
		return true
	})
	if err != nil {
		return globalPathOrderCheckResult{}, err
	}

	result.GlobalVisible = len(global)
	result.IndexVisible = len(index)
	for key, globalSummary := range global {
		indexSummary, ok := index[key]
		if !ok {
			result.Missing = append(result.Missing, key)
			continue
		}
		if indexSummary != globalSummary {
			result.Mismatched = append(result.Mismatched, key)
		}
	}
	for key := range index {
		if _, ok := global[key]; !ok {
			result.Extra = append(result.Extra, key)
		}
	}
	sort.Strings(result.Missing)
	sort.Strings(result.Extra)
	sort.Strings(result.Mismatched)
	return result, nil
}

func (t readOnlyTransaction) withGlobalPathOrder(folder []byte, fn func(pathorder.KeyPath, FileInfoTruncated) bool) error {
	prefix, err := t.globalPathOrderFolderPrefix(folder)
	if err != nil {
		return err
	}
	dbi, err := t.NewPrefixIterator(prefix)
	if err != nil {
		return err
	}
	defer dbi.Release()

	for dbi.Next() {
		keyPath, err := pathorder.ParseSortableKey(dbi.Key(), pathorder.KeyOptions{Prefix: prefix})
		if err != nil {
			return err
		}
		var file FileInfoTruncated
		if err := file.Unmarshal(dbi.Value()); err != nil {
			return err
		}
		if !fn(keyPath, file) {
			return nil
		}
	}
	return dbi.Error()
}

func (t readOnlyTransaction) globalPathOrderFolderPrefix(folder []byte) ([]byte, error) {
	key, err := t.keyer.GenerateGlobalPathOrderKey(nil, folder, pathorder.Entry{})
	if err != nil {
		return nil, err
	}
	return key.WithoutPath(), nil
}

func (t readOnlyTransaction) withGlobalPathOrderChildren(folder, dir []byte, fn Iterator) error {
	dirEntry := pathorder.Entry{Path: string(dir), Kind: pathorder.KindDirectory}
	key, err := t.keyer.GenerateGlobalPathOrderDirPrefix(nil, folder, dirEntry)
	if err != nil {
		return err
	}
	dbi, err := t.NewPrefixIterator(key)
	if err != nil {
		return err
	}
	defer dbi.Release()

	started := false
	for dbi.Next() {
		var file FileInfoTruncated
		if err := file.Unmarshal(dbi.Value()); err != nil {
			return err
		}
		if !globalPathOrderVisible(file) {
			continue
		}
		child := globalPathOrderEntry(file)
		if !pathorder.IsDirectChild(child, dirEntry) {
			if started && pathorder.IsInSubtree(child, dirEntry) {
				return nil
			}
			continue
		}
		started = true
		if !fn(file) {
			return nil
		}
	}
	return dbi.Error()
}

func globalPathOrderCheckKey(entry pathorder.Entry) string {
	entry = pathorder.NormalizeEntry(entry)
	class := byte('f')
	if pathorder.KindClass(entry.Kind) == pathorder.ClassDirectory {
		class = 'd'
	}
	return fmt.Sprintf("%s\x00%c", entry.Path, class)
}

func globalPathOrderCheckKeyPath(keyPath pathorder.KeyPath) string {
	class := byte('f')
	if keyPath.Class == pathorder.ClassDirectory {
		class = 'd'
	}
	return fmt.Sprintf("%s\x00%c", pathorder.NormalizePath(keyPath.Path), class)
}

func globalPathOrderSummary(file protocol.FileIntf) string {
	return fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%v\x00%d\x00%d\x00%d",
		file.FileName(),
		file.FileType(),
		file.FileSize(),
		file.SequenceNo(),
		file.FileVersion(),
		file.FilePermissions(),
		file.FileLocalFlags(),
		file.FileModifiedBy(),
	)
}
