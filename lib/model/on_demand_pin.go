// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/scanner"
)

type onDemandPinStatus int

const (
	onDemandPinStatusUnknown onDemandPinStatus = iota
	onDemandPinStatusUnpinned
	onDemandPinStatusPinned
	onDemandPinStatusAvailable
	onDemandPinStatusError
)

type OnDemandCommitResult struct {
	Operation     string
	Path          string
	OldPath       string
	NewPath       string
	State         string
	Confirmed     bool
	LocalRevision string
	LocalSequence int64
	Reason        string
}

type OnDemandCommitRequest struct {
	Operation          string
	Path               string
	OldPath            string
	NewPath            string
	BaseRevision       string
	ExpectedSize       int64
	ExpectedSizeSet    bool
	ExpectedModTimeNS  int64
	ExpectedModTimeSet bool
	MetadataOnly       bool
	IsDir              bool
}

func (s onDemandPinStatus) String() string {
	switch s {
	case onDemandPinStatusUnpinned:
		return "unpinned"
	case onDemandPinStatusPinned:
		return "pinned"
	case onDemandPinStatusAvailable:
		return "available"
	case onDemandPinStatusError:
		return "error"
	default:
		return "unknown"
	}
}

type onDemandPinRegistry struct {
	mut    sync.RWMutex
	status map[string]map[string]onDemandPinStatus
}

func newOnDemandPinRegistry() *onDemandPinRegistry {
	return &onDemandPinRegistry{
		status: make(map[string]map[string]onDemandPinStatus),
	}
}

func (r *onDemandPinRegistry) Pin(folder, name string) {
	if r == nil {
		return
	}
	r.setStatus(folder, name, onDemandPinStatusPinned)
}

func (r *onDemandPinRegistry) Status(folder, name string) onDemandPinStatus {
	if r == nil {
		return onDemandPinStatusUnknown
	}
	if folder == "" || name == "" {
		return onDemandPinStatusUnknown
	}

	name = cleanOnDemandRegistryName(name)

	r.mut.RLock()
	defer r.mut.RUnlock()

	folderStatus, ok := r.status[folder]
	if !ok {
		return onDemandPinStatusUnpinned
	}
	status, ok := folderStatus[name]
	if !ok {
		return onDemandPinStatusUnpinned
	}
	return status
}

func (r *onDemandPinRegistry) setStatus(folder, name string, status onDemandPinStatus) {
	if r == nil {
		return
	}
	if folder == "" || name == "" {
		return
	}

	name = cleanOnDemandRegistryName(name)

	r.mut.Lock()
	defer r.mut.Unlock()

	folderStatus, ok := r.status[folder]
	if !ok {
		folderStatus = make(map[string]onDemandPinStatus)
		r.status[folder] = folderStatus
	}
	folderStatus[name] = status
}

func (r *onDemandPinRegistry) folderPolicy(folder string) onDemandPullPolicy {
	return onDemandFolderPinPolicy{registry: r, folder: folder}
}

func cleanOnDemandRegistryName(name string) string {
	return path.Clean(filepath.ToSlash(strings.TrimSpace(name)))
}

type onDemandFolderPinPolicy struct {
	registry *onDemandPinRegistry
	folder   string
}

func (p onDemandFolderPinPolicy) ShouldPull(name string) bool {
	if p.registry == nil {
		return false
	}
	return p.registry.Status(p.folder, name) == onDemandPinStatusPinned
}

type onDemandDeleteIntentRegistry struct {
	mut     sync.Mutex
	intents map[string]map[string]struct{}
}

func newOnDemandDeleteIntentRegistry() *onDemandDeleteIntentRegistry {
	return &onDemandDeleteIntentRegistry{
		intents: make(map[string]map[string]struct{}),
	}
}

