// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"errors"
	"path"
	"strings"
	"sync"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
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

	name = path.Clean(name)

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

	name = path.Clean(name)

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
	name = path.Clean(name)

	r.mut.Lock()
	defer r.mut.Unlock()

	folderIntents, ok := r.intents[folder]
	if !ok {
		folderIntents = make(map[string]struct{})
		r.intents[folder] = folderIntents
	}
	folderIntents[name] = struct{}{}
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
	name = path.Clean(name)

	p.registry.mut.Lock()
	defer p.registry.mut.Unlock()

	folderIntents, ok := p.registry.intents[p.folder]
	if !ok {
		return false
	}
	if _, ok := folderIntents[name]; !ok {
		return false
	}
	delete(folderIntents, name)
	if len(folderIntents) == 0 {
		delete(p.registry.intents, p.folder)
	}
	return true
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
	return m.onDemandCommitChanged(folder, file, "created")
}

func (m *model) OnDemandCommitWritten(folder, file string) (OnDemandCommitResult, error) {
	return m.onDemandCommitChanged(folder, file, "written")
}

func (m *model) OnDemandCommitMkdir(folder, dir string) (OnDemandCommitResult, error) {
	return m.onDemandCommitChanged(folder, dir, "mkdir")
}

func (m *model) OnDemandCommitRenamed(folder, oldFile, newFile string) (OnDemandCommitResult, error) {
	return m.onDemandCommitRenamed(folder, oldFile, newFile, "renamed")
}

func (m *model) OnDemandCommitMoved(folder, oldFile, newFile string) (OnDemandCommitResult, error) {
	return m.onDemandCommitRenamed(folder, oldFile, newFile, "moved")
}

func (m *model) OnDemandCommitMaterialized(folder, file string) (OnDemandCommitResult, error) {
	state, err := m.OnDemandMarkMaterialized(folder, file)
	if err != nil {
		return OnDemandCommitResult{Operation: "materialized", Path: path.Clean(file), State: state, Reason: err.Error()}, err
	}
	return m.onDemandConfirmLocalMetadata(folder, path.Clean(file), "materialized", func(file protocol.FileInfo) bool {
		return !file.IsDeleted()
	})
}

func (m *model) OnDemandCommitDeleted(folder, file string) (OnDemandCommitResult, error) {
	_, sr, name, err := m.onDemandCommitContext(folder, file, "deleted")
	if err != nil {
		return OnDemandCommitResult{Operation: "deleted", Path: path.Clean(file), State: "unknown", Reason: err.Error()}, err
	}
	if m.onDemandDeletes == nil {
		err := errors.New("on-demand delete intent registry is not configured")
		return OnDemandCommitResult{Operation: "deleted", Path: name, State: "unknown", Reason: err.Error()}, err
	}
	m.onDemandDeletes.Add(folder, name)
	if err := sr.scanSubdirs(onDemandExactScanClosure(name)); err != nil {
		return OnDemandCommitResult{Operation: "deleted", Path: name, State: "scanFailed", Reason: err.Error()}, err
	}
	return m.onDemandConfirmLocalMetadata(folder, name, "deleted", func(file protocol.FileInfo) bool {
		return file.IsDeleted()
	})
}

func (m *model) OnDemandCommitEvicted(folder, file string) (OnDemandCommitResult, error) {
	cfg, sr, name, err := m.onDemandCommitContext(folder, file, "evicted")
	if err != nil {
		return OnDemandCommitResult{Operation: "evicted", Path: path.Clean(file), State: "unknown", Reason: err.Error()}, err
	}
	if err := cfg.Filesystem().Remove(name); err != nil {
		return OnDemandCommitResult{Operation: "evicted", Path: name, State: "removeFailed", Reason: err.Error()}, err
	}
	if err := sr.scanSubdirs(onDemandExactScanClosure(name)); err != nil {
		return OnDemandCommitResult{Operation: "evicted", Path: name, State: "scanFailed", Reason: err.Error()}, err
	}
	return m.onDemandConfirmLocalMetadata(folder, name, "evicted", func(file protocol.FileInfo) bool {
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

func (m *model) onDemandCommitChanged(folder, file, operation string) (OnDemandCommitResult, error) {
	_, sr, name, err := m.onDemandCommitContext(folder, file, operation)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, Path: path.Clean(file), State: "unknown", Reason: err.Error()}, err
	}
	if err := sr.scanSubdirs(onDemandExactScanClosure(name)); err != nil {
		return OnDemandCommitResult{Operation: operation, Path: name, State: "scanFailed", Reason: err.Error()}, err
	}
	return m.onDemandConfirmLocalMetadata(folder, name, operation, func(file protocol.FileInfo) bool {
		return !file.IsDeleted()
	})
}

func (m *model) onDemandCommitRenamed(folder, oldFile, newFile, operation string) (OnDemandCommitResult, error) {
	_, sr, oldName, err := m.onDemandCommitContext(folder, oldFile, operation)
	if err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: path.Clean(oldFile), NewPath: path.Clean(newFile), State: "unknown", Reason: err.Error()}, err
	}
	newName := path.Clean(newFile)
	if newName == "" || newName == "." {
		err := errors.New(operation + " new path is required")
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "unknown", Reason: err.Error()}, err
	}
	if err := sr.scanSubdirs(onDemandExactScanClosure(oldName, newName)); err != nil {
		return OnDemandCommitResult{Operation: operation, OldPath: oldName, NewPath: newName, State: "scanFailed", Reason: err.Error()}, err
	}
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
	result.Confirmed = true
	return result, nil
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

func (m *model) onDemandConfirmLocalMetadata(folder, name, operation string, matches func(protocol.FileInfo) bool) (OnDemandCommitResult, error) {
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
	result.Confirmed = true
	return result, nil
}

func onDemandExactScanClosure(paths ...string) []string {
	seen := make(map[string]struct{}, len(paths)*2)
	out := make([]string, 0, len(paths))
	add := func(name string) {
		name = path.Clean(name)
		if name == "" || name == "." {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	for _, raw := range paths {
		name := path.Clean(raw)
		if name == "" || name == "." {
			continue
		}
		parts := strings.Split(name, "/")
		for i := 1; i <= len(parts); i++ {
			add(strings.Join(parts[:i], "/"))
		}
	}
	return out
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
