// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"context"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
	"github.com/syncthing/syncthing/lib/protocol"
	"github.com/syncthing/syncthing/lib/scanner"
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

func TestOnDemandPinRegistryNormalizesWindowsSeparators(t *testing.T) {
	registry := newOnDemandPinRegistry()
	policy := registry.folderPolicy("default")

	registry.Pin("default", "dir/file.txt")
	if !policy.ShouldPull(`dir\file.txt`) {
		t.Fatal("pinned slash path should match Windows separator need path")
	}

	if status := registry.Status("default", `dir\file.txt`); status != onDemandPinStatusPinned {
		t.Fatalf("Status() = %v, want %v", status, onDemandPinStatusPinned)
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

func TestOnDemandMarkMaterializedUpdatesLocalMetadataAsRemoteChange(t *testing.T) {
	name := "materialized.txt"
	content := []byte("materialized remote bytes")
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	writeOnDemandMaterializedFile(t, f, name, content)
	remote := remoteFileInfo(t, f, name, content, device1.Short())
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{remote}))
	m.onDemandPins.Pin(f.ID, name)

	state, err := m.OnDemandMarkMaterialized(f.ID, name)
	must(t, err)
	if state != onDemandPinStatusAvailable.String() {
		t.Fatalf("state = %q, want available", state)
	}
	if pinState := m.OnDemandPinStatus(f.ID, name); pinState != onDemandPinStatusAvailable.String() {
		t.Fatalf("pin state = %q, want available", pinState)
	}
	local, ok := m.testCurrentFolderFile(f.ID, name)
	if !ok {
		t.Fatal("local metadata missing after mark materialized")
	}
	if local.Version.Compare(remote.Version) != protocol.Equal || local.Sequence == 0 || !sameBlockHashes(local.Blocks, remote.Blocks) {
		t.Fatalf("local = %#v, remote = %#v", local, remote)
	}
}

func TestOnDemandMarkMaterializedRejectsMismatchedBytes(t *testing.T) {
	name := "materialized-mismatch.txt"
	content := []byte("expected remote bytes")
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	writeOnDemandMaterializedFile(t, f, name, []byte("different local bytes"))
	remote := remoteFileInfo(t, f, name, content, device1.Short())
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{remote}))

	if state, err := m.OnDemandMarkMaterialized(f.ID, name); err == nil || state != onDemandPinStatusUnknown.String() {
		t.Fatalf("OnDemandMarkMaterialized() state=%q err=%v, want mismatch error", state, err)
	}
	if local, ok := m.testCurrentFolderFile(f.ID, name); ok && local.Version.Compare(remote.Version) == protocol.Equal {
		t.Fatalf("mismatched bytes updated local metadata: %#v", local)
	}
}

func writeOnDemandMaterializedFile(t *testing.T, f *sendReceiveFolder, name string, content []byte) {
	t.Helper()
	fd, err := f.mtimefs.Create(name)
	must(t, err)
	_, err = fd.Write(content)
	must(t, err)
	must(t, fd.Close())
}

func remoteFileInfo(t *testing.T, f *sendReceiveFolder, name string, content []byte, device protocol.ShortID) protocol.FileInfo {
	t.Helper()
	blocks, err := scanner.Blocks(context.Background(), bytes.NewReader(content), protocol.MinBlockSize, int64(len(content)), nil, true)
	must(t, err)
	return protocol.FileInfo{
		Name:    name,
		Type:    protocol.FileInfoTypeFile,
		Size:    int64(len(content)),
		Blocks:  blocks,
		Version: protocol.Vector{}.Update(device),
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

func TestOnDemandEvictLocalRemovesBytesAndKeepsMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "evict-local.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("content"))
	must(t, f.scanSubdirs(nil))

	state, err := m.OnDemandEvictLocal(f.ID, name)
	if err != nil || state != "evicted" {
		t.Fatalf("OnDemandEvictLocal() state=%q err=%v", state, err)
	}
	if _, err := f.mtimefs.Lstat(name); err == nil {
		t.Fatal("evicted file bytes still exist")
	}
	file, ok := m.testCurrentFolderFile(f.ID, name)
	if !ok {
		t.Fatal("file missing from local index")
	}
	if file.IsDeleted() {
		t.Fatal("local eviction became a delete")
	}
	if !file.MustRescan() {
		t.Fatal("local eviction was not marked must-rescan")
	}
}

func TestOnDemandCommitCreatedConfirmsLocalMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-created.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("created"))

	result, err := m.OnDemandCommitCreated(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitCreated() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "created" || result.State != "created" || result.Path != name || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitCreated() result = %#v", result)
	}
}