func (r *onDemandDeleteIntentRegistry) Add(folder, name string) {
	if r == nil || folder == "" || name == "" {
		return
	}
	name = cleanOnDemandRegistryName(name)

	r.mut.Lock()
	defer r.mut.Unlock()

	folderIntents, ok := r.intents[folder]
	if !ok {
		folderIntents = make(map[string]struct{})
		r.intents[folder] = folderIntents
	}
	folderIntents[name] = struct{}{}
}

func (r *onDemandDeleteIntentRegistry) Consume(folder, name string) bool {
	if r == nil || folder == "" || name == "" {
		return false
	}
	name = cleanOnDemandRegistryName(name)

	r.mut.Lock()
	defer r.mut.Unlock()

	folderIntents, ok := r.intents[folder]
	if !ok {
		return false
	}
	if _, ok := folderIntents[name]; !ok {
		return false
	}
	delete(folderIntents, name)
	if len(folderIntents) == 0 {
		delete(r.intents, folder)
	}
	return true
}

func (r *onDemandDeleteIntentRegistry) folderPolicy(folder string) deleteIntentPolicy {
	return onDemandFolderDeleteIntentPolicy{registry: r, folder: folder}
}

type onDemandFolderDeleteIntentPolicy struct {
	registry *onDemandDeleteIntentRegistry
	folder   string
}

func (p onDemandFolderDeleteIntentPolicy) ShouldDelete(name string) bool {
	if p.registry == nil || p.folder == "" || name == "" {
		return false
	}
	return p.registry.Consume(p.folder, name)
}

func (m *model) OnDemandPin(folder, file string) string {
	if m == nil || m.onDemandPins == nil {
		return onDemandPinStatusUnknown.String()
	}

	m.onDemandPins.Pin(folder, file)
	if m.folderRunners != nil {
		m.fmut.RLock()
		runner := m.folderRunners[folder]
		m.fmut.RUnlock()
		if runner != nil {
			runner.SchedulePull()
		}
	}
	return m.onDemandPins.Status(folder, file).String()
}

func (m *model) OnDemandPinStatus(folder, file string) string {
	if m == nil || m.onDemandPins == nil {
		return onDemandPinStatusUnknown.String()
	}

	return m.onDemandPins.Status(folder, file).String()
}

func (m *model) OnDemandCommitCreated(folder, file string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "created", Path: file})
}

func (m *model) OnDemandCommitWritten(folder, file string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "written", Path: file})
}

func (m *model) OnDemandCommitMkdir(folder, dir string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "mkdir", Path: dir})
}

func (m *model) OnDemandCommitRenamed(folder, oldFile, newFile string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "renamed", OldPath: oldFile, NewPath: newFile})
}

func (m *model) OnDemandCommitMoved(folder, oldFile, newFile string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "moved", OldPath: oldFile, NewPath: newFile})
}

func (m *model) OnDemandCommitMaterialized(folder, file string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "materialized", Path: file})
}

func (m *model) OnDemandCommit(folder string, req OnDemandCommitRequest) (OnDemandCommitResult, error) {
	switch req.Operation {
	case "created":
		return m.onDemandCommitChanged(folder, req.Path, req, "created")
	case "written":
		return m.onDemandCommitChanged(folder, req.Path, req, "written")
	case "mkdir":
		return m.onDemandCommitChanged(folder, req.Path, req, "mkdir")
	case "renamed":
		return m.onDemandCommitRenamed(folder, req.OldPath, req.NewPath, req, "renamed")
	case "moved":
		return m.onDemandCommitRenamed(folder, req.OldPath, req.NewPath, req, "moved")
	case "materialized":
		return m.onDemandCommitMaterialized(folder, req)
	case "deleted":
		return m.onDemandCommitDeleted(folder, req)
	case "evicted":
		return m.onDemandCommitEvicted(folder, req)
	default:
		return OnDemandCommitResult{Operation: req.Operation, Path: path.Clean(req.Path), State: "unknown", Reason: "unsupported on-demand commit operation"}, nil
	}
}

