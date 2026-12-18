/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package fileutils

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// IgnorePatterns holds the patterns of a .gitignore or .reanaignore file.
type IgnorePatterns struct {
	matcher gitignore.Matcher
}

// negatedBracket finds "[!", which Git reads as a negated bracket
// expression but Go's path matching reads as a literal exclamation mark.
var negatedBracket = regexp.MustCompile(`(^|[^\\])\[!`)

// ParseIgnorePatterns parses the content of an ignore file.
func ParseIgnorePatterns(content string) *IgnorePatterns {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	var patterns []gitignore.Pattern
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		line = negatedBracket.ReplaceAllString(line, "$1[^")
		patterns = append(patterns, gitignore.ParsePattern(line, nil))
	}
	return &IgnorePatterns{matcher: gitignore.NewMatcher(patterns)}
}

// Match tells whether the patterns exclude the file.
func (ignore *IgnorePatterns) Match(path string) bool {
	path = filepath.ToSlash(path)
	if strings.HasPrefix(path, "/") {
		path = path[1:]
	} else {
		path = strings.TrimPrefix(path, "./")
	}
	return ignore.matcher.Match(strings.Split(path, "/"), false)
}
