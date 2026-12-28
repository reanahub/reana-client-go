/*
This file is part of REANA.
Copyright (C) 2022, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jedib0t/go-pretty/v6/text"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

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
				"Engine internal logs", "{\n  \"dag\": {\n    \"nodes\": [",
				"Service logs",
				"Component: scheduler", "Service: dask-service-12345abc",
				"scheduler dask logs",
				"Component: worker-1b35478060", "worker dask logs",
				"Job logs", "Step:", "job1", "Workflow ID:", "my_workflow_id",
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
				"Component: unknown",
				"Component unknown emitted no logs.",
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
				"\"workflow_id\": \"my_workflow_id\"",
				"\"workflow_name\": \"my_workflow\"",
				"\"page\": 1",
				"\"size\": null",
				"\"total\": 2",
				"\"has_next\": false",
				"\"workflow_logs\": \"workflow logs\"",
				"\"job_logs\": [",
				"\"id\": \"job_uuid_1\"",
				"\"logs\": \"workflow 1 logs\"",
				"\"service_logs\": {",
				"\"dask-service-12345abc\": [",
				"\"component\": \"scheduler\"",
				"\"content\": \"scheduler dask logs\"",
				"\"engine_specific\": {",
			},
			unwanted: []string{"workflow_uuid"},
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
		"with filters in any case": {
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
				"Compute_Backend=KUBERNETES",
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
			expectedStdout: []string{
				"Step: job_uuid_1",
				"Workflow ID: my_workflow_id",
				"Compute backend: Kubernetes",
				"Status: finished",
				"Step job_uuid_1 emitted no logs.",
			},
			unwanted: []string{
				"Engine internal logs",
				"job2",
				"Job ID:", "Docker image:", "Command:",
				"Started:", "Finished:",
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
		"follow with page": {
			args:      []string{"-w", workflowName, "--follow", "--page", "1"},
			wantError: true,
			expected:  []string{"--follow and --page cannot be used together"},
		},
		"follow with size": {
			args:      []string{"-w", workflowName, "--follow", "--size", "5"},
			wantError: true,
			expected:  []string{"--follow and --size cannot be used together"},
		},
		"follow with page and size": {
			args: []string{
				"-w", workflowName, "--follow", "--size", "5", "--page", "2",
			},
			wantError: true,
			expected:  []string{"--follow and --page cannot be used together"},
			unwanted:  []string{"--size cannot"},
		},
		"follow latest job of step": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_follow_retry_1.json",
					additionalResponseFiles: []string{
						"logs_follow_retry_2.json",
						"logs_follow_retry_3.json",
						"logs_follow_retry_4.json",
					},
				},
			},
			args: []string{
				"-w", workflowName, "--follow", "--filter", "step=job1", "-i", "1",
			},
			// The second job of the step restarts its logs from the beginning.
			expectedStdout: []string{"Starting\nStarting\nDone\n"},
			expectedStderr: []string{
				"Job has completed, you might want to rerun the command without the --follow flag.",
			},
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
				"json: cannot unmarshal string into Go struct field logsReply.logs of type cmd.logs",
			},
			wantError: true,
		},
		"JSON output when server returns malformed logs": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(logsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "logs_malformed.json",
				},
			},
			args: []string{
				"-w", workflowName, "--json", "--filter", "status=finished",
			},
			expected:  []string{"logs reply has no logs object"},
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

func TestFollowLogsStopsForDeletedWorkflow(t *testing.T) {
	workflowName := "my_workflow"
	logs, err := os.ReadFile("../testdata/inputs/logs_complete_live.json")
	if err != nil {
		t.Fatal(err)
	}
	logsPath := fmt.Sprintf(logsPathTemplate, workflowName)
	statusPath := fmt.Sprintf(statusPathTemplate, workflowName)
	var statusRequests atomic.Int32
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("Content-Type", "application/json")
			switch r.URL.Path {
			case logsPath:
				_, _ = w.Write(logs)
			case statusPath:
				// Fail a client that keeps following, instead of
				// serving it the same reply until the test times out.
				if n := statusRequests.Add(1); n > 1 {
					t.Errorf("Unexpected status request number %d", n)
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				_, _ = w.Write([]byte(
					`{"id": "my_workflow_id", "name": "my_workflow.10", ` +
						`"status": "deleted", "user": "user"}`,
				))
			default:
				t.Errorf("Unexpected request to '%v'", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}),
	)
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(func() {
		server.Close()
		viper.Reset()
	})

	stdout, stderr, err := executeCommandStreams(
		NewRootCmd(),
		"logs", "-t", "1234", "-w", workflowName, "--follow", "-i", "1",
	)
	if err != nil {
		t.Errorf("Unexpected error: %v", err)
	}
	if !strings.Contains(stdout, "workflow logs") {
		t.Errorf("Expected the workflow logs, got %q", stdout)
	}
	want := "==> Workflow has completed, you might want to rerun " +
		"the command without the --follow flag.\n"
	if stderr != want {
		t.Errorf("Expected standard error %q, got %q", want, stderr)
	}
	if got := statusRequests.Load(); got != 1 {
		t.Errorf("Expected one status request, got %d", got)
	}
}

func TestFollowLogsStopsWithOneError(t *testing.T) {
	workflowName := "my_workflow"
	tests := map[string]struct {
		reply   string
		args    []string
		message string
	}{
		"step without job": {
			reply: "logs_empty.json",
			args:  []string{"--filter", "step=job1"},
			message: "No job was found for step job1. Check the step name, " +
				"or try again once the step has started.",
		},
		"live logs disabled": {
			reply: "logs_complete.json",
			message: "Live logs are not enabled. " +
				"Please rerun the command without the --follow flag.",
		},
		"live logs disabled for a step without job": {
			reply: "logs_complete.json",
			args:  []string{"--filter", "step=missing"},
			message: "Live logs are not enabled. " +
				"Please rerun the command without the --follow flag.",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			body, err := os.ReadFile("../testdata/inputs/" + test.reply)
			if err != nil {
				t.Fatal(err)
			}
			logsPath := fmt.Sprintf(logsPathTemplate, workflowName)
			var requests atomic.Int32
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					// Fail a client that keeps following, instead of
					// serving it the same reply until the test times out.
					if n := requests.Add(1); n > 1 {
						t.Errorf("Unexpected request number %d", n)
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					if r.URL.Path != logsPath {
						t.Errorf("Unexpected request to '%v'", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
						return
					}
					w.Header().Add("Content-Type", "application/json")
					_, _ = w.Write(body)
				}),
			)
			savedTestServer(t, server.URL, false)
			viper.Set("server-url", server.URL)
			t.Cleanup(func() {
				server.Close()
				viper.Reset()
			})

			stdout, stderr, err := executeCommandStreams(
				NewRootCmd(),
				append(
					[]string{
						"logs", "-t", "1234", "-w", workflowName, "--follow", "-i", "1",
					},
					test.args...,
				)...,
			)
			if !errors.Is(err, config.ErrEmpty) {
				t.Errorf("Expected config.ErrEmpty, got %v", err)
			}
			if stdout != "" {
				t.Errorf("Expected no standard output, got %q", stdout)
			}
			if want := "Error: " + test.message + "\n"; stderr != want {
				t.Errorf("Expected standard error %q, got %q", want, stderr)
			}
			if got := requests.Load(); got != 1 {
				t.Errorf("Expected one request, got %d", got)
			}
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
		"compute backend filter in any case": {
			filterInput: []string{"Compute_Backend=HTCondor"},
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
	jobLog := func(id, computeBackend, status, dockerImg string) map[string]any {
		return map[string]any{
			"id":              id,
			"compute_backend": computeBackend,
			"status":          status,
			"docker_img":      dockerImg,
		}
	}
	allJobLogs := func() []any {
		return []any{
			jobLog("1", "Kubernetes", "running", "docker"),
			jobLog("2", "Slurm", "created", "docker2"),
			jobLog("3", "HTCondor", "created", "docker3"),
			map[string]any{"id": "4", "compute_backend": nil},
		}
	}
	tests := map[string]struct {
		filterInput []string
		wantJobs    []int
	}{
		"no filters": {
			filterInput: []string{},
			wantJobs:    []int{0, 1, 2, 3},
		},
		"single filter": {
			filterInput: []string{"status=created"},
			wantJobs:    []int{1, 2},
		},
		"multiple filters": {
			filterInput: []string{
				"status=created",
				"compute_backend=slurm",
				"docker_img=docker2",
			},
			wantJobs: []int{1},
		},
		"uppercase compute_backend": {
			filterInput: []string{"compute_backend=KUBERNETES"},
			wantJobs:    []int{0},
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

			reply := map[string]any{
				"workflow_id": "my_workflow_id",
				"logs":        map[string]any{"job_logs": allJobLogs()},
			}
			if err := filterJobLogs(reply, filters); err != nil {
				t.Fatalf("filterJobLogs returned an unexpected error: %s", err)
			}

			wantJobLogs := []any{}
			for _, job := range test.wantJobs {
				wantJobLogs = append(wantJobLogs, allJobLogs()[job])
			}
			want := map[string]any{
				"workflow_id": "my_workflow_id",
				"logs":        map[string]any{"job_logs": wantJobLogs},
			}
			if !reflect.DeepEqual(reply, want) {
				t.Errorf("expected %#v, got %#v", want, reply)
			}

			jobs := []jobLogItem{
				{ID: "1", ComputeBackend: "Kubernetes", Status: "running",
					DockerImg: "docker"},
				{ID: "2", ComputeBackend: "Slurm", Status: "created",
					DockerImg: "docker2"},
				{ID: "3", ComputeBackend: "HTCondor", Status: "created",
					DockerImg: "docker3"},
				{ID: "4"},
			}
			var gotIDs, wantIDs []string
			for _, job := range filterJobLogItems(jobs, filters) {
				gotIDs = append(gotIDs, job.ID)
			}
			for _, job := range test.wantJobs {
				wantIDs = append(wantIDs, jobs[job].ID)
			}
			if !slices.Equal(gotIDs, wantIDs) {
				t.Errorf("expected jobs %v, got %v", wantIDs, gotIDs)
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

	tests := map[string]struct {
		filters    []string
		removedJob bool
	}{
		"without filters": {},
		"with filters": {
			filters:    []string{"--filter", "compute_backend=kubernetes"},
			removedJob: true,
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

			// The whole reply, with the second job removed by the filter.
			want := decodeJSONText(t, string(reply)).(map[string]any)
			if test.removedJob {
				logs := want["logs"].(map[string]any)
				logs["job_logs"] = logs["job_logs"].([]any)[:1]
			}
			if got := decodeJSONText(t, output); !reflect.DeepEqual(got, want) {
				t.Errorf(
					"Expected the server values %v, got:\n%s",
					want,
					output,
				)
			}
			for _, number := range []string{
				"12345678901234567890",
				"98765432109876543210",
			} {
				if !strings.Contains(output, number) {
					t.Errorf("Expected %s in output, got:\n%s", number, output)
				}
			}
		})
	}
}

func TestLogsReadsRepliesLargerThan16MiB(t *testing.T) {
	workflowName := "my_workflow"
	jobLogs := strings.Repeat("x", 17*1024*1024)
	reply := fmt.Sprintf(
		`{"workflow_id": "my_workflow_id", "workflow_name": "my_workflow", `+
			`"user": "user", "live_logs_enabled": false, "page": 1, `+
			`"size": null, "total": 1, "has_next": false, "has_prev": false, `+
			`"logs": {"workflow_logs": null, "job_logs": [{"id": "job_uuid_1", `+
			`"job_name": "job1", "status": "finished", "logs": "%s"}], `+
			`"service_logs": {}, "engine_specific": null}}`,
		jobLogs,
	)
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != fmt.Sprintf(logsPathTemplate, workflowName) {
				t.Errorf("Unexpected request to '%v'", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Add("Content-Type", "application/json")
			_, _ = io.WriteString(w, reply)
		}),
	)
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(func() {
		server.Close()
		viper.Reset()
	})

	for name, args := range map[string][]string{
		"plain text": {},
		"json":       {"--json"},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, err := executeCommandStreams(
				NewRootCmd(),
				append(
					[]string{"logs", "-w", workflowName, "-t", "1234"},
					args...,
				)...,
			)
			if err != nil {
				t.Fatalf("Got unexpected error '%v', standard error:\n%s",
					err, stderr)
			}
			if !strings.Contains(stdout, jobLogs) {
				t.Errorf(
					"Expected the job logs of %d bytes in the output of %d bytes",
					len(jobLogs),
					len(stdout),
				)
			}
		})
	}
}

func TestLogsShowsDetailsOfEveryStepInOrder(t *testing.T) {
	output := runCommandWithReplies(
		t,
		map[string]string{
			fmt.Sprintf(logsPathTemplate, "my_workflow"): "logs_incomplete.json",
		},
		"logs", "-w", "my_workflow",
	)
	var lines []string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "==>") {
			lines = append(lines, line)
		}
	}
	expected := []string{
		"==> Workflow engine logs",
		"==> Job logs",
		"==> Step: job_uuid_1",
		"==> Workflow ID: my_workflow_id",
		"==> Compute backend: Kubernetes",
		"==> Status: finished",
		"==> Step job_uuid_1 emitted no logs.",
		"==> Step: job2",
		"==> Workflow ID: my_workflow_id",
		"==> Compute backend: Slurm",
		"==> Job ID: backend2",
		"==> Docker image: docker2",
		"==> Command: cd folder",
		"==> Status: running",
		"==> Started: 2022-07-21T12:09:09",
		"==> Finished: 2022-07-21T19:09:09",
		"==> Logs:",
	}
	if !slices.Equal(lines, expected) {
		t.Errorf("Expected %q, got %q", expected, lines)
	}
}

func TestLogsShowsEngineSpecificDataAsIndentedJSON(t *testing.T) {
	output := runCommandWithReplies(
		t,
		map[string]string{
			fmt.Sprintf(logsPathTemplate, "my_workflow"): "logs_newer_server.json",
		},
		"logs", "-w", "my_workflow",
	)
	expected := "==> Engine internal logs\n" +
		"{\n  \"dag\": {\n    \"size\": 98765432109876543210,\n" +
		"    \"site\": \"Genève\"\n  }\n}\n"
	if !strings.Contains(output, expected) {
		t.Errorf("Expected %q in output, got:\n%s", expected, output)
	}
}

func TestFindJobByStepSelectsLatestJob(t *testing.T) {
	jobs := []jobLogItem{
		{ID: "c", JobName: "step", Logs: "first"},
		{ID: "a", JobName: "step", Logs: "second"},
		{ID: "b", JobName: "other", Logs: "other"},
	}
	if job := findJobByStep(jobs, "step"); job == nil || job.Logs != "second" {
		t.Errorf("Expected the latest job of the step, got %#v", job)
	}
	if job := findJobByStep(jobs, "missing"); job != nil {
		t.Errorf("Expected no job, got %#v", job)
	}
}

func logsWithFailedStep() logsReply {
	return logsReply{
		WorkflowID: "uuid",
		Logs: logs{
			WorkflowLogs: "ENGINE LOG",
			JobLogs: []jobLogItem{
				{
					ID:             "1",
					JobName:        "fitdata",
					ComputeBackend: "Kubernetes",
					BackendJobID:   "reana-run-job-1",
					DockerImg:      "img",
					Cmd:            "echo hi",
					Status:         "failed",
					Logs:           "JOB LOG",
					StartedAt:      "t0",
					FinishedAt:     "t1",
				},
			},
			ServiceLogs: map[string][]serviceLogItem{
				"dask-service": {
					{Component: "scheduler", Content: "SCHED LOG"},
				},
			},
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