func (m *model) onDemandCommitMaterialized(folder string, req OnDemandCommitRequest) (OnDemandCommitResult, error) {
	file := req.Path
	state, err := m.OnDemandMarkMaterialized(folder, file)
	if err != nil {
		return OnDemandCommitResult{Operation: "materialized", Path: path.Clean(file), State: state, Reason: err.Error()}, err
	}
	return m.onDemandConfirmLocalMetadata(folder, path.Clean(file), req, "materialized", func(file protocol.FileInfo) bool {
		return !file.IsDeleted()
	})
}

func (m *model) OnDemandCommitDeleted(folder, file string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "deleted", Path: file})
}

func (m *model) onDemandCommitDeleted(folder string, req OnDemandCommitRequest) (OnDemandCommitResult, error) {
	_, sr, name, err := m.onDemandCommitContext(folder, req.Path, "deleted")
	if err != nil {
		return OnDemandCommitResult{Operation: "deleted", Path: path.Clean(req.Path), State: "unknown", Reason: err.Error()}, err
	}
	if result, ok := m.onDemandCheckBaseRevision(folder, name, req, "deleted"); !ok {
		return result, nil
	}
	if m.onDemandDeletes == nil {
		err := errors.New("on-demand delete intent registry is not configured")
		return OnDemandCommitResult{Operation: "deleted", Path: name, State: "unknown", Reason: err.Error()}, err
	}
	m.onDemandDeletes.Add(folder, name)
	m.onDemandDeletes.Consume(folder, name)
	current, ok, err := m.CurrentFolderFile(folder, name)
	if err != nil {
		return OnDemandCommitResult{Operation: "deleted", Path: name, State: "metadataError", Reason: err.Error()}, err
	}
	if !ok {
		current, ok, err = m.CurrentGlobalFile(folder, name)
		if err != nil {
			return OnDemandCommitResult{Operation: "deleted", Path: name, State: "metadataError", Reason: err.Error()}, err
		}
		if !ok {
			return OnDemandCommitResult{Operation: "deleted", Path: name, State: "metadataMissing", Reason: "metadata did not contain delete target"}, nil
		}
		base := strings.TrimSpace(req.BaseRevision)
		if base != "" && strings.TrimSpace(current.Version.String()) != base {
			return OnDemandCommitResult{Operation: "deleted", Path: name, State: "baseMismatch", Reason: "base revision does not match current metadata"}, nil
		}
	}
	deleted := current
	deleted.SetDeleted(sr.shortID)
	deleted.LocalFlags = sr.localFlags
	sr.updateLocalsFromOnDemandCommit([]protocol.FileInfo{deleted})
	return m.onDemandConfirmLocalMetadata(folder, name, req, "deleted", func(file protocol.FileInfo) bool {
		return file.IsDeleted()
	})
}

func (m *model) OnDemandCommitEvicted(folder, file string) (OnDemandCommitResult, error) {
	return m.OnDemandCommit(folder, OnDemandCommitRequest{Operation: "evicted", Path: file})
}

func (m *model) onDemandCommitEvicted(folder string, req OnDemandCommitRequest) (OnDemandCommitResult, error) {
	cfg, sr, name, err := m.onDemandCommitContext(folder, req.Path, "evicted")
	if err != nil {
		return OnDemandCommitResult{Operation: "evicted", Path: path.Clean(req.Path), State: "unknown", Reason: err.Error()}, err
	}
	if result, ok := m.onDemandCheckBaseRevision(folder, name, req, "evicted"); !ok {
		return result, nil
	}
	if err := cfg.Filesystem().Remove(name); err != nil {
		return OnDemandCommitResult{Operation: "evicted", Path: name, State: "removeFailed", Reason: err.Error()}, err
	}
	current, ok, err := m.CurrentFolderFile(folder, name)
	if err != nil {
		return OnDemandCommitResult{Operation: "evicted", Path: name, State: "metadataError", Reason: err.Error()}, err
	}
	if !ok {
		return OnDemandCommitResult{Operation: "evicted", Path: name, State: "metadataMissing", Reason: "local metadata did not contain evict target"}, nil
	}
	evicted := current
	evicted.SetMustRescan()
	evicted.LocalFlags |= sr.localFlags
	sr.updateLocalsFromOnDemandCommit([]protocol.FileInfo{evicted})
	return m.onDemandConfirmLocalMetadata(folder, name, req, "evicted", func(file protocol.FileInfo) bool {
		return !file.IsDeleted() && file.MustRescan()
	})
}