func TestOnDemandCommitCreatedDoesNotUseFolderScanner(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-created-no-scanner.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("created"))
	cancelFolderContext(f)

	result, err := m.OnDemandCommitCreated(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitCreated() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "created" {
		t.Fatalf("OnDemandCommitCreated() result = %#v", result)
	}
}

func TestOnDemandCommitWrittenConfirmsLocalMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-written.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("before"))
	must(t, f.scanSubdirs(nil))
	writeOnDemandMaterializedFile(t, f, name, []byte("after"))

	result, err := m.OnDemandCommitWritten(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitWritten() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "written" || result.State != "written" || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitWritten() result = %#v", result)
	}
}

func TestOnDemandCommitWrittenDoesNotUseFolderScanner(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-written-no-scanner.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("before"))
	created, err := m.OnDemandCommitCreated(f.ID, name)
	if err != nil || !created.Confirmed {
		t.Fatalf("OnDemandCommitCreated() result=%#v err=%v", created, err)
	}
	writeOnDemandMaterializedFile(t, f, name, []byte("after"))
	cancelFolderContext(f)

	result, err := m.OnDemandCommitWritten(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitWritten() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "written" || result.LocalRevision == created.LocalRevision {
		t.Fatalf("OnDemandCommitWritten() result = %#v created=%#v", result, created)
	}
}

func TestOnDemandCommitWrittenRejectsStaleBaseRevision(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-written-stale-base.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("before"))
	must(t, f.scanSubdirs(nil))
	writeOnDemandMaterializedFile(t, f, name, []byte("after"))

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:    "written",
		Path:         name,
		BaseRevision: "stale-base",
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if result.Confirmed || result.State != "baseMismatch" {
		t.Fatalf("OnDemandCommit() result = %#v, want base mismatch", result)
	}
}

func TestOnDemandCommitCreatedRejectsExistingLiveMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-created-existing.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("existing"))
	must(t, f.scanSubdirs(nil))

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation: "created",
		Path:      name,
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if result.Confirmed || result.State != "baseMismatch" {
		t.Fatalf("OnDemandCommit() result = %#v, want base mismatch", result)
	}
}

func TestOnDemandCommitCreatedRejectsExpectedSizeMismatch(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-created-size-mismatch.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("created"))

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:       "created",
		Path:            name,
		ExpectedSize:    999,
		ExpectedSizeSet: true,
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if result.Confirmed || result.State != "metadataMismatch" {
		t.Fatalf("OnDemandCommit() result = %#v, want metadata mismatch", result)
	}
}

func TestOnDemandCommitMkdirConfirmsLocalMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-mkdir"
	must(t, f.mtimefs.Mkdir(name, 0o755))

	result, err := m.OnDemandCommitMkdir(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitMkdir() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "mkdir" || result.State != "mkdir" || result.Path != name || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitMkdir() result = %#v", result)
	}
	file, ok := m.testCurrentFolderFile(f.ID, name)
	if !ok || !file.IsDirectory() || file.IsDeleted() {
		t.Fatalf("mkdir local metadata = %#v ok=%v", file, ok)
	}
}

func TestOnDemandCommitMkdirDoesNotUseFolderScanner(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-mkdir-no-scanner"
	must(t, f.mtimefs.Mkdir(name, 0o755))
	cancelFolderContext(f)

	result, err := m.OnDemandCommitMkdir(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitMkdir() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "mkdir" {
		t.Fatalf("OnDemandCommitMkdir() result = %#v", result)
	}
}

func TestOnDemandCommitRenamedConfirmsOldAndNewMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	oldName := "commit-rename-old.txt"
	newName := "commit-rename-new.txt"
	writeOnDemandMaterializedFile(t, f, oldName, []byte("before"))
	must(t, f.scanSubdirs(nil))
	must(t, f.mtimefs.Rename(oldName, newName))

	result, err := m.OnDemandCommitRenamed(f.ID, oldName, newName)
	if err != nil {
		t.Fatalf("OnDemandCommitRenamed() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "renamed" || result.State != "renamed" || result.OldPath != oldName || result.NewPath != newName || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitRenamed() result = %#v", result)
	}
	oldInfo, oldOK := m.testCurrentFolderFile(f.ID, oldName)
	newInfo, newOK := m.testCurrentFolderFile(f.ID, newName)
	if oldOK && !oldInfo.IsDeleted() {
		t.Fatalf("old local metadata still live = %#v", oldInfo)
	}
	if !newOK || newInfo.IsDeleted() {
		t.Fatalf("new local metadata = %#v ok=%v", newInfo, newOK)
	}
}

