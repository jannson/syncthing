// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

package pathorder

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

type Kind uint8

const (
	KindFile Kind = iota
	KindDirectory
	KindSymlink
	KindSpecial
)

type Class uint8

const (
	ClassFileLike Class = iota
	ClassDirectory
)

type Entry struct {
	Path string
	Kind Kind
}

type KeyOptions struct {
	Prefix []byte
}

type KeyPath struct {
	Path  string
	Class Class
}

var componentSeparator = []byte{1, 255}

func NormalizePath(name string) string {
	name = filepath.ToSlash(strings.TrimSpace(name))
	name = strings.TrimSuffix(name, "/")
	if name == "" || name == "." {
		return ""
	}
	clean := path.Clean(name)
	if clean == "." || clean == "/" {
		return ""
	}
	clean = strings.TrimPrefix(clean, "/")
	return strings.TrimSuffix(clean, "/")
}

func NormalizeEntry(entry Entry) Entry {
	entry.Path = NormalizePath(entry.Path)
	return entry
}

func MarkerPath(entry Entry) string {
	entry = NormalizeEntry(entry)
	if entry.Kind == KindDirectory && entry.Path != "" {
		return entry.Path + "/"
	}
	return strings.TrimSuffix(entry.Path, "/")
}

func SortableKey(entry Entry, opts KeyOptions) []byte {
	entry = NormalizeEntry(entry)
	markerPath := MarkerPath(entry)
	isDir := entry.Kind == KindDirectory
	if strings.HasSuffix(markerPath, "/") {
		markerPath = strings.TrimSuffix(markerPath, "/")
		isDir = true
	}

	parts := []string{""}
	if markerPath != "" {
		parts = strings.Split(markerPath, "/")
	}

	size := len(opts.Prefix) + len(markerPath) + len(parts) + (len(parts)-1)*len(componentSeparator)
	key := make([]byte, 0, size)
	key = append(key, opts.Prefix...)
	for i, part := range parts {
		if i > 0 {
			key = append(key, componentSeparator...)
		}
		switch {
		case i < len(parts)-1:
			key = append(key, '5')
		case isDir:
			key = append(key, '3')
		default:
			key = append(key, '1')
		}
		key = append(key, part...)
	}
	return key
}

func ParseSortableKey(key []byte, opts KeyOptions) (KeyPath, error) {
	if len(opts.Prefix) > 0 {
		if !bytes.HasPrefix(key, opts.Prefix) {
			return KeyPath{}, fmt.Errorf("pathorder: sortable key missing prefix")
		}
		key = key[len(opts.Prefix):]
	}
	if len(key) == 0 {
		return KeyPath{}, fmt.Errorf("pathorder: empty sortable key")
	}

	parts := bytes.Split(key, componentSeparator)
	components := make([]string, len(parts))
	for i, part := range parts {
		if len(part) == 0 {
			return KeyPath{}, fmt.Errorf("pathorder: empty sortable path component")
		}
		marker := part[0]
		if i < len(parts)-1 {
			if marker != '5' {
				return KeyPath{}, fmt.Errorf("pathorder: invalid intermediate sortable path marker %q", marker)
			}
		} else if marker != '1' && marker != '3' {
			return KeyPath{}, fmt.Errorf("pathorder: invalid final sortable path marker %q", marker)
		}
		components[i] = string(part[1:])
	}
	if bytes.HasSuffix(key, []byte{1}) {
		return KeyPath{}, fmt.Errorf("pathorder: truncated sortable path separator")
	}

	class := ClassFileLike
	if parts[len(parts)-1][0] == '3' {
		class = ClassDirectory
	}
	return KeyPath{Path: NormalizePath(strings.Join(components, "/")), Class: class}, nil
}

func DescendantsPrefix(dir Entry, opts KeyOptions) []byte {
	dir = NormalizeEntry(Entry{Path: dir.Path, Kind: KindDirectory})
	prefix := append([]byte(nil), opts.Prefix...)
	if dir.Path == "" {
		return prefix
	}
	parts := strings.Split(dir.Path, "/")
	for i, part := range parts {
		if i > 0 {
			prefix = append(prefix, componentSeparator...)
		}
		prefix = append(prefix, '5')
		prefix = append(prefix, part...)
	}
	prefix = append(prefix, componentSeparator...)
	return prefix
}

func IsDescendantKey(key []byte, dir Entry, opts KeyOptions) bool {
	return bytes.HasPrefix(key, DescendantsPrefix(dir, opts))
}

func IsInSubtree(child, dir Entry) bool {
	child = NormalizeEntry(child)
	dir = NormalizeEntry(Entry{Path: dir.Path, Kind: KindDirectory})
	if dir.Path == "" {
		return true
	}
	if child.Path == dir.Path {
		return true
	}
	return strings.HasPrefix(child.Path, dir.Path+"/")
}

func IsDirectChild(child, dir Entry) bool {
	child = NormalizeEntry(child)
	dir = NormalizeEntry(Entry{Path: dir.Path, Kind: KindDirectory})
	if child.Path == dir.Path || !IsInSubtree(child, dir) {
		return false
	}
	remainder := child.Path
	if dir.Path != "" {
		remainder = strings.TrimPrefix(child.Path, dir.Path+"/")
	}
	return remainder != "" && !strings.Contains(remainder, "/")
}

func KindClass(kind Kind) Class {
	if kind == KindDirectory {
		return ClassDirectory
	}
	return ClassFileLike
}

func Compare(a, b Entry) int {
	return compareMarkerPaths(MarkerPath(a), MarkerPath(b))
}

func Less(a, b Entry) bool {
	return Compare(a, b) < 0
}

func compareMarkerPaths(a, b string) int {
	if a == "" || b == "" {
		return strings.Compare(a, b)
	}

	aDir := strings.HasSuffix(a, "/")
	bDir := strings.HasSuffix(b, "/")
	a = strings.TrimSuffix(a, "/")
	b = strings.TrimSuffix(b, "/")

	aLast, bLast := 0, 0
	for {
		aNext := strings.Index(a[aLast:], "/")
		bNext := strings.Index(b[bLast:], "/")
		switch {
		case aNext >= 0 && bNext < 0:
			return 1
		case bNext >= 0 && aNext < 0:
			return -1
		case aNext >= 0 && bNext >= 0:
			aNext += aLast
			bNext += bLast
			if cmp := strings.Compare(a[aLast:aNext], b[bLast:bNext]); cmp != 0 {
				return cmp
			}
			aLast = aNext + 1
			bLast = bNext + 1
		default:
			if aDir && !bDir {
				return 1
			}
			if !aDir && bDir {
				return -1
			}
			return strings.Compare(a[aLast:], b[bLast:])
		}
	}
}