func (m *model) OnDemandEvictLocal(folder, file string) (string, error) {
	result, err := m.OnDemandCommitEvicted(folder, file)
	if err != nil {
		return result.State, err
	}
	return result.State, nil
}

func (m *model) OnDemandNotifyDeleted(folder, file string) (string, error) {
	result, err := m.OnDemandCommitDeleted(folder, file)
	if err != nil {
		return result.State, err
	}
	return "deleteIntentRegistered", nil
}

func (m *model) onDemandCommitChanged(folder, file string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, error) {
	_, sr, name, err := m.onDemandCommitContext(folder, file, operation)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, Path: path.Clean(file), State: "unknown", Reason: err.Error()}, err
	}
	if operation == "created" {
		if result, ok := m.onDemandCheckCreateTarget(folder, name, req); !ok {
			return result, nil
		}
	} else if result, ok := m.onDemandCheckBaseRevision(folder, name, req, operation); !ok {
		return result, nil
	}
	info, err := m.onDemandBuildLocalFileInfo(folder, sr, name)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "metadataCommitFailed", Reason: err.Error()}, err
	}
	sr.updateLocalsFromOnDemandCommit([]protocol.FileInfo{info})
	return m.onDemandConfirmLocalMetadata(folder, name, req, operation, func(file protocol.FileInfo) bool {
		return !file.IsDeleted()
	})
}

func (m *model) onDemandCommitRenamed(folder, oldFile, newFile string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, error) {
	_, sr, oldName, err := m.onDemandCommitContext(folder, oldFile, operation)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: path.Clean(oldFile), NewPath: path.Clean(newFile), State: "unknown", Reason: err.Error()}, err
	}
	newName := path.Clean(newFile)
	if newName == "" || newName == "." {
		err := errors.New(operation + " new path is required")
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "unknown", Reason: err.Error()}, err
	}
	if req.MetadataOnly {
		if result, ok := m.onDemandCheckMetadataOnlyBaseRevision(folder, oldName, req, operation); !ok {
			result.OldPath = oldName
			result.NewPath = newName
			return result, nil
		}
		return m.onDemandCommitRenamedMetadataOnly(folder, sr, oldName, newName, req, operation)
	}
	if result, ok := m.onDemandCheckBaseRevision(folder, oldName, req, operation); !ok {
		result.OldPath = oldName
		result.NewPath = newName
		return result, nil
	}
	newInfo, err := m.onDemandBuildLocalFileInfo(folder, sr, newName)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataCommitFailed", Reason: err.Error()}, err
	}
	oldInfo, oldOK, err := m.CurrentFolderFile(folder, oldName)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataError", Reason: err.Error()}, err
	}
	updates := []protocol.FileInfo{newInfo}
	if oldOK {
		deletedOld := oldInfo
		deletedOld.SetDeleted(sr.shortID)
		deletedOld.LocalFlags = sr.localFlags
		updates = append(updates, deletedOld)
	}
	sr.updateLocalsFromOnDemandCommit(updates)
	result := OnDemandCommitResult{
		Operation: operation,
		Path:      newName,
		OldPath:   oldName,
		NewPath:   newName,
		State:     operation,
	}
	oldInfo, oldOK, err = m.CurrentFolderFile(folder, oldName)
	if err != nil {
		result.State = "metadataError"
		result.Reason = err.Error()
		return result, err
	}
	newInfo, newOK, err := m.CurrentFolderFile(folder, newName)
	if err != nil {
		result.State = "metadataError"
		result.Reason = err.Error()
		return result, err
	}
	if !newOK || newInfo.IsDeleted() {
		result.State = "metadataMissing"
		result.Reason = "local metadata did not contain renamed destination"
		return result, nil
	}
	if oldOK && !oldInfo.IsDeleted() {
		result.State = "metadataMismatch"
		result.Reason = "local metadata still contains renamed source as live path"
		return result, nil
	}
	result.LocalRevision = newInfo.Version.String()
	result.LocalSequence = newInfo.Sequence
	if !onDemandExpectedMetadataMatches(newInfo, req) {
		result.State = "metadataMismatch"
		result.Reason = "local metadata did not match committed expected fields"
		return result, nil
	}
	result.Confirmed = true
	return result, nil
}

