// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package locations

import (
	"path/filepath"
	"testing"
)

func TestPackageLocationsFollowBaseDirChanges(t *testing.T) {
	origConfig := GetBaseDir(ConfigBaseDir)
	origData := GetBaseDir(DataBaseDir)
	t.Cleanup(func() {
		if err := SetBaseDir(ConfigBaseDir, origConfig); err != nil {
			t.Fatal(err)
		}
		if err := SetBaseDir(DataBaseDir, origData); err != nil {
			t.Fatal(err)
		}
	})

	configDir := filepath.Join(t.TempDir(), "config")
	dataDir := filepath.Join(t.TempDir(), "data")

	if err := SetBaseDir(ConfigBaseDir, configDir); err != nil {
		t.Fatal(err)
	}
	if err := SetBaseDir(DataBaseDir, dataDir); err != nil {
		t.Fatal(err)
	}

	if got, want := Get(ConfigFile), filepath.Join(configDir, "config.xml"); got != want {
		t.Fatalf("config file = %q, want %q", got, want)
	}
	if got, want := Get(Database), filepath.Join(dataDir, LevelDBDir); got != want {
		t.Fatalf("database = %q, want %q", got, want)
	}
}

func TestCreateLocationsIsIndependentFromPackageLocations(t *testing.T) {
	origConfig := GetBaseDir(ConfigBaseDir)
	origData := GetBaseDir(DataBaseDir)

	locDirs, err := CreateLocations(t.TempDir(), filepath.Join(t.TempDir(), "config"), filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	if err := locDirs.SetBaseDir(ConfigBaseDir, filepath.Join(t.TempDir(), "other-config")); err != nil {
		t.Fatal(err)
	}

	if GetBaseDir(ConfigBaseDir) != origConfig {
		t.Fatal("instance SetBaseDir changed package config base dir")
	}
	if GetBaseDir(DataBaseDir) != origData {
		t.Fatal("instance SetBaseDir changed package data base dir")
	}
}
