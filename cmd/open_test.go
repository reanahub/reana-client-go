/*
This file is part of REANA.
Copyright (C) 2022, 2023, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reanahub/reana-client-go/pkg/config"

	"github.com/spf13/viper"
)

var openPathTemplate = "/api/workflows/%s/open/%s"
var infoURL = "/api/info"

func TestOpen(t *testing.T) {
	workflowName := "my_workflow"
	tests := map[string]TestCmdParams{
		"success default": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(openPathTemplate, workflowName, config.InteractiveSessionTypes[0]): {
					statusCode:   http.StatusOK,
					responseFile: "open_jupyter.json",
				},
				infoURL: {
					statusCode:   http.StatusOK,
					responseFile: "info_big.json",
				},
			},
			args: []string{"-w", workflowName},
			expectedStdout: []string{
				"Interactive session opened successfully",
				"/test/jupyter?token=session-secret",
			},
			expectedStderr: []string{
				"It could take several minutes to start the interactive session.",
				"Please note that it will be automatically closed after 7 days of inactivity.",
			},
		},
		"success no autoclosure": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(openPathTemplate, workflowName, config.InteractiveSessionTypes[0]): {
					statusCode:   http.StatusOK,
					responseFile: "open_jupyter.json",
				},
				infoURL: {
					statusCode:   http.StatusOK,
					responseFile: "info_small.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				"Interactive session opened successfully",
				"/test/jupyter?token=session-secret",
				"It could take several minutes to start the interactive session.",
			},
		},
		"success empty max_inactivity_time": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(openPathTemplate, workflowName, config.InteractiveSessionTypes[0]): {
					statusCode:   http.StatusOK,
					responseFile: "open_jupyter.json",
				},
				infoURL: {
					statusCode:   http.StatusOK,
					responseFile: "info_empty_inactivity_period.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				"Interactive session opened successfully",
				"/test/jupyter?token=session-secret",
				"It could take several minutes to start the interactive session.",
			},
		},
		"success extra args": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(openPathTemplate, workflowName, "jupyter"): {
					statusCode:   http.StatusOK,
					responseFile: "open_jupyter.json",
				},
				infoURL: {
					statusCode:   http.StatusOK,
					responseFile: "info_big.json",
				},
			},
			args: []string{"-w", workflowName, "-i", "image", "jupyter"},
			expected: []string{
				"Interactive session opened successfully",
				"/test/jupyter?token=session-secret",
				"It could take several minutes to start the interactive session.",
				"Please note that it will be automatically closed after 7 days of inactivity.",
			},
		},
		"invalid session type": {
			args: []string{"-w", workflowName, "invalid"},
			expected: []string{
				fmt.Sprintf(
					"invalid value for 'interactive-session-type': 'invalid' is not part of '%s'",
					strings.Join(config.InteractiveSessionTypes, "', '"),
				),
			},
			wantError: true,
		},
		"workflow already open": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(openPathTemplate, workflowName, "jupyter"): {
					statusCode:   http.StatusNotFound,
					responseFile: "open_already_open.json",
				},
			},
			args:      []string{"-w", workflowName},
			expected:  []string{"Interactive session is already open"},
			wantError: true,
		},
		"workflow being modified": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(openPathTemplate, workflowName, "jupyter"): {
					statusCode:   http.StatusConflict,
					responseFile: "open_workflow_being_modified.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				"The workflow workspace is currently being modified.",
			},
			wantError: true,
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.cmd = "open"
			testCmdRun(t, params)
		})
	}
}

func TestOpenReportsSuccessWhenSessionSecretFetchFails(t *testing.T) {
	workflowName := "my_workflow"
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == fmt.Sprintf(openPathTemplate, workflowName, config.InteractiveSessionTypes[0]):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(
					[]byte(`{"path": "/session1", "info": {}}`),
				)
			case strings.HasSuffix(r.URL.Path, "/interactive-session-secret"):
				w.WriteHeader(http.StatusInternalServerError)
			case r.URL.Path == "/api/info":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{}`))
			default:
				t.Errorf("unexpected request to %q", r.URL.Path)
			}
		},
	))
	defer server.Close()

	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)

	stdout, stderr, err := executeCommandStreams(
		NewRootCmd(),
		"open",
		"-t",
		"1234",
		"-w",
		workflowName,
	)
	if err != nil {
		t.Fatalf("expected the open to succeed, got %v", err)
	}
	for _, want := range []string{
		"Interactive session opened successfully",
		server.URL + "/session1\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("expected stdout to contain %q, got:\n%s", want, stdout)
		}
	}
	for _, want := range []string{
		"its access token could not be retrieved",
		"Run `reana-client-go list --sessions` to get the full URL.",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("expected stderr to contain %q, got:\n%s", want, stderr)
		}
	}
	if strings.Contains(stdout+stderr, "token=") {
		t.Errorf("expected no token in the URL, got:\n%s%s", stdout, stderr)
	}
}

func TestOpenStopsWhenSessionSecretFetchIsUnauthorised(t *testing.T) {
	workflowName := "my_workflow"
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == fmt.Sprintf(openPathTemplate, workflowName, config.InteractiveSessionTypes[0]):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(
					[]byte(`{"path": "/session1", "info": {}}`),
				)
			case strings.HasSuffix(r.URL.Path, "/interactive-session-secret"):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message": "Invalid access token."}`))
			default:
				t.Errorf("unexpected request to %q", r.URL.Path)
			}
		},
	))
	defer server.Close()

	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)

	_, err := ExecuteCommand(
		NewRootCmd(),
		"open",
		"-t",
		"1234",
		"-w",
		workflowName,
	)
	if err == nil || !strings.Contains(err.Error(), "Invalid access token.") {
		t.Fatalf("expected the server's 401 message, got %v", err)
	}
}