func TestOnDemandCommitMovedDoesNotUseFolderScanner(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	oldName := "commit-move-old.txt"
	newDir := "commit-move-dir"
	newName := newDir + "/commit-move-new.txt"
	writeOnDemandMaterializedFile(t, f, oldName, []byte("before"))
	created, err := m.OnDemandCommitCreated(f.ID, oldName)
	if err != nil || !created.Confirmed {
		t.Fatalf("OnDemandCommitCreated() result=%#v err=%v", created, err)
	}
	must(t, f.mtimefs.Mkdir(newDir, 0o755))
	must(t, f.mtimefs.Rename(oldName, newName))
	cancelFolderContext(f)

	result, err := m.OnDemandCommitMoved(f.ID, oldName, newName)
	if err != nil {
		t.Fatalf("OnDemandCommitMoved() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "moved" || result.OldPath != oldName || result.NewPath != newName {
		t.Fatalf("OnDemandCommitMoved() result = %#v", result)
	}
	oldInfo, oldOK := m.testCurrentFolderFile(f.ID, oldName)
	newInfo, newOK := m.testCurrentFolderFile(f.ID, newName)
	if oldOK && !oldInfo.IsDeleted() {
		t.Fatalf("old local metadata still live = %#v", oldInfo)
	}
	if !newOK || newInfo.IsDeleted() {
		t.Fatalf("new local metadata = %#v ok=%v", newInfo, newOK)
	}
}

func TestOnDemandCommitRenamedAcceptsBaseRevisionWhitespace(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	oldName := "commit-rename-whitespace-old.txt"
	newName := "commit-rename-whitespace-new.txt"
	writeOnDemandMaterializedFile(t, f, oldName, []byte("before"))
	must(t, f.scanSubdirs(nil))
	file, ok := m.testCurrentFolderFile(f.ID, oldName)
	if !ok || file.IsDeleted() {
		t.Fatalf("current local metadata missing for %s", oldName)
	}
	must(t, f.mtimefs.Rename(oldName, newName))

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:    "renamed",
		OldPath:      oldName,
		NewPath:      newName,
		BaseRevision: " " + file.Version.String() + " ",
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "renamed" || result.State != "renamed" {
		t.Fatalf("OnDemandCommit() result = %#v", result)
	}
}

func TestOnDemandCommitRenamedMetadataOnlyKeepsDestinationContentMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	oldName := "commit-rename-metadata-only-old.txt"
	newName := "commit-rename-metadata-only-new.txt"
	content := []byte("metadata-only")
	remote := remoteFileInfo(t, f, oldName, content, device1.Short())
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{remote}))

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:       "renamed",
		OldPath:         oldName,
		NewPath:         newName,
		BaseRevision:    remote.Version.String(),
		ExpectedSize:    int64(len(content)),
		ExpectedSizeSet: true,
		MetadataOnly:    true,
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "renamed" || result.State != "renamed" || result.OldPath != oldName || result.NewPath != newName {
		t.Fatalf("OnDemandCommit() result = %#v", result)
	}
	oldInfo, oldOK := m.testCurrentFolderFile(f.ID, oldName)
	newInfo, newOK := m.testCurrentFolderFile(f.ID, newName)
	if oldOK && !oldInfo.IsDeleted() {
		t.Fatalf("old local metadata still live = %#v", oldInfo)
	}
	if !newOK || newInfo.IsDeleted() || newInfo.MustRescan() {
		t.Fatalf("new metadata = %#v ok=%v", newInfo, newOK)
	}
	if newInfo.FileSize() != int64(len(content)) || !sameBlockHashes(newInfo.Blocks, remote.Blocks) {
		t.Fatalf("new metadata lost content identity = %#v remote=%#v", newInfo, remote)
	}
	if _, err := f.mtimefs.Lstat(newName); err == nil {
		t.Fatalf("metadata-only rename created destination bytes")
	}
}

