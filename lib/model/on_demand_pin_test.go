// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
)

func TestOnDemandPinRegistryStatusAndPullPolicy(t *testing.T) {
	registry := newOnDemandPinRegistry()
	policy := registry.folderPolicy("default")

	if status := registry.Status("default", "remote-only.txt"); status != onDemandPinStatusUnpinned {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusUnpinned)
	}
	if policy.ShouldPull("remote-only.txt") {
		t.Fatal("unpinned file should not pull")
	}

	registry.Pin("default", "remote-only.txt")
	if status := registry.Status("default", "remote-only.txt"); status != onDemandPinStatusPinned {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusPinned)
	}
	if !policy.ShouldPull("remote-only.txt") {
		t.Fatal("pinned file should pull")
	}

	registry.setStatus("default", "remote-only.txt", onDemandPinStatusAvailable)
	if status := registry.Status("default", "remote-only.txt"); status != onDemandPinStatusAvailable {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusAvailable)
	}
	if policy.ShouldPull("remote-only.txt") {
		t.Fatal("available file should not pull")
	}

	registry.setStatus("default", "remote-only.txt", onDemandPinStatusError)
	if status := registry.Status("default", "remote-only.txt"); status != onDemandPinStatusError {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusError)
	}
	if status := registry.Status("", "remote-only.txt"); status != onDemandPinStatusUnknown {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusUnknown)
	}
}

func TestOnDemandPinRegistryNilSafe(t *testing.T) {
	var registry *onDemandPinRegistry
	registry.Pin("default", "remote-only.txt")
	if status := registry.Status("default", "remote-only.txt"); status != onDemandPinStatusUnknown {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusUnknown)
	}
	policy := onDemandFolderPinPolicy{}
	if policy.ShouldPull("remote-only.txt") {
		t.Fatal("nil registry policy should not pull")
	}
}

func TestOnDemandPinModelMethods(t *testing.T) {
	m := &model{onDemandPins: newOnDemandPinRegistry()}

	if state := m.OnDemandPinStatus("default", "remote-only.txt"); state != "unpinned" {
		t.Fatalf("OnDemandPinStatus() = %q, want %q", state, "unpinned")
	}
	if state := m.OnDemandPin("default", "remote-only.txt"); state != "pinned" {
		t.Fatalf("OnDemandPin() = %q, want %q", state, "pinned")
	}
	if state := m.OnDemandPinStatus("default", "remote-only.txt"); state != "pinned" {
		t.Fatalf("OnDemandPinStatus() = %q, want %q", state, "pinned")
	}
}

func TestOnDemandPinSchedulesFolderPull(t *testing.T) {
	name := "remote-only.txt"
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	select {
	case <-f.pullScheduled:
	default:
	}

	if state := m.OnDemandPin(f.ID, name); state != "pinned" {
		t.Fatalf("OnDemandPin() = %q, want %q", state, "pinned")
	}

	select {
	case <-f.pullScheduled:
	default:
		t.Fatal("expected on-demand pin to schedule folder pull")
	}
}

func TestOnDemandPinModelMethodsNilSafe(t *testing.T) {
	var m *model
	if state := m.OnDemandPin("default", "remote-only.txt"); state != "unknown" {
		t.Fatalf("OnDemandPin() = %q, want %q", state, "unknown")
	}

	m = &model{}
	if state := m.OnDemandPinStatus("default", "remote-only.txt"); state != "unknown" {
		t.Fatalf("OnDemandPinStatus() = %q, want %q", state, "unknown")
	}
}

func TestOnDemandPinRegistryQueuesPinnedFiles(t *testing.T) {
	name := "remote-only.txt"
	existingFile := setupFile(name, []int{0})
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t, existingFile)
	defer cleanupSRFolder(f, m, wcfgCancel)

	file := protocol.FileInfo{
		Name:    name,
		Size:    int64(blocks[1].Size),
		Blocks:  []protocol.BlockInfo{blocks[1]},
		Version: protocol.Vector{}.Update(device1.Short()),
	}
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{file}))

	changed := processNeededForTest(t, f)
	if changed != 0 {
		t.Fatalf("expected no processed changes for unpinned file, got %d", changed)
	}
	if len(f.tempPullErrors) != 0 {
		t.Fatalf("expected unpinned file not to create pull errors, got %v", f.tempPullErrors)
	}

	m.onDemandPins.Pin(f.ID, name)
	if status := m.onDemandPins.Status(f.ID, name); status != onDemandPinStatusPinned {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusPinned)
	}

	changed = processNeededForTest(t, f)
	if changed != 1 {
		t.Fatalf("expected pinned file to count as processed, got %d", changed)
	}
	if _, ok := f.tempPullErrors[name]; !ok {
		t.Fatalf("expected pinned file pull error for %q, got %v", name, f.tempPullErrors)
	}
}

func TestOnDemandPinPolicyDoesNotSatisfyDeleteIntentPolicy(t *testing.T) {
	registry := newOnDemandPinRegistry()
	policy := registry.folderPolicy("default")

	if _, ok := policy.(deleteIntentPolicy); ok {
		t.Fatal("on-demand pin policy should not satisfy delete intent policy")
	}
}

func setupOnDemandSendReceiveFolder(t testing.TB, files ...protocol.FileInfo) (*testModel, *sendReceiveFolder, context.CancelFunc) {
	t.Helper()
	w, fcfg, wCancel := tmpDefaultWrapper()
	fcfg.Type = config.FolderTypeOnDemandSendReceive
	_, _ = w.Modify(func(cfg *config.Configuration) {
		cfg.SetFolder(fcfg)
	})

	model := setupModel(t, w)
	model.cancel()
	<-model.stopped
	f := model.folderRunners[fcfg.ID].(*sendReceiveFolder)
	f.tempPullErrors = make(map[string]string)
	f.ctx = context.Background()

	if files != nil {
		f.updateLocalsFromScanning(files)
	}

	return model, f, wCancel
}

func processNeededForTest(t *testing.T, f *sendReceiveFolder) int {
	t.Helper()

	f.tempPullErrors = make(map[string]string)
	dbUpdateChan := make(chan dbUpdateJob, 1)
	copyChan := make(chan copyBlocksState, 1)
	scanChan := make(chan string, 1)
	snap := fsetSnapshot(t, f.fset)
	defer snap.Release()

	changed, _, _, err := f.processNeeded(snap, dbUpdateChan, copyChan, scanChan)
	must(t, err)
	return changed
}
