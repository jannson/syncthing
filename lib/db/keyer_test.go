// Copyright (C) 2018 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package db

import (
	"bytes"
	"testing"

	"github.com/syncthing/syncthing/lib/pathorder"
)

func TestDeviceKey(t *testing.T) {
	fld := []byte("folder6789012345678901234567890123456789012345678901234567890123")
	dev := []byte("device67890123456789012345678901")
	name := []byte("name")

	db := newLowlevelMemory(t)
	defer db.Close()

	key, err := db.keyer.GenerateDeviceFileKey(nil, fld, dev, name)
	if err != nil {
		t.Fatal(err)
	}

	fld2, ok := db.keyer.FolderFromDeviceFileKey(key)
	if !ok {
		t.Fatal("unexpectedly not found")
	}
	if !bytes.Equal(fld2, fld) {
		t.Errorf("wrong folder %q != %q", fld2, fld)
	}
	dev2, ok := db.keyer.DeviceFromDeviceFileKey(key)
	if !ok {
		t.Fatal("unexpectedly not found")
	}
	if !bytes.Equal(dev2, dev) {
		t.Errorf("wrong device %q != %q", dev2, dev)
	}
	name2 := db.keyer.NameFromDeviceFileKey(key)
	if !bytes.Equal(name2, name) {
		t.Errorf("wrong name %q != %q", name2, name)
	}
}

func TestGlobalKey(t *testing.T) {
	fld := []byte("folder6789012345678901234567890123456789012345678901234567890123")
	name := []byte("name")

	db := newLowlevelMemory(t)
	defer db.Close()

	key, err := db.keyer.GenerateGlobalVersionKey(nil, fld, name)
	if err != nil {
		t.Fatal(err)
	}

	name2 := db.keyer.NameFromGlobalVersionKey(key)
	if !bytes.Equal(name2, name) {
		t.Errorf("wrong name %q != %q", name2, name)
	}
}

func TestGlobalPathOrderKey(t *testing.T) {
	fld := []byte("folder6789012345678901234567890123456789012345678901234567890123")

	db := newLowlevelMemory(t)
	defer db.Close()

	fileKey, err := db.keyer.GenerateGlobalPathOrderKey(nil, fld, pathorder.Entry{Path: "a/file.txt", Kind: pathorder.KindFile})
	if err != nil {
		t.Fatal(err)
	}
	dirKey, err := db.keyer.GenerateGlobalPathOrderKey(nil, fld, pathorder.Entry{Path: "a/dir", Kind: pathorder.KindDirectory})
	if err != nil {
		t.Fatal(err)
	}
	deepKey, err := db.keyer.GenerateGlobalPathOrderKey(nil, fld, pathorder.Entry{Path: "a/dir/deep.txt", Kind: pathorder.KindFile})
	if err != nil {
		t.Fatal(err)
	}
	prefix, err := db.keyer.GenerateGlobalPathOrderDirPrefix(nil, fld, pathorder.Entry{Path: "a", Kind: pathorder.KindDirectory})
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.HasPrefix(fileKey, prefix) {
		t.Fatalf("file key %q does not have dir prefix %q", fileKey, prefix)
	}
	if !bytes.HasPrefix(dirKey, prefix) {
		t.Fatalf("dir key %q does not have dir prefix %q", dirKey, prefix)
	}
	if !bytes.HasPrefix(deepKey, prefix) {
		t.Fatalf("deep key %q does not have dir prefix %q", deepKey, prefix)
	}
	if bytes.Compare(fileKey, dirKey) >= 0 {
		t.Fatalf("file key should sort before dir key: %q >= %q", fileKey, dirKey)
	}
	if bytes.Compare(dirKey, deepKey) >= 0 {
		t.Fatalf("direct dir key should sort before descendant key: %q >= %q", dirKey, deepKey)
	}
}

func TestSequenceKey(t *testing.T) {
	fld := []byte("folder6789012345678901234567890123456789012345678901234567890123")

	db := newLowlevelMemory(t)
	defer db.Close()

	const seq = 1234567890
	key, err := db.keyer.GenerateSequenceKey(nil, fld, seq)
	if err != nil {
		t.Fatal(err)
	}
	outSeq := db.keyer.SequenceFromSequenceKey(key)
	if outSeq != seq {
		t.Errorf("sequence number mangled, %d != %d", outSeq, seq)
	}
}
