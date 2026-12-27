/*
This file is part of REANA.
Copyright (C) 2022, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/spf13/cobra"

	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/filterer"

	"golang.org/x/exp/slices"
)

var logsPathTemplate = "/api/workflows/%s/logs"

func TestLogs(t *testing.T) {
	workflowName := "my_workflow"
	tests := map[string]TestCmdParams{
		"default": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete.json",
				},
			},
			args: []string{"-w", workflowName},
			expected: []string{
				"Workflow engine logs", "workflow logs",
				"Engine internal logs", "engine logs",
				"Service logs",
				"Component: scheduler", "Service: dask-service-12345abc",
				"scheduler dask logs",
				"Component: worker-1b35478060", "worker dask logs",
				"Job logs", "Step:", "job1", "Workflow ID:", "workflow_1",
				"Compute backend:", "Kubernetes", "Job ID:", "backend1",
				"Docker image:", "docker1", "Command:", "ls", "Status:", "finished",
				"Started:", "2022-07-20T12:09:09", "Finished:", "2022-07-20T19:09:09",
				"Logs:", "workflow 1 logs", "Step:", "job2",
			},
		},
		"component without logs": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_empty_component_logs.json",
				},
			},
			args: []string{"-w", workflowName},
			expectedStdout: []string{
				"Component: scheduler",
				"Component scheduler emitted no logs.",
			},
		},
		"without log information": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_empty.json",
				},
			},
			args: []string{"-w", workflowName},
			unwanted: []string{
				"Workflow engine logs", "Engine internal logs",
				"Job logs", "Step:", "job1",
			},
		},
		"with empty service logs": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_empty_service_logs.json",
				},
			},
			args:     []string{"-w", workflowName},
			expected: []string{"Workflow engine logs", "workflow logs"},
			unwanted: []string{
				"Service logs", "Service: dask-service-12345abc",
			},
		},
		"json": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete.json",
				},
			},
			args: []string{"-w", workflowName, "--json"},
			expected: []string{
				"\"workflow_logs\": \"workflow logs\"",
				"\"job_logs\": {", "\"1\": {",
				"\"workflow_uuid\": \"workflow_1\"",
				"\"logs\": \"workflow 1 logs\"",
				"\"service_logs\": {",
				"\"dask-service-12345abc\": [",
				"\"component\": \"scheduler\"",
				"\"content\": \"scheduler dask logs\"",
				"\"engine_specific\": \"engine logs\"",
			},
		},
		"with filters": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"--filter",
				"compute_backend=kubernetes",
			},
			expected: []string{"Step: job1"},
			unwanted: []string{"Step: job2"},
		},
		"missing step names": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete.json",
				},
			},
			args: []string{"-w", workflowName, "--filter", "step=3"},
			expectedStderr: []string{
				"Error:", "The logs of step(s) 3 were not found, check for spelling mistakes in the step names",
			},
		},
		"missing fields": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_incomplete.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"--filter",
				"compute_backend=kubernetes",
			},
			expectedStdout: []string{"Step: 1", "Step 1 emitted no logs."},
			unwanted: []string{
				"job1",
				"Workflow ID:", "workflow_1",
				"Logs:", "workflow 1 logs",
			},
		},
		"malformed filters": {
			args: []string{"-w", workflowName, "--filter", "name"},
			expected: []string{
				"wrong input format. Please use --filter filter_name=filter_value",
			},
			wantError: true,
		},
		"unexisting workflow": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, "invalid"): {
					statusCode:   http.StatusNotFound,
					responseFile: "common_invalid_workflow.json",
				},
			},
			args: []string{"-w", "invalid"},
			expected: []string{
				"REANA_WORKON is set to invalid, but that workflow does not exist.",
			},
			wantError: true,
		},
		"invalid page": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusBadRequest,
					responseFile: "common_invalid_page.json",
				},
			},
			args:      []string{"-w", workflowName, "--page", "0"},
			expected:  []string{"Field 'page': Must be at least 1."},
			wantError: true,
		},
		"invalid server url": {
			serverURL: "^^*invalid",
			args:      []string{"-w", workflowName},
			expected: []string{
				"REANA server URL must include scheme and host",
			},
			wantError: true,
		},
		"follow workflow": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete_live.json",
				},
				fmt.Sprintf(statusPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "status_finished.json",
				},
			},
			args:           []string{"-w", workflowName, "--follow", "-i", "0"},
			expectedStdout: []string{"workflow logs"},
			expectedStderr: []string{
				"Interval must be greater than or equal to 1, using default interval (10 s).",
				"==> Workflow has completed, you might want to rerun the command without the --follow flag.",
			},
			unwanted: []string{
				"job1",
				"step",
			},
		},
		"follow job with multiple steps, size and interval flags": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_running.json",
					additionalResponseFiles: []string{
						"logs_complete_live.json",
					},
				},
			},
			args: []string{
				"-w",
				workflowName,
				"--follow",
				"--filter",
				"step=job1",
				"--filter",
				"step=job2",
				"--size",
				"1",
				"-i",
				"1",
			},
			expectedStdout: []string{
				"workflow 1 logs",
			},
			expectedStderr: []string{
				"Only one step can be followed at a time, ignoring additional steps.",
				"Job has completed, you might want to rerun the command without the --follow flag.",
			},
		},
		"follow with json": {
			args:      []string{"-w", workflowName, "--follow", "--json"},
			wantError: true,
			expected:  []string{"--json and --follow cannot be used together"},
		},
		"follow job that does not exist": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_empty.json",
				},
			},
			args: []string{
				"-w",
				workflowName,
				"--follow",
				"--filter",
				"step=job1",
			},
			expected: []string{
				"step job1 not found",
			},
			wantError: true,
		},
		"follow logs when server returns logs error": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode: http.StatusInternalServerError,
				},
			},
			args:      []string{"-w", workflowName, "--follow"},
			wantError: true,
		},
		"follow logs when server returns status error": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete_live.json",
				},
				fmt.Sprintf(statusPathTemplate, workflowName): {
					statusCode: http.StatusInternalServerError,
				},
			},
			args:      []string{"-w", workflowName, "--follow"},
			wantError: true,
		},
		"follow logs when server returns html response": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "page.html",
				},
			},
			args: []string{"-w", workflowName, "--follow"},
			expected: []string{
				"invalid character '<' looking for beginning of value",
			},
			wantError: true,
		},
		"follow logs when server returns malformed logs": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_malformed.json",
				},
			},
			args: []string{"-w", workflowName, "--follow"},
			expected: []string{
				"invalid character 'm' looking for beginning of value",
			},
			wantError: true,
		},
		"follow logs when live logs are disabled": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_complete.json",
				},
			},
			args: []string{"-w", workflowName, "--follow"},
			expected: []string{
				"live logs are not enabled, please rerun the command without the --follow flag",
			},
			wantError: true,
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.cmd = "logs"
			testCmdRun(t, params)
		})
	}
}

func TestParseLogsFilters(t *testing.T) {
	tests := map[string]struct {
		filterInput []string
		wantError   bool
	}{
		"valid filters": {
			filterInput: []string{
				"compute_backend=kubernetes",
				"status=running",
				"docker_img=docker",
			},
		},
		"invalid filter key": {
			filterInput: []string{"invalid=kubernetes"},
			wantError:   true,
		},
		"invalid status filter": {
			filterInput: []string{"status=invalid"},
			wantError:   true,
		},
		"invalid compute backend filter": {
			filterInput: []string{"compute_backend=invalid"},
			wantError:   true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := parseLogsFilters(test.filterInput)
			if test.wantError && err == nil {
				t.Fatalf(
					"expected parseLogsFilters(%#v) to return an error but didn't",
					test.filterInput,
				)
			}
			if !test.wantError && err != nil {
				t.Fatalf(
					"parseLogsFilters(%#v) returned an unexpected error: %s",
					test.filterInput,
					err.Error(),
				)
			}
		})
	}

	t.Run("expected filter keys", func(t *testing.T) {
		filters, err := parseLogsFilters([]string{})
		if err != nil {
			t.Fatalf(
				"parseLogsFilters(%#v) returned an unexpected error: %s",
				[]string{},
				err.Error(),
			)
		}
		if !slices.Equal(filters.SingleFilterKeys, config.LogsSingleFilters) {
			t.Fatalf(
				"expected single filter keys to be %#v but got %#v",
				config.LogsSingleFilters,
				filters.SingleFilterKeys,
			)
		}
		if !slices.Equal(filters.MultiFilterKeys, config.LogsMultiFilters) {
			t.Fatalf(
				"expected multi filter keys to be %#v but got %#v",
				config.LogsMultiFilters,
				filters.MultiFilterKeys,
			)
		}
	})
}

func TestFilterJobLogs(t *testing.T) {
	jobLog := func(computeBackend, status, dockerImg string) map[string]any {
		return map[string]any{
			"compute_backend": computeBackend,
			"status":          status,
			"docker_img":      dockerImg,
		}
	}
	allJobLogs := func() map[string]any {
		return map[string]any{
			"1": jobLog("Kubernetes", "running", "docker"),
			"2": jobLog("Slurm", "created", "docker2"),
			"3": jobLog("HTCondor", "created", "docker3"),
		}
	}
	tests := map[string]struct {
		filterInput []string
		wantJobs    []string
	}{
		"no filters": {
			filterInput: []string{},
			wantJobs:    []string{"1", "2", "3"},
		},
		"single filter": {
			filterInput: []string{"status=created"},
			wantJobs:    []string{"2", "3"},
		},
		"multiple filters": {
			filterInput: []string{
				"status=created",
				"compute_backend=slurm",
				"docker_img=docker2",
			},
			wantJobs: []string{"2"},
		},
		"uppercase compute_backend": {
			filterInput: []string{"compute_backend=KUBERNETES"},
			wantJobs:    []string{"1"},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			filters, err := filterer.NewFilters(
				config.LogsSingleFilters,
				config.LogsMultiFilters,
				test.filterInput,
			)
			if err != nil {
				t.Fatalf(
					"utils.NewFilters returned an unexpected error: %s",
					err.Error(),
				)
			}

			logsDocument := map[string]any{"job_logs": allJobLogs()}
			filterJobLogs(logsDocument, filters)

			wantJobLogs := map[string]any{}
			for _, job := range test.wantJobs {
				wantJobLogs[job] = allJobLogs()[job]
			}
			if got := logsDocument["job_logs"]; !reflect.DeepEqual(
				got,
				wantJobLogs,
			) {
				t.Errorf("expected %#v, got %#v", wantJobLogs, got)
			}
		})
	}
}

func TestLogsJSONKeepsServerValues(t *testing.T) {
	workflowName := "my_workflow"
	reply, err := os.ReadFile("../testdata/inputs/logs_newer_server.json")
	if err != nil {
		t.Fatalf("Error while reading response file: %v", err)
	}
	var payload struct{ Logs string }
	if err := json.Unmarshal(reply, &payload); err != nil {
		t.Fatalf("Error while decoding response file: %v", err)
	}

	tests := map[string]struct {
		filters    []string
		removedJob string
	}{
		"without filters": {},
		"with filters": {
			filters:    []string{"--filter", "compute_backend=kubernetes"},
			removedJob: "2",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			output := runCommandWithReplies(
				t,
				map[string]string{
					fmt.Sprintf(logsPathTemplate, workflowName): "logs_newer_server.json",
				},
				append(
					[]string{"logs", "-w", workflowName, "--json"},
					test.filters...)...,
			)

			want := decodeJSONText(t, payload.Logs).(map[string]any)
			if test.removedJob != "" {
				delete(want["job_logs"].(map[string]any), test.removedJob)
			}
			if got := decodeJSONText(t, output); !reflect.DeepEqual(got, want) {
				t.Errorf(
					"Expected the server values %v, got:\n%s",
					want,
					output,
				)
			}
		})
	}
}

func logsWithFailedStep() logs {
	engineLogs := "ENGINE LOG"
	started, finished := "t0", "t1"
	return logs{
		WorkflowLogs: &engineLogs,
		JobLogs: map[string]jobLogItem{
			"1": {
				WorkflowUuid:   "uuid",
				JobName:        "fitdata",
				ComputeBackend: "Kubernetes",
				BackendJobId:   "reana-run-job-1",
				DockerImg:      "img",
				Cmd:            "echo hi",
				Status:         "failed",
				Logs:           "JOB LOG",
				StartedAt:      &started,
				FinishedAt:     &finished,
			},
		},
		ServiceLogs: map[string][]serviceLogItem{
			"dask-service": {{Component: "scheduler", Content: "SCHED LOG"}},
		},
	}
}

func TestDisplayHumanFriendlyLogsKeepsGrepLines(t *testing.T) {
	cmd := &cobra.Command{}
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	displayHumanFriendlyLogs(cmd, logsWithFailedStep(), nil)

	var lines []string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "==>") {
			lines = append(lines, line)
		}
	}
	expected := []string{
		"==> Workflow engine logs",
		"==> Service logs",
		"==> Service: dask-service",
		"==> Component: scheduler",
		"==> Logs:",
		"==> Job logs",
		"==> Step: fitdata",
		"==> Workflow ID: uuid",
		"==> Compute backend: Kubernetes",
		"==> Job ID: reana-run-job-1",
		"==> Docker image: img",
		"==> Command: echo hi",
		"==> Status: failed",
		"==> Started: t0",
		"==> Finished: t1",
		"==> Logs:",
	}
	if !slices.Equal(lines, expected) {
		t.Errorf("Expected %q, got %q", expected, lines)
	}
}

func TestDisplayHumanFriendlyLogsStylesHeadingsAndDetails(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	text.EnableColors()
	savedIsTerminal := displayer.IsTerminal
	displayer.IsTerminal = func(io.Writer) bool { return true }
	t.Cleanup(func() { displayer.IsTerminal = savedIsTerminal })

	cmd := &cobra.Command{}
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	displayHumanFriendlyLogs(cmd, logsWithFailedStep(), nil)

	arrow := text.Colors{text.Bold, text.FgBlue}.Sprint("==>")
	for _, expected := range []string{
		arrow + " " + text.Bold.Sprint("Job logs") + "\n",
		arrow + " " + text.Bold.Sprint("Step: fitdata") + "\n",
		arrow + " " + text.Bold.Sprint("Command:") + " echo hi\n",
		arrow + " " + text.Bold.Sprint("Status:") + " " +
			text.FgRed.Sprint("failed") + "\n",
	} {
		if !strings.Contains(out.String(), expected) {
			t.Errorf("Expected %q in %q", expected, out.String())
		}
	}
	if strings.Contains(out.String(), text.FgYellow.EscapeSeq()) {
		t.Errorf("Expected no yellow in %q", out.String())
	}
}
