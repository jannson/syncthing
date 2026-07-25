// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"path"
	"sync"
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