func (m *model) onDemandCommitRenamedMetadataOnly(folder string, sr *sendReceiveFolder, oldName, newName string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, error) {
	if result, ok := m.onDemandCheckRenameTarget(folder, newName, operation); !ok {
		result.OldPath = oldName
		result.NewPath = newName
		return result, nil
	}
	oldInfo, oldOK, err := m.onDemandMetadataOnlySource(folder, oldName)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataError", Reason: err.Error()}, err
	}
	if !oldOK || oldInfo.IsDeleted() {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataMissing", Reason: "source metadata did not contain live path"}, nil
	}
	if oldInfo.IsDirectory() || req.IsDir {
		return m.onDemandCommitRenamedMetadataOnlyDir(folder, sr, oldName, newName, req, operation)
	}
	newInfo := oldInfo
	newInfo.Name = newName
	newInfo.Version = oldInfo.Version.Update(sr.shortID)
	newInfo.ModifiedBy = sr.shortID
	newInfo.LocalFlags = sr.localFlags
	newInfo.NoPermissions = sr.IgnorePerms
	if !onDemandExpectedMetadataMatches(newInfo, req) {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataMismatch", Reason: "source metadata did not match committed expected fields"}, nil
	}
	deletedOld := oldInfo
	deletedOld.SetDeleted(sr.shortID)
	deletedOld.LocalFlags = sr.localFlags
	sr.updateLocalsFromOnDemandCommit([]protocol.FileInfo{newInfo, deletedOld})
	return m.onDemandConfirmRenamedLocalMetadata(folder, oldName, newName, req, operation)
}

func (m *model) onDemandCommitRenamedMetadataOnlyDir(folder string, sr *sendReceiveFolder, oldName, newName string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, error) {
	sources, err := m.onDemandMetadataOnlyDirSources(folder, oldName, newName)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataError", Reason: err.Error()}, err
	}
	if len(sources) == 0 || !sources[0].IsDirectory() {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "metadataMissing", Reason: "source metadata did not contain live directory path"}, nil
	}
	updates := make([]protocol.FileInfo, 0, len(sources)*2)
	for _, source := range sources {
		newInfo := source
		newInfo.Name = onDemandRenameDirTargetPath(oldName, newName, source.Name)
		newInfo.Version = source.Version.Update(sr.shortID)
		newInfo.ModifiedBy = sr.shortID
		newInfo.LocalFlags = sr.localFlags
		newInfo.NoPermissions = sr.IgnorePerms
		deletedOld := source
		deletedOld.SetDeleted(sr.shortID)
		deletedOld.LocalFlags = sr.localFlags
		updates = append(updates, newInfo, deletedOld)
	}
	sr.updateLocalsFromOnDemandCommit(updates)
	return m.onDemandConfirmRenamedLocalMetadata(folder, oldName, newName, req, operation)
}

