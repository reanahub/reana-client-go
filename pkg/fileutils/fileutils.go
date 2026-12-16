/*
This file is part of REANA.
Copyright (C) 2022, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

// Package fileutils gives extra utils to work with the filesystem.
package fileutils

import (
	"os"
	"path/filepath"
	"strings"
)

// CreateFile provides a way to create a new file ensuring the file path is present.
func CreateFile(name string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(name), os.ModePerm); err != nil {
		return nil, err
	}
	return os.Create(name)
}

// IsSafeDownloadFileName reports whether a server-supplied download file name
// stays within the chosen output directory on the client platform.
//
// The name of a downloaded file comes from the server (through the
// Content-Disposition header) and is joined to the output directory before the
// file is written. Accept only a clean relative path that stays within that
// directory, and reject anything else. The platform-specific check is
// delegated to filepath.Localize, which accepts a slash-separated relative
// path and rejects a rooted, drive or UNC name, a "." or ".." component, a
// trailing separator, and — on Windows — a backslash separator, a drive or
// data-stream colon, and a reserved device name. The leading check also covers
// the bare "." that Localize would otherwise accept. Ordinary nested names
// such as "results/plot.png" are kept.
func IsSafeDownloadFileName(name string) bool {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsRune(name, 0) {
		return false
	}
	_, err := filepath.Localize(name)
	return err == nil
}
