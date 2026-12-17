// This file is part of REANA.
// Copyright (C) 2022, 2025, 2026 CERN.
//
// REANA is free software; you can redistribute it and/or modify it
// under the terms of the MIT License; see LICENSE file for more details.

package cmd

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/pkg/errorhandler"

	"github.com/spf13/viper"
)

var pingServerPath = "/api/you"

func TestPing(t *testing.T) {
	params := TestCmdParams{
		cmd: "ping",
		serverResponses: map[string]ServerResponse{
			pingServerPath: {
				statusCode:   http.StatusOK,
				responseFile: "ping.json",
			},
		},
		expected: []string{
			"REANA server version: 0.9.0a5",
			"Authenticated as: <john.doe@example.org>",
		},
	}
	testCmdRun(t, params)
}

func TestUnreachableServer(t *testing.T) {
	// Use localhost:1 to simulate an unreachable server and avoid DNS resolution hangs in CI.
	// Connection to port 1 on localhost is immediately refused, producing the same
	// *url.Error that triggers the "not found" error message.
	viper.Set("server-url", "https://localhost:1")
	t.Cleanup(func() {
		viper.Reset()
	})

	rootCmd := NewRootCmd()
	output, err := ExecuteCommand(rootCmd, "ping", "-t", "1234")

	if err == nil {
		t.Errorf("Expected an error, instead got '%s'", output)
	}

	expectedErr := "Could not connect to https://localhost:1 (from saved login): The connection was refused. Check that the server is running and reachable."
	if errorhandler.HandleApiError(err).Error() != expectedErr {
		t.Errorf(
			"Expected server not found error, instead got '%s'",
			err.Error(),
		)
	}
}

func TestPingErrorReportsStalledServer(t *testing.T) {
	err := pingError("https://reana.example", &url.Error{
		Op:  "Get",
		URL: "https://reana.example/api/you",
		Err: &client.ResponseStalledError{Timeout: 5 * time.Minute},
	})
	want := "REANA server sent no data for 5 minutes"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected %q, got %v", want, err)
	}
	if strings.Contains(err.Error(), "Could not connect") {
		t.Fatalf("stalled server reported as connection failure: %v", err)
	}
}