func (m *model) onDemandMetadataOnlyDirSources(folder, oldName, newName string) ([]protocol.FileInfo, error) {
	snap, err := m.DBSnapshot(folder)
	if err != nil {
		return nil, err
	}
	defer snap.Release()

	var sources []protocol.FileInfo
	targetExists := false
	snap.WithGlobal(func(fi protocol.FileIntf) bool {
		global := fi.(protocol.FileInfo)
		if global.IsDeleted() || global.IsInvalid() {
			return true
		}
		if onDemandPathInDir(global.Name, newName) {
			targetExists = true
			return false
		}
		if !onDemandPathInDir(global.Name, oldName) {
			return true
		}
		source := global
		if local, ok := snap.Get(protocol.LocalDeviceID, global.Name); ok && !local.IsDeleted() && !local.IsInvalid() {
			source = local
		}
		sources = append(sources, source)
		return true
	})
	if targetExists {
		return nil, fmt.Errorf("metadata-only directory rename target %q already exists", newName)
	}
	return sources, nil
}

func onDemandPathInDir(name, dir string) bool {
	name = strings.ReplaceAll(name, "\\", "/")
	dir = strings.ReplaceAll(dir, "\\", "/")
	name = path.Clean(name)
	dir = path.Clean(dir)
	return name == dir || strings.HasPrefix(name, dir+"/")
}

func onDemandRenameDirTargetPath(oldName, newName, source string) string {
	oldName = strings.ReplaceAll(oldName, "\\", "/")
	newName = strings.ReplaceAll(newName, "\\", "/")
	source = strings.ReplaceAll(source, "\\", "/")
	oldName = path.Clean(oldName)
	newName = path.Clean(newName)
	source = path.Clean(source)
	if source == oldName {
		return newName
	}
	return newName + strings.TrimPrefix(source, oldName)
}

func (m *model) onDemandMetadataOnlySource(folder, name string) (protocol.FileInfo, bool, error) {
	local, localOK, err := m.CurrentFolderFile(folder, name)
	if err != nil {
		return protocol.FileInfo{}, false, err
	}
	global, globalOK, err := m.CurrentGlobalFile(folder, name)
	if err != nil {
		return protocol.FileInfo{}, false, err
	}
	if localOK && !local.IsDeleted() && !local.IsInvalid() {
		return local, true, nil
	}
	if globalOK && !global.IsDeleted() && !global.IsInvalid() {
		return global, true, nil
	}
	if localOK && !local.IsDeleted() {
		return local, true, nil
	}
	return protocol.FileInfo{}, false, nil
}

func (m *model) onDemandConfirmRenamedLocalMetadata(folder, oldName, newName string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, error) {
	result := OnDemandCommitResult{
		Operation: operation,
		Path:      newName,
		OldPath:   oldName,
		NewPath:   newName,
		State:     operation,
	}
	oldInfo, oldOK, err := m.CurrentFolderFile(folder, oldName)
	if err != nil {
		result.State = "metadataError"
		result.Reason = err.Error()
		return result, err
	}
	newInfo, newOK, err := m.CurrentFolderFile(folder, newName)
	if err != nil {
		result.State = "metadataError"
		result.Reason = err.Error()
		return result, err
	}
	if !newOK || newInfo.IsDeleted() {
		result.State = "metadataMissing"
		result.Reason = "local metadata did not contain renamed destination"
		return result, nil
	}
	if oldOK && !oldInfo.IsDeleted() {
		result.State = "metadataMismatch"
		result.Reason = "local metadata still contains renamed source as live path"
		return result, nil
	}
	result.LocalRevision = newInfo.Version.String()
	result.LocalSequence = newInfo.Sequence
	if !onDemandExpectedMetadataMatches(newInfo, req) {
		result.State = "metadataMismatch"
		result.Reason = "local metadata did not match committed expected fields"
		return result, nil
	}
	result.Confirmed = true
	return result, nil
}