func TestOnDemandCommitRenamedMetadataOnlyDirectoryRenamesSubtree(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	oldName := "commit-rename-metadata-only-dir"
	newName := "commit-rename-metadata-only-dir-new"
	childName := oldName + "/child.txt"
	content := []byte("metadata-only child")
	remoteDir := protocol.FileInfo{
		Name:    oldName,
		Type:    protocol.FileInfoTypeDirectory,
		Version: protocol.Vector{}.Update(device1.Short()),
	}
	remoteChild := remoteFileInfo(t, f, childName, content, device1.Short())
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{remoteDir, remoteChild}))

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:    "renamed",
		OldPath:      oldName,
		NewPath:      newName,
		BaseRevision: remoteDir.Version.String(),
		MetadataOnly: true,
		IsDir:        true,
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "renamed" || result.State != "renamed" || result.OldPath != oldName || result.NewPath != newName {
		t.Fatalf("OnDemandCommit() result = %#v", result)
	}
	oldDir, oldDirOK := m.testCurrentFolderFile(f.ID, oldName)
	oldChild, oldChildOK := m.testCurrentFolderFile(f.ID, childName)
	newDir, newDirOK := m.testCurrentFolderFile(f.ID, newName)
	newChild, newChildOK := m.testCurrentFolderFile(f.ID, newName+"/child.txt")
	if oldDirOK && !oldDir.IsDeleted() {
		t.Fatalf("old directory still live = %#v", oldDir)
	}
	if oldChildOK && !oldChild.IsDeleted() {
		t.Fatalf("old child still live = %#v", oldChild)
	}
	if !newDirOK || newDir.IsDeleted() || !newDir.IsDirectory() {
		t.Fatalf("new directory metadata = %#v ok=%v", newDir, newDirOK)
	}
	if !newChildOK || newChild.IsDeleted() || newChild.MustRescan() {
		t.Fatalf("new child metadata = %#v ok=%v", newChild, newChildOK)
	}
	if newChild.FileSize() != int64(len(content)) || !sameBlockHashes(newChild.Blocks, remoteChild.Blocks) {
		t.Fatalf("new child lost content identity = %#v remote=%#v", newChild, remoteChild)
	}
	if _, err := f.mtimefs.Lstat(newName + "/child.txt"); err == nil {
		t.Fatalf("metadata-only directory rename created child bytes")
	}
}

func TestOnDemandCommitRenamedMetadataOnlyRejectsExistingTarget(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	oldName := "commit-rename-target-old.txt"
	newName := "commit-rename-target-new.txt"
	writeOnDemandMaterializedFile(t, f, oldName, []byte("old"))
	writeOnDemandMaterializedFile(t, f, newName, []byte("new"))
	must(t, f.scanSubdirs(nil))
	oldInfo, ok := m.testCurrentFolderFile(f.ID, oldName)
	if !ok || oldInfo.IsDeleted() {
		t.Fatalf("old local metadata missing for %s", oldName)
	}

	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:    "renamed",
		OldPath:      oldName,
		NewPath:      newName,
		BaseRevision: oldInfo.Version.String(),
		MetadataOnly: true,
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if result.Confirmed || result.State != "targetExists" {
		t.Fatalf("OnDemandCommit() result = %#v", result)
	}
}

func TestOnDemandCommitMaterializedConfirmsLocalMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-materialized.txt"
	content := []byte("content")
	writeOnDemandMaterializedFile(t, f, name, content)
	remote := remoteFileInfo(t, f, name, content, device1.Short())
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{remote}))

	result, err := m.OnDemandCommitMaterialized(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitMaterialized() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "materialized" || result.State != "materialized" || result.Path != name || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitMaterialized() result = %#v", result)
	}
}

func TestOnDemandCommitEvictedConfirmsMustRescanMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-evicted.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("content"))
	must(t, f.scanSubdirs(nil))

	result, err := m.OnDemandCommitEvicted(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitEvicted() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "evicted" || result.State != "evicted" || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitEvicted() result = %#v", result)
	}
	file, ok := m.testCurrentFolderFile(f.ID, name)
	if !ok || file.IsDeleted() || !file.MustRescan() {
		t.Fatalf("evicted local metadata = %#v ok=%v", file, ok)
	}
}

