/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

// Package serverreply tells users what the REANA server says in error replies.
//
// Clients keep talking to newer servers, which may answer with statuses that
// the client's OpenAPI specification does not declare, or with replies that
// are not JSON, for example from a proxy.
package serverreply

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode"
)

// ExcerptLength is the maximum length of the excerpt shown for an error reply
// that is not JSON.
const ExcerptLength = 200

var markup = regexp.MustCompile(`<[^>]*>`)

// JSONMessage returns the non-blank message of a JSON reply, or "".
func JSONMessage(body []byte) string {
	var reply map[string]any
	if json.Unmarshal(body, &reply) != nil {
		return ""
	}
	message, ok := reply["message"].(string)
	if !ok || strings.TrimSpace(message) == "" {
		return ""
	}
	return message
}

// Explanation returns the server's explanation in an error reply: the message
// of a JSON reply, an excerpt of the text of a reply that is not JSON, or "".
func Explanation(body []byte) string {
	if message := JSONMessage(body); message != "" {
		return message
	}
	if json.Valid(body) {
		return ""
	}
	return excerpt(body)
}

// Message returns what the server says in an error reply: the message of a
// JSON reply, otherwise the status and a short excerpt of the text of the
// reply.
func Message(code int, status string, body []byte) string {
	if message := JSONMessage(body); message != "" {
		return message
	}
	if strings.TrimSpace(status) == "" {
		status = strings.TrimSpace(
			fmt.Sprintf("%d %s", code, http.StatusText(code)),
		)
	}
	text := excerpt(body)
	if text == "" {
		return status
	}
	return status + ": " + text
}

// excerpt returns a short excerpt of the text of a reply, without markup.
func excerpt(body []byte) string {
	// Show text only, without markup, control characters or long lines.
	text := markup.ReplaceAllString(string(bytes.ToValidUTF8(body, nil)), " ")
	text = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, text)), " ")
	if runes := []rune(text); len(runes) > ExcerptLength {
		text = strings.TrimRight(string(runes[:ExcerptLength]), " ") + "..."
	}
	return text
}
