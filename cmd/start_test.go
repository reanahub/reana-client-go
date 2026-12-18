/*
This file is part of REANA.
Copyright (C) 2022, 2025, 2026 CERN.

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

var startPathTemplate = "/api/workflows/%s/start"
var paramsPathTemplate = "/api/workflows/%s/parameters"

func TestStartRendersValidationWarnings(t *testing.T) {
	server := httptest.NewTLSServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(
				`{"message":"started","status":"running","user":"u",` +
					`"workflow_id":"id","workflow_name":"my_workflow",` +
					`"validation_warnings":[{"message":"using latest tag"}]}`,
			))
		}),
	)
	defer server.Close()
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)

	out, err := ExecuteCommand(
		NewRootCmd(), "start", "-t", "1234", "-w", "my_workflow",
	)
	if err != nil {
		t.Fatalf("start failed: %v", err)
	}
	if !strings.Contains(out, "using latest tag") {
		t.Errorf("expected validation warning in output, got %q", out)
	}
}

func TestStart(t *testing.T) {
	// Deactivate the sleep used with the --follow flag
	oldInterval := config.CheckInterval
	config.CheckInterval = 0
	t.Cleanup(func() {
		config.CheckInterval = oldInterval
	})

	workflowName := "my_workflow"
	tests := map[string]TestCmdParams{
		"default": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				workflowName + " is running",
			},
		},
		"failed at start": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "common_failed.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				workflowName + " has failed",
			},
			wantError: true,
		},
		"valid options": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(paramsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_params_multiple.json",
				},
			},
			args: []string{
				"-w", workflowName, "-o", "CACHE=cache", "-o", "FROM=from",
			},
			expected: []string{
				workflowName + " is running",
			},
		},
		"valid parameters": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(paramsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_params_multiple.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"-p",
				"data=results/data2.root",
				"-p",
				"events=100",
			},
			expected: []string{
				workflowName + " is running",
			},
		},
		"unsupported option": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(paramsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_params_multiple.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"-o",
				"CACHE=cache",
				"-o",
				"INVALID=invalid",
			},
			expected: []string{
				"operational option 'INVALID' not supported",
			},
			wantError: true,
		},
		"option not supported for workflow type": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(paramsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_params_multiple.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"-o",
				"CACHE=cache",
				"-o",
				"report=report",
			},
			expected: []string{
				"operational option 'report' not supported for serial workflows",
			},
			wantError: true,
		},
		"parameter not specified": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(paramsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_params_multiple.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"-p",
				"data=results/data2.root",
				"-p",
				"invalid=100",
			},
			expected: []string{
				"given parameter - invalid, is not in reana.yaml",
				workflowName + " is running",
			},
		},
		"validated options and parameters": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(paramsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_params_only_data.json",
				},
			},
			args: []string{
				"-w", workflowName, "-o", "TARGET=translated",
				"-p", "data=results/data2.root",
				"-p", "invalid=100",
				"-p", "removed=test",
			},
			expected: []string{
				"given parameter - invalid, is not in reana.yaml",
				"given parameter - removed, is not in reana.yaml",
				workflowName + " is running",
			},
		},
		"workflow already finished": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusForbidden,
					responseFile: "start_already_finished.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				"Workflow my_workflow is already finished and cannot be started again.",
			},
			wantError: true,
		},
		"follow stopped": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(statusPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "status_stopped.json",
				},
			},
			args: []string{"-w", workflowName, "--follow"},
			expected: []string{
				workflowName + " has been stopped",
			},
			wantError: true,
		},
		"follow finished": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
				fmt.Sprintf(statusPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "status_finished.json",
				},
				fmt.Sprintf(lsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "ls_complete.json",
				},
			},
			args: []string{"-w", workflowName, "--follow"},
			expected: []string{
				workflowName + " is running",
				workflowName + " has finished",
				"Listing workflow output files...",
				"/api/workflows/my_workflow/workspace/code/gendata.C",
				"/api/workflows/my_workflow/workspace/results/data.root",
			},
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.cmd = "start"
			testCmdRun(t, params)
		})
	}
}
