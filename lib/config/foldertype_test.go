// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package config

import "testing"

func TestFolderTypeOnDemandSendReceiveText(t *testing.T) {
	const text = "ondemandsendreceive"

	if got := FolderTypeOnDemandSendReceive.String(); got != text {
		t.Fatalf("String() = %q, want %q", got, text)
	}

	bs, err := FolderTypeOnDemandSendReceive.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(bs); got != text {
		t.Fatalf("MarshalText() = %q, want %q", got, text)
	}

	var folderType FolderType
	if err := folderType.UnmarshalText([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if folderType != FolderTypeOnDemandSendReceive {
		t.Fatalf("UnmarshalText(%q) = %v, want %v", text, folderType, FolderTypeOnDemandSendReceive)
	}
}