func (m *model) onDemandBuildLocalFileInfo(folder string, sr *sendReceiveFolder, name string) (protocol.FileInfo, error) {
	info, err := sr.mtimefs.Lstat(name)
	if err != nil {
		return protocol.FileInfo{}, err
	}
	if !info.IsDir() && !info.IsRegular() && !info.IsSymlink() {
		return protocol.FileInfo{}, fmt.Errorf("on-demand commit path %q is not a regular file, directory, or symlink", name)
	}
	current, hasCurrent, err := m.CurrentFolderFile(folder, name)
	if err != nil {
		return protocol.FileInfo{}, err
	}
	file, err := scanner.CreateFileInfo(info, name, sr.mtimefs)
	if err != nil {
		return protocol.FileInfo{}, err
	}
	file.Version = current.Version.Update(sr.shortID)
	file.ModifiedBy = sr.shortID
	file.LocalFlags = sr.localFlags
	file.NoPermissions = sr.IgnorePerms
	if hasCurrent && current.ShouldConflict() {
		file.Version = file.Version.DropOthers(sr.shortID)
	}
	if info.IsRegular() {
		blockSize := protocol.BlockSize(info.Size())
		if hasCurrent {
			curBlockSize := current.BlockSize()
			if blockSize > curBlockSize && blockSize/curBlockSize <= 2 {
				blockSize = curBlockSize
			} else if curBlockSize > blockSize && curBlockSize/blockSize <= 2 {
				blockSize = curBlockSize
			}
		}
		if hasCurrent && current.IsEquivalentOptional(file, sr.modTimeWindow, sr.IgnorePerms, true, sr.localFlags) {
			return current, nil
		}
		blocks, err := scanner.HashFile(context.Background(), sr.mtimefs, name, blockSize, nil, true)
		if err != nil {
			return protocol.FileInfo{}, err
		}
		file.RawBlockSize = blockSize
		file.Blocks = blocks
	} else if hasCurrent && current.IsEquivalentOptional(file, sr.modTimeWindow, sr.IgnorePerms, true, sr.localFlags) {
		return current, nil
	}
	if file.IsSymlink() && !sr.mtimefs.SymlinksSupported() {
		file.SetUnsupported()
	}
	return file, nil
}

func (m *model) onDemandCommitContext(folder, file, operation string) (config.FolderConfiguration, *sendReceiveFolder, string, error) {
	cfg, sr, err := m.onDemandFolder(folder)
	if err != nil {
		return config.FolderConfiguration{}, nil, "", err
	}
	name := path.Clean(file)
	if name == "" || name == "." {
		return config.FolderConfiguration{}, nil, "", errors.New(operation + " path is required")
	}
	return cfg, sr, name, nil
}

func (m *model) onDemandConfirmLocalMetadata(folder, name string, req OnDemandCommitRequest, operation string, matches func(protocol.FileInfo) bool) (OnDemandCommitResult, error) {
	result := OnDemandCommitResult{
		Operation: operation,
		Path:      name,
		State:     operation,
	}
	file, ok, err := m.CurrentFolderFile(folder, name)
	if err != nil {
		result.State = "metadataError"
		result.Reason = err.Error()
		return result, err
	}
	if !ok {
		result.State = "metadataMissing"
		result.Reason = "local metadata did not contain committed path"
		return result, nil
	}
	result.LocalRevision = file.Version.String()
	result.LocalSequence = file.Sequence
	if !matches(file) {
		result.State = "metadataMismatch"
		result.Reason = "local metadata did not match committed operation"
		return result, nil
	}
	if !onDemandExpectedMetadataMatches(file, req) {
		result.State = "metadataMismatch"
		result.Reason = "local metadata did not match committed expected fields"
		return result, nil
	}
	result.Confirmed = true
	return result, nil
}

