/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-openapi/runtime"
)

func TestServerErrorKeepsTheOriginalError(t *testing.T) {
	original := errors.New("generated client error")
	var err error = &ServerError{Err: original, Message: "Upgrade."}
	if err.Error() != "Upgrade." {
		t.Errorf("expected the server's message, got %q", err)
	}
	if !errors.Is(err, original) {
		t.Error("expected the original error to stay available")
	}
}

type fakeClientResponse struct {
	code int
	body []byte
}

func (r fakeClientResponse) Code() int { return r.code }

func (r fakeClientResponse) Message() string            { return "400 Bad Request" }
func (r fakeClientResponse) GetHeader(string) string    { return "" }
func (r fakeClientResponse) GetHeaders(string) []string { return nil }
func (r fakeClientResponse) Body() io.ReadCloser {
	return io.NopCloser(bytes.NewReader(r.body))
}

func TestServerErrorReaderKeepsLargeReplies(t *testing.T) {
	// A declared error reply with a large field before its message.
	details := strings.Repeat("x", 1024*1024)
	body, _ := json.Marshal(map[string]string{
		"details": details,
		"message": "Upgrade.",
	})
	var decoded struct{ Details string }
	reader := serverErrorReader(runtime.ClientResponseReaderFunc(
		func(response runtime.ClientResponse, _ runtime.Consumer) (any, error) {
			if err := json.NewDecoder(response.Body()).Decode(&decoded); err != nil {
				return nil, err
			}
			return nil, errors.New("declared error")
		},
	))

	_, err := reader.ReadResponse(
		fakeClientResponse{code: http.StatusBadRequest, body: body}, nil,
	)

	if err == nil || err.Error() != "Upgrade." {
		t.Errorf("expected the server's message, got %v", err)
	}
	var serverError *ServerError
	if !errors.As(err, &serverError) ||
		serverError.Status != http.StatusBadRequest {
		t.Errorf("expected the reply's status, got %v", err)
	}
	if decoded.Details != details {
		t.Error("expected the generated reader to get the whole reply")
	}
}

func TestServerErrorReaderRefusesTooLargeReplies(t *testing.T) {
	reader := serverErrorReader(runtime.ClientResponseReaderFunc(
		func(runtime.ClientResponse, runtime.Consumer) (any, error) {
			t.Error("expected no reading of a too large reply")
			return nil, nil
		},
	))

	_, err := reader.ReadResponse(fakeClientResponse{
		code: http.StatusBadRequest,
		body: make([]byte, maxAPIResponseBytes+1),
	}, nil)

	if !errors.Is(err, ErrResponseTooLarge) {
		t.Errorf("expected ErrResponseTooLarge, got %v", err)
	}
}
