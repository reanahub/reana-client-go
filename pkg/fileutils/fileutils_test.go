/*
This file is part of REANA.
Copyright (C) 2022, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package fileutils

import (
	"path"
	"runtime"
	"testing"
)

func TestCreateFile(t *testing.T) {
	tmpdir := t.TempDir()
	filePath := path.Join(tmpdir, "dir1/dir2/file.txt")

	file, err := CreateFile(filePath)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
	}
	got := file.Name()
	if got != filePath {
		t.Errorf("Expected %s, got %s", filePath, got)
	}
}

func TestIsSafeDownloadFileName(t *testing.T) {
	// Names that must be accepted or rejected on every platform.
	common := map[string]bool{
		"plot.png":         true,
		"results/plot.png": true,
		"a/b/c.txt":        true,
		"":                 false,
		".":                false,
		"..":               false,
		"./.":              false,
		"a/./b.txt":        false,
		"../outside.txt":   false,
		"a/../../x":        false,
		"results/../x":     false,
		"results/":         false,
		"results/.":        false,
		"a//b":             false,
		"/etc/passwd":      false,
		"with\x00nul":      false,
	}
	for name, want := range common {
		if got := IsSafeDownloadFileName(name); got != want {
			t.Errorf(
				"IsSafeDownloadFileName(%q) = %v, want %v",
				name,
				got,
				want,
			)
		}
	}

	// On Windows a backslash is a path separator and a drive or UNC prefix is
	// meaningful, so these spellings must be rejected there. On other platforms
	// a backslash is an ordinary file-name character, so the same names are a
	// harmless single component and stay accepted.
	windowsOnly := []string{
		"..\\outside.txt",
		"a\\b",
		"C:\\Windows\\x",
		"C:/Windows/x",
		"C:foo",
		"\\\\server\\share\\x",
	}
	for _, name := range windowsOnly {
		got := IsSafeDownloadFileName(name)
		if runtime.GOOS == "windows" && got {
			t.Errorf(
				"IsSafeDownloadFileName(%q) = true on Windows, want false",
				name,
			)
		}
	}
}