func (m *model) onDemandCheckCreateTarget(folder, name string, req OnDemandCommitRequest) (OnDemandCommitResult, bool) {
	if strings.TrimSpace(req.BaseRevision) != "" {
		return m.onDemandCheckBaseRevision(folder, name, req, "created")
	}
	if file, ok, err := m.CurrentFolderFile(folder, name); err == nil && ok && !file.IsDeleted() {
		return OnDemandCommitResult{Operation: "created", Path: name, State: "baseMismatch", Reason: "create target already has live local metadata"}, false
	}
	if file, ok, err := m.CurrentGlobalFile(folder, name); err == nil && ok && !file.IsDeleted() {
		return OnDemandCommitResult{Operation: "created", Path: name, State: "baseMismatch", Reason: "create target already has live global metadata"}, false
	}
	return OnDemandCommitResult{}, true
}

func (m *model) onDemandCheckRenameTarget(folder, name string, operation string) (OnDemandCommitResult, bool) {
	if file, ok, err := m.CurrentFolderFile(folder, name); err != nil {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "metadataError", Reason: err.Error()}, false
	} else if ok && !file.IsDeleted() {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "targetExists", Reason: "target path already exists in local metadata"}, false
	}
	if file, ok, err := m.CurrentGlobalFile(folder, name); err != nil {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "metadataError", Reason: err.Error()}, false
	} else if ok && !file.IsDeleted() {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "targetExists", Reason: "target path already exists in global metadata"}, false
	}
	return OnDemandCommitResult{}, true
}

func (m *model) onDemandCheckMetadataOnlyBaseRevision(folder, name string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, bool) {
	base := strings.TrimSpace(req.BaseRevision)
	if base == "" {
		return OnDemandCommitResult{}, true
	}
	file, ok, err := m.onDemandMetadataOnlySource(folder, name)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "metadataError", Reason: err.Error()}, false
	}
	if !ok || strings.TrimSpace(file.Version.String()) != base {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "baseMismatch", Reason: "base revision does not match current metadata"}, false
	}
	return OnDemandCommitResult{}, true
}

func (m *model) onDemandCheckBaseRevision(folder, name string, req OnDemandCommitRequest, operation string) (OnDemandCommitResult, bool) {
	base := strings.TrimSpace(req.BaseRevision)
	if base == "" {
		return OnDemandCommitResult{}, true
	}
	file, ok, err := m.CurrentFolderFile(folder, name)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "metadataError", Reason: err.Error()}, false
	}
	if !ok {
		file, ok, err = m.CurrentGlobalFile(folder, name)
		if err != nil {
			return OnDemandCommitResult{Operation: operation, Path: name, State: "metadataError", Reason: err.Error()}, false
		}
	}
	if !ok || strings.TrimSpace(file.Version.String()) != base {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "baseMismatch", Reason: "base revision does not match current metadata"}, false
	}
	return OnDemandCommitResult{}, true
}

func onDemandExpectedMetadataMatches(file protocol.FileInfo, req OnDemandCommitRequest) bool {
	if req.ExpectedSizeSet && file.FileSize() != req.ExpectedSize {
		return false
	}
	if req.ExpectedModTimeSet && file.ModTime().UnixNano() != req.ExpectedModTimeNS {
		return false
	}
	return true
}

func (m *model) onDemandFolder(folder string) (config.FolderConfiguration, *sendReceiveFolder, error) {
	if m == nil {
		return config.FolderConfiguration{}, nil, errors.New("model is nil")
	}
	m.fmut.RLock()
	cfg, ok := m.folderCfgs[folder]
	runner := m.folderRunners[folder]
	m.fmut.RUnlock()
	if !ok {
		return config.FolderConfiguration{}, nil, ErrFolderMissing
	}
	if cfg.Type != config.FolderTypeOnDemandSendReceive {
		return config.FolderConfiguration{}, nil, errors.New("operation requires an on-demand send-receive folder")
	}
	sr, ok := runner.(*sendReceiveFolder)
	if !ok {
		return config.FolderConfiguration{}, nil, errors.New("operation requires a send-receive folder runner")
	}
	return cfg, sr, nil
}
