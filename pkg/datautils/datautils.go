/*
This file is part of REANA.
Copyright (C) 2022, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

// Package datautils gives extra functions to manipulate data structures like strings and slices.
package datautils

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// HasAnyPrefix checks if the string s has any prefixes, by running strings.HasPrefix for each one.
func HasAnyPrefix(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// FromIsoToTimestamp converts a string date in the ISO format to a timestamp.
func FromIsoToTimestamp(date string) (time.Time, error) {
	timestamp, err := time.Parse("2006-01-02T15:04:05", date)

	if err != nil {
		return time.Time{}, err
	}
	return timestamp, nil
}

// SplitLinesNoEmpty splits a given string into a list where each line is a list item.
// In contrary to strings.Split, SplitLinesNoEmpty ignores empty lines.
func SplitLinesNoEmpty(str string) []string {
	splitFn := func(c rune) bool {
		return c == '\n'
	} // Ignores empty string after \n, unlike strings.Split
	lines := strings.FieldsFunc(
		str,
		splitFn,
	)
	return lines
}

// SplitKeyValue parses a string in the format 'key=value' and returns them.
func SplitKeyValue(str string) (string, string, error) {
	if !strings.Contains(str, "=") {
		return "", "", errors.New(
			"wrong input format. Please use key=value",
		)
	}

	keyAndValue := strings.SplitN(str, "=", 2)
	return keyAndValue[0], keyAndValue[1], nil
}

// RemoveFromSlice removed the given elem from the slice.
func RemoveFromSlice[T comparable](slice []T, elem T) []T {
	for i, other := range slice {
		if other == elem {
			return append(slice[:i], slice[i+1:]...)
		}
	}
	return slice
}

// DecodeJSONObject decodes a JSON object and keeps its numbers as written.
func DecodeJSONObject(data []byte) (map[string]any, error) {
	var object map[string]any
	if err := DecodeJSON(data, &object); err != nil {
		return nil, err
	}
	if object == nil {
		return nil, errors.New("JSON value is not an object")
	}
	return object, nil
}

// DecodeJSON decodes a single JSON value into value, keeping its numbers as
// written, and rejects any data that follows it.
func DecodeJSON(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after JSON value")
	}
	return nil
}
