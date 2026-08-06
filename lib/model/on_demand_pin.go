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
)

type onDemandPinStatus int

const (
	onDemandPinStatusUnknown onDemandPinStatus = iota
	onDemandPinStatusUnpinned
	onDemandPinStatusPinned
	onDemandPinStatusAvailable
	onDemandPinStatusError
)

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

func (m *model) OnDemandEvictLocal(folder, file string) (string, error) {
	cfg, sr, err := m.onDemandFolder(folder)
	if err != nil {
		return "unknown", err
	}
	name := path.Clean(file)
	if name == "" || name == "." {
		return "unknown", errors.New("file path is required")
	}
	if err := cfg.Filesystem().Remove(name); err != nil {
		return "unknown", err
	}
	if err := sr.scanSubdirs(onDemandExactScanClosure(name)); err != nil {
		return "unknown", err
	}
	return "evicted", nil
}

func (m *model) OnDemandNotifyDeleted(folder, file string) (string, error) {
	_, sr, err := m.onDemandFolder(folder)
	if err != nil {
		return "unknown", err
	}
	name := path.Clean(file)
	if name == "" || name == "." {
		return "unknown", errors.New("file path is required")
	}
	if m.onDemandDeletes == nil {
		return "unknown", errors.New("on-demand delete intent registry is not configured")
	}
	m.onDemandDeletes.Add(folder, name)
	if err := sr.scanSubdirs(onDemandExactScanClosure(name)); err != nil {
		return "unknown", err
	}
	return "deleteIntentRegistered", nil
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
