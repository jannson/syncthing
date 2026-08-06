// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package pathorder

import (
	"bytes"
	"reflect"
	"sort"
	"testing"
)

func TestSortableKeyOrderMatchesCompare(t *testing.T) {
	entries := testEntries()
	byCompare := append([]Entry(nil), entries...)
	sort.Slice(byCompare, func(i, j int) bool {
		return Less(byCompare[i], byCompare[j])
	})

	byKey := append([]Entry(nil), entries...)
	sort.Slice(byKey, func(i, j int) bool {
		return bytes.Compare(SortableKey(byKey[i], KeyOptions{}), SortableKey(byKey[j], KeyOptions{})) < 0
	})

	if !reflect.DeepEqual(entryLabels(byKey), entryLabels(byCompare)) {
		t.Fatalf("SortableKey order = %#v, want %#v", entryLabels(byKey), entryLabels(byCompare))
	}
}

func TestDescendantsPrefixScansSubtree(t *testing.T) {
	opts := KeyOptions{Prefix: []byte("folder:")}
	entries := sortedTestEntries(opts)
	dir := Entry{Path: "a/dir", Kind: KindDirectory}
	prefix := DescendantsPrefix(dir, opts)
	start := sort.Search(len(entries), func(i int) bool {
		return bytes.Compare(SortableKey(entries[i], opts), prefix) >= 0
	})

	var got []Entry
	for i := start; i < len(entries); i++ {
		key := SortableKey(entries[i], opts)
		if !IsDescendantKey(key, dir, opts) {
			break
		}
		got = append(got, entries[i])
	}

	want := []Entry{
		{Path: "a/dir/file.txt", Kind: KindFile},
		{Path: "a/dir/link", Kind: KindSymlink},
		{Path: "a/dir/sub", Kind: KindDirectory},
		{Path: "a/dir/sub/deep.txt", Kind: KindFile},
	}
	if !reflect.DeepEqual(entryLabels(got), entryLabels(want)) {
		t.Fatalf("subtree scan = %#v, want %#v", entryLabels(got), entryLabels(want))
	}
}

func TestDirectChildrenAreContiguousBeforeGrandchildren(t *testing.T) {
	opts := KeyOptions{Prefix: []byte("folder:")}
	entries := sortedTestEntries(opts)
	dir := Entry{Path: "a", Kind: KindDirectory}

	var got []Entry
	for _, entry := range entries {
		if IsDirectChild(entry, dir) {
			got = append(got, entry)
			continue
		}
		if len(got) > 0 && IsInSubtree(entry, dir) {
			break
		}
	}

	want := []Entry{
		{Path: "a/file.txt", Kind: KindFile},
		{Path: "a/link", Kind: KindSymlink},
		{Path: "a/special", Kind: KindSpecial},
		{Path: "a/dir", Kind: KindDirectory},
		{Path: "a/z-later", Kind: KindDirectory},
	}
	if !reflect.DeepEqual(entryLabels(got), entryLabels(want)) {
		t.Fatalf("direct children = %#v, want %#v", entryLabels(got), entryLabels(want))
	}
}

func TestParseSortableKeyRoundTrip(t *testing.T) {
	opts := KeyOptions{Prefix: []byte("fs:p:root:")}
	tests := []Entry{
		{Path: "", Kind: KindDirectory},
		{Path: "./a//file.txt", Kind: KindFile},
		{Path: `a\b\dir\`, Kind: KindDirectory},
		{Path: "a/link/", Kind: KindSymlink},
		{Path: "a/device", Kind: KindSpecial},
	}

	for _, tt := range tests {
		wantPath := NormalizePath(tt.Path)
		wantClass := KindClass(tt.Kind)
		got, err := ParseSortableKey(SortableKey(tt, opts), opts)
		if err != nil {
			t.Fatalf("ParseSortableKey(%#v) error = %v", tt, err)
		}
		if got.Path != wantPath || got.Class != wantClass {
			t.Fatalf("ParseSortableKey(%#v) = %#v, want path %q class %v", tt, got, wantPath, wantClass)
		}
	}
}

func TestRootDescendantsPrefixUsesDedicatedPrefix(t *testing.T) {
	opts := KeyOptions{Prefix: []byte("root:")}
	prefix := DescendantsPrefix(Entry{Path: "", Kind: KindDirectory}, opts)
	if !bytes.Equal(prefix, opts.Prefix) {
		t.Fatalf("root descendants prefix = %q, want %q", prefix, opts.Prefix)
	}
	if !IsDescendantKey(SortableKey(Entry{Path: "a.txt", Kind: KindFile}, opts), Entry{Path: "", Kind: KindDirectory}, opts) {
		t.Fatal("root descendants prefix did not match child key")
	}
	if IsDescendantKey(SortableKey(Entry{Path: "a.txt", Kind: KindFile}, KeyOptions{Prefix: []byte("other:")}), Entry{Path: "", Kind: KindDirectory}, opts) {
		t.Fatal("root descendants prefix matched another prefix")
	}
}

func TestNormalizeAndMarkerPath(t *testing.T) {
	if got := NormalizePath("/"); got != "" {
		t.Fatalf("NormalizePath(root) = %q, want empty", got)
	}
	if got := NormalizePath("/a/file.txt"); got != "a/file.txt" {
		t.Fatalf("NormalizePath(absolute file) = %q, want relative path", got)
	}
	if got := MarkerPath(Entry{Path: "a/dir", Kind: KindDirectory}); got != "a/dir/" {
		t.Fatalf("MarkerPath(dir) = %q, want directory marker", got)
	}
	if got := MarkerPath(Entry{Path: "a/link/", Kind: KindSymlink}); got != "a/link" {
		t.Fatalf("MarkerPath(symlink) = %q, want file-like marker", got)
	}
}

func TestParseSortableKeyRejectsClassMismatchMarkers(t *testing.T) {
	opts := KeyOptions{Prefix: []byte("p:")}
	key := append([]byte(nil), opts.Prefix...)
	key = append(key, '5', 'a')
	key = append(key, componentSeparator...)
	key = append(key, '9', 'b')
	if _, err := ParseSortableKey(key, opts); err == nil {
		t.Fatal("ParseSortableKey accepted invalid final marker")
	}
}

func sortedTestEntries(opts KeyOptions) []Entry {
	entries := testEntries()
	sort.Slice(entries, func(i, j int) bool {
		return bytes.Compare(SortableKey(entries[i], opts), SortableKey(entries[j], opts)) < 0
	})
	return entries
}

func testEntries() []Entry {
	return []Entry{
		{Path: "z.txt", Kind: KindFile},
		{Path: "a", Kind: KindFile},
		{Path: "a", Kind: KindDirectory},
		{Path: "a/dir", Kind: KindDirectory},
		{Path: "a/dir/file.txt", Kind: KindFile},
		{Path: "a/dir/link", Kind: KindSymlink},
		{Path: "a/dir/sub", Kind: KindDirectory},
		{Path: "a/dir/sub/deep.txt", Kind: KindFile},
		{Path: "a/file.txt", Kind: KindFile},
		{Path: "a/link", Kind: KindSymlink},
		{Path: "a/special", Kind: KindSpecial},
		{Path: "a/z-later", Kind: KindDirectory},
		{Path: "b", Kind: KindDirectory},
		{Path: "b/file.txt", Kind: KindFile},
	}
}

func entryLabels(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = MarkerPath(entry)
		if entry.Kind != KindDirectory {
			out[i] += "#file"
		}
	}
	return out
}