func TestOnDemandCommitEvictedDoesNotUseFolderScanner(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-evicted-no-scanner.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("content"))
	created, err := m.OnDemandCommitCreated(f.ID, name)
	if err != nil || !created.Confirmed {
		t.Fatalf("OnDemandCommitCreated() result=%#v err=%v", created, err)
	}
	cancelFolderContext(f)

	result, err := m.OnDemandCommitEvicted(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitEvicted() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "evicted" {
		t.Fatalf("OnDemandCommitEvicted() result = %#v", result)
	}
}

func TestOnDemandNotifyDeletedAllowsExplicitDelete(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "delete-remote.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("content"))
	must(t, f.scanSubdirs(nil))
	must(t, f.mtimefs.Remove(name))

	state, err := m.OnDemandNotifyDeleted(f.ID, name)
	if err != nil || state != "deleteIntentRegistered" {
		t.Fatalf("OnDemandNotifyDeleted() state=%q err=%v", state, err)
	}
	file, ok := m.testCurrentFolderFile(f.ID, name)
	if !ok {
		t.Fatal("file missing from local index")
	}
	if !file.IsDeleted() {
		t.Fatal("explicit delete intent did not become a delete")
	}
}

func TestOnDemandCommitDeletedConfirmsDeletedMetadata(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-deleted.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("content"))
	must(t, f.scanSubdirs(nil))
	must(t, f.mtimefs.Remove(name))

	result, err := m.OnDemandCommitDeleted(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitDeleted() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "deleted" || result.State != "deleted" || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommitDeleted() result = %#v", result)
	}
	file, ok := m.testCurrentFolderFile(f.ID, name)
	if !ok || !file.IsDeleted() {
		t.Fatalf("deleted local metadata = %#v ok=%v", file, ok)
	}
}

func TestOnDemandCommitDeletedDoesNotUseFolderScanner(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "commit-deleted-no-scanner.txt"
	writeOnDemandMaterializedFile(t, f, name, []byte("content"))
	created, err := m.OnDemandCommitCreated(f.ID, name)
	if err != nil || !created.Confirmed {
		t.Fatalf("OnDemandCommitCreated() result=%#v err=%v", created, err)
	}
	must(t, f.mtimefs.Remove(name))
	cancelFolderContext(f)

	result, err := m.OnDemandCommitDeleted(f.ID, name)
	if err != nil {
		t.Fatalf("OnDemandCommitDeleted() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "deleted" {
		t.Fatalf("OnDemandCommitDeleted() result = %#v", result)
	}
}

func TestOnDemandCommitDeletedAcceptsGlobalOnlyMetadataWithBaseRevision(t *testing.T) {
	m, f, wcfgCancel := setupOnDemandSendReceiveFolder(t)
	defer cleanupSRFolder(f, m, wcfgCancel)

	name := "docs/report.sync-conflict-20260726-101112-device.txt"
	file := protocol.FileInfo{
		Name:    name,
		Size:    int64(blocks[1].Size),
		Blocks:  []protocol.BlockInfo{blocks[1]},
		Version: protocol.Vector{}.Update(device1.Short()),
	}
	must(t, m.Index(device1, f.ID, []protocol.FileInfo{file}))

	if local, ok, err := m.CurrentFolderFile(f.ID, name); err != nil || ok {
		t.Fatalf("local metadata = %#v ok=%v err=%v, want missing", local, ok, err)
	}
	result, err := m.OnDemandCommit(f.ID, OnDemandCommitRequest{
		Operation:    "deleted",
		Path:         name,
		BaseRevision: file.Version.String(),
	})
	if err != nil {
		t.Fatalf("OnDemandCommit() error = %v", err)
	}
	if !result.Confirmed || result.Operation != "deleted" || result.State != "deleted" || result.LocalRevision == "" || result.LocalSequence == 0 {
		t.Fatalf("OnDemandCommit() result = %#v", result)
	}
	deleted, ok, err := m.CurrentFolderFile(f.ID, name)
	if err != nil || !ok || !deleted.IsDeleted() {
		t.Fatalf("deleted local metadata = %#v ok=%v err=%v", deleted, ok, err)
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

func cancelFolderContext(f *sendReceiveFolder) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.ctx = ctx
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
