/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package fileutils

import (
	"runtime"
	"testing"
)

// The expected results come from the pathspec Python package, which the
// Python client uses with its "gitwildmatch" patterns. Known differences,
// all rare, come from go-git: some "**" patterns such as "**/*/x",
// "data/**.log" or "**/tmp/*.root" with nested "tmp" directories, "//"
// in a pattern, and some bracket expressions such as "[]]x" or "[a-z-]".
func TestIgnorePatternsMatchLikePathspec(t *testing.T) {
	tests := []struct {
		patterns string
		path     string
		ignored  bool
	}{
		{"*.root", "data/big.root", true},
		{"*.root", "data/big.txt", false},
		{"/data/top.txt", "data/top.txt", true},
		{"/data/top.txt", "data/sub/top.txt", false},
		{"tmp/", "data/tmp/scratch", true},
		{"tmp/", "data/tmp", false},
		{"data/[!0-9]*.txt", "data/a.txt", true},
		{"data/[!0-9]*.txt", "data/7.txt", false},
		{"data/[^0-9]*.txt", "data/7.txt", false},
		{"a/**/c", "a/c", true},
		{"a/**/c", "a/x/y/c", true},
		{"*\n!*/\n!*.py", "data/secret.pem", false},
		{"*\n!data/\n!data/keep.txt", "data/secret.pem", false},
		{"*.txt\n!data/keep.txt", "data/keep.txt", false},
		{"*.txt\n!data/keep.txt", "data/other.txt", true},
		{"?.txt", "a.txt", true},
		{"?.txt", "ab.txt", false},
		{"foo\\ ", "foo ", true},
		{"foo  ", "foo", true},
		{"\\#hash", "#hash", true},
		{"#hash", "#hash", false},
		{"x[", "x[", false},
		{"*.root\r\n!keep.root", "keep.root", false},
		{"*.root", "./data/big.root", true},
	}
	for _, test := range tests {
		ignore := ParseIgnorePatterns(test.patterns)
		if got := ignore.Match(test.path); got != test.ignored {
			t.Errorf(
				"Patterns %q, path %q: ignored is %v, want %v",
				test.patterns, test.path, got, test.ignored,
			)
		}
	}
}

func TestIgnorePatternsKeepBackslashesInPosixNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("A backslash separates paths on Windows")
	}
	if !ParseIgnorePatterns("data/*.txt").Match("data/a\\b.txt") {
		t.Error("Expected data/*.txt to exclude a file named a\\b.txt")
	}
}
