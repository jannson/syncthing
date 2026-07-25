// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package connections

import (
	"net/url"
	"testing"

	"github.com/syncthing/syncthing/lib/config"
)

func TestTCPListenerFactoryIsRegistered(t *testing.T) {
	uri, err := url.Parse("tcp://127.0.0.1:22000")
	if err != nil {
		t.Fatal(err)
	}
	factory, err := getListenerFactory(config.Configuration{}, uri)
	if err != nil {
		t.Fatalf("getListenerFactory(tcp) error = %v", err)
	}
	if _, ok := factory.(*tcpListenerFactory); !ok {
		t.Fatalf("factory = %T, want *tcpListenerFactory", factory)
	}
}
