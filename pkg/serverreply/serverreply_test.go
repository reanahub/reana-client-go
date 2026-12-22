/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package serverreply

import (
	"net/http"
	"strings"
	"testing"
)

func TestMessage(t *testing.T) {
	tests := map[string]struct {
		code     int
		status   string
		body     string
		expected string
	}{
		"json message": {
			426, "426 Upgrade Required", `{"message":"Upgrade."}`, "Upgrade.",
		},
		"json without message": {
			400, "400 Bad Request", `{"code":7}`, `400 Bad Request: {"code":7}`,
		},
		"blank message": {
			400, "400 Bad Request", `{"message":" "}`,
			`400 Bad Request: {"message":" "}`,
		},
		"html page": {
			502, "502 Bad Gateway",
			"<html><body><h1>502 Bad Gateway</h1>\n<hr>nginx</body></html>",
			"502 Bad Gateway: 502 Bad Gateway nginx",
		},
		"empty reply": {
			503, "503 Service Unavailable", "", "503 Service Unavailable",
		},
		"control characters": {
			500, "500 Internal Server Error", "down\x00\x1b[31m now\xff",
			"500 Internal Server Error: down [31m now",
		},
		"missing status": {499, "", "", "499"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			message := Message(test.code, test.status, []byte(test.body))
			if message != test.expected {
				t.Errorf("expected %q, got %q", test.expected, message)
			}
		})
	}
}

func TestExplanation(t *testing.T) {
	tests := map[string]struct{ body, expected string }{
		"json message":         {`{"message":"Upgrade."}`, "Upgrade."},
		"json without message": {`{"code":7}`, ""},
		"html page":            {"<h1>Upgrade.</h1>", "Upgrade."},
		"empty reply":          {"", ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Explanation([]byte(test.body)); got != test.expected {
				t.Errorf("expected %q, got %q", test.expected, got)
			}
		})
	}
}

func TestMessageIsShort(t *testing.T) {
	message := Message(
		http.StatusInternalServerError,
		"500 Internal Server Error",
		[]byte(strings.Repeat("é", 10000)),
	)
	expected := "500 Internal Server Error: " +
		strings.Repeat("é", ExcerptLength) + "..."
	if message != expected {
		t.Errorf("expected %q, got %q", expected, message)
	}
}
