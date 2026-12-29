/*
This file is part of REANA.
Copyright (C) 2022, 2023, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/formatter"
	"github.com/spf13/cobra"

	"github.com/reanahub/reana-client-go/pkg/config"

	"github.com/go-gota/gota/series"
	"github.com/spf13/viper"

	"golang.org/x/exp/slices"
)

var listServerPath = "/api/workflows"

func TestList(t *testing.T) {
	tests := map[string]TestCmdParams{
		"default": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			expected: []string{
				"NAME", "RUN_NUMBER", "CREATED", "STARTED", "ENDED", "STATUS",
				"my_workflow", "23", "2022-07-28T12:04:37", "2022-07-28T12:04:52",
				"2022-07-28T12:13:10", "finished", "my_workflow2", "12",
				"2022-08-10T17:14:12", "2022-08-10T18:04:52", "-", "running",
			},
			unwanted: []string{
				"ID", "USER", "SIZE", "PROGRESS", "DURATION",
				"SESSION_TYPE", "SESSION_URI", "SESSION_STATUS",
			},
		},
		"interactive sessions": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"-s"},
			expected: []string{
				"NAME", "RUN_NUMBER", "CREATED", "SESSION_TYPE", "SESSION_URI", "SESSION_STATUS",
				"my_workflow", "23", "2022-07-28T12:04:37", "jupyter", "/session1uri?token=session-secret", "created",
				"my_workflow2", "12", "2022-08-10T17:14:12", "/session2uri?token=session-secret",
			},
			unwanted: []string{
				"ID", "USER", "SIZE", "PROGRESS", "DURATION",
				"STARTED", "ENDED", " STATUS",
			},
		},
		"format columns": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--format", "name,status"},
			expected: []string{
				"NAME", "STATUS",
				"my_workflow", "finished",
				"my_workflow2", "running",
			},
			unwanted: []string{
				"RUN_NUMBER", "CREATED", "STARTED", "ENDED",
				"ID", "USER", "SIZE", "PROGRESS", "DURATION",
				"SESSION_TYPE", "SESSION_URI", "SESSION_STATUS",
			},
		},
		"format with filter": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--format", "name=my_workflow,status"},
			expected: []string{
				"NAME", "STATUS",
				"my_workflow", "finished",
			},
			unwanted: []string{
				"RUN_NUMBER", "CREATED", "STARTED", "ENDED",
				"ID", "USER", "SIZE", "PROGRESS", "DURATION",
				"SESSION_TYPE", "SESSION_URI", "SESSION_STATUS",
				"my_workflow2", "running",
			},
		},
		"invalid format column": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--format", "invalid"},
			expected: []string{
				"invalid value for 'format column': 'invalid' is not part of 'name', 'run_number', 'created', 'started', 'ended', 'status'",
			},
			wantError: true,
		},
		"json": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--json"},
			expected: []string{`[
  {
    "created": "2022-08-10T17:14:12",
    "ended": null,
    "name": "my_workflow2",
    "run_number": "12",
    "started": "2022-08-10T18:04:52",
    "status": "running"
  },
  {
    "created": "2022-07-28T12:04:37",
    "ended": "2022-07-28T12:13:10",
    "name": "my_workflow",
    "run_number": "23",
    "started": "2022-07-28T12:04:52",
    "status": "finished"
  }
]
`},
		},
		"verbose": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"-v"},
			expected: []string{
				"NAME", "RUN_NUMBER", "CREATED", "STARTED", "ENDED", "STATUS",
				"ID", "USER", "SIZE", "PROGRESS", "DURATION",
				"my_workflow", "23", "2022-07-28T12:04:37", "2022-07-28T12:04:52",
				"2022-07-28T12:13:10", "finished", "my_workflow_id", "user",
				"1024", "2/2", "498",
				"my_workflow2", "12", "2022-08-10T17:14:12",
				"2022-08-10T18:04:52", "-", "running", "my_workflow2_id",
				"1/2",
			},
			unwanted: []string{" -1 "},
		},
		"raw size": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:     []string{"--include-workspace-size"},
			expected: []string{"SIZE", "1024"},
			unwanted: []string{"1 KiB", " -1 "},
		},
		"human readable size": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:     []string{"--include-workspace-size", "-h"},
			expected: []string{"SIZE", "1 KiB"},
			unwanted: []string{"1024", " -1 "},
		},
		"include duration": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:     []string{"--include-duration"},
			expected: []string{"DURATION", "498"},
			unwanted: []string{
				"ID", "USER", "SIZE", "PROGRESS", "SESSION_TYPE",
				"SESSION_URI", "SESSION_STATUS",
			},
		},
		"include progress": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:     []string{"--include-progress"},
			expected: []string{"PROGRESS", "2/2", "1/2"},
			unwanted: []string{
				"ID", "USER", "SIZE", "DURATION", "SESSION_TYPE",
				"SESSION_URI", "SESSION_STATUS",
			},
		},
		"sorted": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:     []string{"--sort", "run_number"},
			expected: []string{"STATUS  \nmy_workflow "},
		},
		"malformed filters": {
			args: []string{"--filter", "name"},
			expected: []string{
				"wrong input format. Please use --filter filter_name=filter_value",
			},
			wantError: true,
		},
		"unexisting workflow": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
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
		"invalid size": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusBadRequest,
					responseFile: "common_invalid_size.json",
				},
			},
			args:      []string{"--size", "0"},
			expected:  []string{"Field 'size': Must be at least 1."},
			wantError: true,
		},
		"invalid sort columns": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--sort", "invalid"},
			expected: []string{
				"invalid value for 'sort column': 'invalid' is not part of " +
					"'name', 'run_number', 'created', 'started', 'ended', 'status'",
			},
			unwanted:  []string{"RUN_NUMBER", "my_workflow"},
			wantError: true,
		},
		"invalid sort column, json": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:      []string{"--json", "--sort", "invalid"},
			expected:  []string{"invalid value for 'sort column': 'invalid'"},
			unwanted:  []string{"my_workflow"},
			wantError: true,
		},
		"sort column shown only with an option": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:      []string{"--sort", "size"},
			expected:  []string{"invalid value for 'sort column': 'size'"},
			unwanted:  []string{"my_workflow"},
			wantError: true,
		},
		"sort column in any case": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args:     []string{"--include-workspace-size", "--sort", "SIZE"},
			expected: []string{"SIZE", "my_workflow"},
		},
		"include shared by others": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--shared"},
			expected: []string{
				"SHARED_BY", "SHARED_WITH",
			},
		},
		"list shared with user": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--shared-with", "anybody"},
			expected: []string{
				"SHARED_WITH",
			},
			unwanted: []string{
				"SHARED_BY",
			},
		},
		"list shared by user": {
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
			args: []string{"--shared-by", "anybody"},
			expected: []string{
				"SHARED_BY",
			},
			unwanted: []string{
				"SHARED_WITH",
			},
		},
		"invalid: shared with and shared by in the same command": {
			args: []string{
				"--shared-by",
				"anybody",
				"--shared-with",
				"anybody",
			},
			expected: []string{
				"please provide either --shared-by or --shared-with, not both",
			},
			wantError: true,
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.cmd = "list"
			testCmdRun(t, params)
		})
	}
}

// newListSessionsServer serves two workflows with open sessions; fetching the
// session secret of other_workflow fails with secretStatus.
func newListSessionsServer(t *testing.T, secretStatus int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == listServerPath:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{
                "total": 2,
                "items": [{
                    "created": "2022-07-28T12:04:37",
                    "id": "my_workflow_id",
                    "name": "my_workflow.23",
                    "progress": {
                        "finished": {"job_ids": [], "total": 0},
                        "total": {"job_ids": [], "total": 0}
                    },
                    "status": "created",
                    "user": "user",
                    "session_status": "created",
                    "session_type": "jupyter",
                    "session_uri": "/session1uri",
                    "shared_with": []
                }, {
                    "created": "2022-07-28T12:04:37",
                    "id": "other_workflow_id",
                    "name": "other_workflow.1",
                    "progress": {
                        "finished": {"job_ids": [], "total": 0},
                        "total": {"job_ids": [], "total": 0}
                    },
                    "status": "created",
                    "user": "user",
                    "session_status": "created",
                    "session_type": "jupyter",
                    "session_uri": "/session2uri",
                    "shared_with": []
                }]
            }`))
			case strings.HasSuffix(r.URL.Path, "/interactive-session-secret"):
				if strings.Contains(r.URL.Path, "other_workflow") {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(secretStatus)
					_, _ = w.Write(
						[]byte(`{"message": "Invalid access token."}`),
					)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(
					[]byte(
						`{"path": "/session1uri", "session_secret": "session-secret"}`,
					),
				)
			default:
				t.Errorf("unexpected request to %q", r.URL.Path)
			}
		},
	))
}

func TestListDegradesToPlaceholderWhenSessionSecretFetchFails(t *testing.T) {
	server := newListSessionsServer(t, http.StatusInternalServerError)
	defer server.Close()

	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)

	out, err := ExecuteCommand(NewRootCmd(), "list", "-t", "1234", "-s")
	if err != nil {
		t.Fatalf(
			"list should degrade a single row's secret-fetch failure, not abort: %v",
			err,
		)
	}
	if !strings.Contains(out, "my_workflow") ||
		!strings.Contains(out, "other_workflow") {
		t.Fatalf("expected both workflows in the listing, got %q", out)
	}
	if !strings.Contains(out, "(unavailable)") {
		t.Errorf("expected a placeholder for the failed row, got %q", out)
	}
}

func TestListStopsWhenSessionSecretFetchIsUnauthorised(t *testing.T) {
	server := newListSessionsServer(t, http.StatusUnauthorized)
	defer server.Close()

	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)

	_, err := ExecuteCommand(NewRootCmd(), "list", "-t", "1234", "-s")
	if err == nil || !strings.Contains(err.Error(), "Invalid access token.") {
		t.Fatalf("expected the server's 401 message, got %v", err)
	}
}

func TestBuildListHeader(t *testing.T) {
	tests := map[string]struct {
		runType              string
		verbose              bool
		includeWorkspaceSize bool
		includeProgress      bool
		includeDuration      bool
		shared               bool
		shared_by            string
		shared_with          string
		expected             []string
	}{
		"batch run": {
			runType: "batch",
			expected: []string{
				"name",
				"run_number",
				"created",
				"started",
				"ended",
				"status",
			},
		},
		"interactive run": {
			runType: "interactive",
			expected: []string{
				"name", "run_number", "created",
				"session_type", "session_uri", "session_status",
			},
		},
		"verbose": {
			runType: "batch",
			verbose: true,
			expected: []string{
				"name", "run_number", "created", "started", "ended",
				"status", "id", "user", "size", "progress", "duration",
			},
		},
		"include workspace size": {
			runType:              "batch",
			includeWorkspaceSize: true,
			expected: []string{
				"name", "run_number", "created", "started",
				"ended", "status", "size",
			},
		},
		"include progress": {
			runType:         "batch",
			includeProgress: true,
			expected: []string{
				"name", "run_number", "created", "started",
				"ended", "status", "progress",
			},
		},
		"include duration": {
			runType:         "batch",
			includeDuration: true,
			expected: []string{
				"name", "run_number", "created", "started",
				"ended", "status", "duration",
			},
		},
		"shared": {
			runType: "batch",
			shared:  true,
			expected: []string{
				"name", "run_number", "created", "started",
				"ended", "status", "shared_with", "shared_by",
			},
		},
		"shared by": {
			runType:   "batch",
			shared_by: "user@example.org",
			expected: []string{
				"name", "run_number", "created", "started",
				"ended", "status", "shared_by",
			},
		},
		"shared with": {
			runType:     "batch",
			shared_with: "user@example.org",
			expected: []string{
				"name", "run_number", "created", "started",
				"ended", "status", "shared_with",
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			header := buildListHeader(
				test.runType,
				test.verbose,
				test.includeWorkspaceSize,
				test.includeProgress,
				test.includeDuration,
				test.shared,
				test.shared_by,
				test.shared_with,
			)
			if !slices.Equal(header, test.expected) {
				t.Errorf("expected %v, got %v", test.expected, header)
			}
		})
	}
}

func TestParseListFilters(t *testing.T) {
	tests := map[string]struct {
		filterInput     []string
		showDeletedRuns bool
		showAll         bool
		statusFilters   []string
		searchFilter    string
		wantError       bool
	}{
		"no filters": {
			filterInput:   []string{},
			statusFilters: config.GetRunStatuses(false),
			searchFilter:  "",
		},
		"with deleted runs": {
			filterInput:     []string{},
			showDeletedRuns: true,
			statusFilters:   config.GetRunStatuses(true),
			searchFilter:    "",
		},
		"with show all": {
			filterInput:   []string{},
			showAll:       true,
			statusFilters: config.GetRunStatuses(true),
			searchFilter:  "",
		},
		"valid filters": {
			filterInput: []string{
				"status=running",
				"status=finished",
				"name=test",
				"name=test2",
			},
			statusFilters: []string{"running", "finished"},
			searchFilter:  "{\"name\":[\"test\",\"test2\"]}",
		},
		"invalid filter key": {
			filterInput: []string{"key=value"},
			wantError:   true,
		},
		"invalid status filter": {
			filterInput: []string{"status=invalid"},
			wantError:   true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			statusFilters, searchFilter, err := parseListFilters(
				test.filterInput, test.showDeletedRuns, test.showAll,
			)
			if test.wantError {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %s", err.Error())
				}
				if !slices.Equal(statusFilters, test.statusFilters) {
					t.Errorf("expected status filters to be %v, got %v", test.statusFilters, statusFilters)
				}
				if searchFilter != test.searchFilter {
					t.Errorf("expected search filter to be %s, got %s", test.searchFilter, searchFilter)
				}
			}
		})
	}
}

func TestBuildListSeries(t *testing.T) {
	tests := map[string]struct {
		col           string
		humanReadable bool
		expected      series.Series
	}{
		"regular column": {
			col: "name", expected: series.New([]string{}, series.String, "name"),
		},
		"duration": {
			col: "duration", expected: series.New([]int{}, series.Int, "duration"),
		},
		"raw size": {
			col: "size", expected: series.New([]int{}, series.Int, "size"),
		},
		"human readable size": {
			col: "size", humanReadable: true, expected: series.New([]string{}, series.String, "size"),
		},
		"human readable other column": {
			col: "name", humanReadable: true, expected: series.New([]string{}, series.String, "name"),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := buildListSeries(test.col, test.humanReadable)
			if got.Name != test.expected.Name {
				t.Errorf(
					"series has name '%s', wanted '%s'",
					got.Name,
					test.expected.Name,
				)
			}
			if got.Type() != test.expected.Type() {
				t.Errorf(
					"series has type '%s', wanted '%s'",
					got.Type(),
					test.expected.Type(),
				)
			}
		})
	}
}

func TestGetOptionalStringField(t *testing.T) {
	emptyString := ""
	validString := "valid"

	tests := map[string]struct {
		value    *string
		expected any
	}{
		"empty string": {
			value:    &emptyString,
			expected: nil,
		},
		"nil string": {
			value:    nil,
			expected: nil,
		},
		"valid string": {
			value:    &validString,
			expected: validString,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := getOptionalStringField(test.value)
			if got != test.expected {
				t.Errorf("got %v, expected %v", got, test.expected)
			}
		})
	}
}

func TestGetProgressField(t *testing.T) {
	tests := map[string]struct {
		value    int64
		expected string
	}{
		"zero value": {
			value:    0,
			expected: "-",
		},
		"non zero value": {
			value:    100,
			expected: "100",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got := getProgressField(test.value)
			if got != test.expected {
				t.Errorf("got %s, expected %s", got, test.expected)
			}
		})
	}
}

func decodeJSONOutputRows(t *testing.T, out *bytes.Buffer) []map[string]any {
	t.Helper()
	var rows []map[string]any
	decoder := json.NewDecoder(out)
	decoder.UseNumber()
	if err := decoder.Decode(&rows); err != nil {
		t.Fatalf("invalid JSON output: %v", err)
	}
	if rows == nil {
		t.Fatal("JSON output must be an array, not null")
	}
	return rows
}

func TestListJSONSharedWith(t *testing.T) {
	for _, test := range []struct {
		name           string
		format         []string
		sort           string
		omitRecipients bool
		empty          bool
	}{
		{name: "all columns", sort: "name"},
		{name: "selected column", format: []string{"shared_with"}, sort: "name"},
		{name: "filtered workflow", format: []string{"name=a", "shared_with"}, sort: "name"},
		{name: "sort recipients", sort: "shared_with"},
		{name: "recipients not selected", format: []string{"name"}, sort: "name", omitRecipients: true},
		{name: "empty list", sort: "name", empty: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var payload operations.GetWorkflowsOKBody
			err := json.Unmarshal([]byte(`{"items":[
                {"name":"a.1","shared_with":["alice@example.org","bob@example.org"]},
                {"name":"b.1","shared_with":[]},
                {"name":"c.1"}
            ]}`), &payload)
			if err != nil {
				t.Fatal(err)
			}
			if test.empty {
				payload.Items = nil
			}
			out := new(bytes.Buffer)
			cmd := &cobra.Command{}
			cmd.SetOut(out)
			err = displayListPayload(
				cmd,
				&payload,
				[]string{"name", "shared_with"},
				formatter.ParseFormatParameters(
					test.format,
					true,
				),
				"",
				nil,
				test.sort,
				true,
				false,
			)
			if err != nil {
				t.Fatal(err)
			}
			rows := decodeJSONOutputRows(t, out)
			want := []any{
				[]any{},
				[]any{},
				[]any{"alice@example.org", "bob@example.org"},
			}
			if test.sort == "shared_with" {
				want = []any{want[2], want[0], want[1]}
			}
			if len(test.format) > 1 {
				want = want[2:]
			}
			if test.empty {
				want = nil
			}
			if len(rows) != len(want) {
				t.Fatalf("got %d rows, want %d", len(rows), len(want))
			}
			for i, row := range rows {
				for key := range row {
					if key != "name" && key != "shared_with" {
						t.Errorf("internal column leaked into JSON: %s", key)
					}
				}
				if test.omitRecipients {
					if _, ok := row["shared_with"]; ok {
						t.Error("unselected recipients column leaked into JSON")
					}
					continue
				}
				if !reflect.DeepEqual(row["shared_with"], want[i]) {
					t.Errorf(
						"row %d shared_with = %#v, want %#v",
						i,
						row["shared_with"],
						want[i],
					)
				}
				if len(test.format) == 1 {
					if _, ok := row["name"]; ok {
						t.Error("unselected name column leaked into JSON")
					}
				}
			}
		})
	}
}

func TestListJSONWorkspaceSizes(t *testing.T) {
	for _, humanReadable := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("human-readable=%t", humanReadable),
			func(t *testing.T) {
				defer func() {
					if value := recover(); value != nil {
						t.Fatalf("workspace size rendering panicked: %v", value)
					}
				}()
				var payload operations.GetWorkflowsOKBody
				err := json.Unmarshal([]byte(`{"items":[
                {"name":"unknown.1","size":{"raw":-1,"human_readable":""}},
                {"name":"empty.1","size":{"raw":0,"human_readable":"0 Bytes"}},
                {"name":"missing.1"},
                {"name":"null.1","size":{"raw":null,"human_readable":null}},
                {"name":"known.1","size":{"raw":2590,"human_readable":"2.59 KB"}}
            ]}`), &payload)
				if err != nil {
					t.Fatal(err)
				}
				out := new(bytes.Buffer)
				cmd := &cobra.Command{}
				cmd.SetOut(out)
				err = displayListPayload(
					cmd,
					&payload,
					[]string{"name", "run_number", "size"},
					nil,
					"",
					nil,
					"size",
					true,
					humanReadable,
				)
				if err != nil {
					t.Fatal(err)
				}
				rows := decodeJSONOutputRows(t, out)
				if len(rows) != 5 {
					t.Fatalf("got %d rows, want 5", len(rows))
				}
				want := []any{
					json.Number("2590"), json.Number("0"), nil, nil, nil,
				}
				for i, row := range rows {
					if row["size"] != want[i] {
						t.Errorf(
							"row %d size = %#v, want %#v",
							i,
							row["size"],
							want[i],
						)
					}
					if row["run_number"] != "1" {
						t.Errorf(
							"unexpected run number: %#v",
							row["run_number"],
						)
					}
				}
			},
		)
	}
}

func TestListTableWorkspaceSizes(t *testing.T) {
	tests := map[bool][]string{
		false: {"known 2590", "empty 0", "unknown -", "missing -", "null -"},
		true: {
			"known 2.53 KiB", "empty 0 Bytes", "unknown -", "missing -", "null -",
		},
	}
	for humanReadable, want := range tests {
		t.Run(
			fmt.Sprintf("human-readable=%t", humanReadable),
			func(t *testing.T) {
				var payload operations.GetWorkflowsOKBody
				err := json.Unmarshal([]byte(`{"items":[
                {"name":"unknown.1","size":{"raw":-1,"human_readable":""}},
                {"name":"empty.1","size":{"raw":0,"human_readable":"0 Bytes"}},
                {"name":"missing.1"},
                {"name":"null.1","size":{"raw":null,"human_readable":null}},
                {"name":"known.1","size":{"raw":2590,"human_readable":"2.53 KiB"}}
            ]}`), &payload)
				if err != nil {
					t.Fatal(err)
				}
				out := new(bytes.Buffer)
				cmd := &cobra.Command{}
				cmd.SetOut(out)
				err = displayListPayload(
					cmd,
					&payload,
					[]string{"name", "size"},
					nil,
					"",
					nil,
					"size",
					false,
					humanReadable,
				)
				if err != nil {
					t.Fatal(err)
				}
				lines := strings.Split(strings.TrimSpace(out.String()), "\n")
				var got []string
				for _, line := range lines[1:] {
					got = append(got, strings.Join(strings.Fields(line), " "))
				}
				if !slices.Equal(got, want) {
					t.Errorf("rows = %q, want %q", got, want)
				}
			},
		)
	}
}

func TestListRejectsInternalFormatColumn(t *testing.T) {
	for _, format := range [][]string{
		{"_reana_source_row"},
		{"shared_with", "_reana_source_row"},
		{"shared_with", "_reana_source_row=0"},
	} {
		t.Run(fmt.Sprint(format), func(t *testing.T) {
			defer func() {
				if value := recover(); value != nil {
					t.Fatalf(
						"invalid format panicked instead of returning an error: %v",
						value,
					)
				}
			}()
			var payload operations.GetWorkflowsOKBody
			if err := json.Unmarshal([]byte(`{"items":[{"name":"a.1","shared_with":["alice@example.org"]}]}`), &payload); err != nil {
				t.Fatal(err)
			}
			out := new(bytes.Buffer)
			cmd := &cobra.Command{}
			cmd.SetOut(out)
			err := displayListPayload(
				cmd,
				&payload,
				[]string{"name", "shared_with"},
				formatter.ParseFormatParameters(
					format,
					true,
				),
				"",
				nil,
				"name",
				true,
				false,
			)
			if err == nil {
				t.Fatal("internal format column was accepted")
			}
			if !strings.Contains(
				err.Error(),
				"invalid value for 'format column'",
			) {
				t.Errorf("expected a format validation error, got %v", err)
			}
			if out.Len() != 0 {
				t.Errorf(
					"invalid format produced JSON output: %s",
					out.String(),
				)
			}
		})
	}
}

func TestListValidatesSortAgainstPublicHeader(t *testing.T) {
	for _, sortColumn := range []string{
		"_reana_source_row",
		"_REANA_SOURCE_ROW",
		"NaMe",
	} {
		t.Run(sortColumn, func(t *testing.T) {
			var payload operations.GetWorkflowsOKBody
			if err := json.Unmarshal([]byte(`{"items":[
				{"name":"a.1","shared_with":["alice@example.org"]},
				{"name":"b.1","shared_with":["bob@example.org"]}
			]}`), &payload); err != nil {
				t.Fatal(err)
			}
			out, warnings := new(bytes.Buffer), new(bytes.Buffer)
			cmd := &cobra.Command{}
			cmd.SetOut(out)
			cmd.SetErr(warnings)
			err := displayListPayload(
				cmd,
				&payload,
				[]string{"name", "shared_with"},
				nil,
				"",
				nil,
				sortColumn,
				true,
				false,
			)
			if sortColumn != "NaMe" {
				want := "invalid value for 'sort column': '_reana_source_row'"
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want %q", err, want)
				}
				if out.Len() != 0 {
					t.Errorf("internal sort produced output: %s", out)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if warnings.Len() != 0 {
				t.Errorf("public sort produced warning: %s", warnings)
			}
			rows := decodeJSONOutputRows(t, out)
			if len(rows) != 2 {
				t.Fatalf("got %d rows, want 2", len(rows))
			}
			wantNames := []string{"b", "a"}
			for i, row := range rows {
				if row["name"] != wantNames[i] {
					t.Errorf(
						"row %d name = %v, want %s",
						i,
						row["name"],
						wantNames[i],
					)
				}
				address := "alice@example.org"
				if wantNames[i] == "b" {
					address = "bob@example.org"
				}
				if !reflect.DeepEqual(row["shared_with"], []any{address}) {
					t.Errorf(
						"row %d has incorrect recipients: %#v",
						i,
						row["shared_with"],
					)
				}
				if _, ok := row["_reana_source_row"]; ok {
					t.Error("internal source row leaked into JSON")
				}
			}
		})
	}
}

func TestListJSONSparseProgress(t *testing.T) {
	for _, test := range []struct {
		name     string
		progress string
		expected string
	}{
		{"missing object", "null", "-/-"},
		{"empty object", "{}", "-/-"},
		{"total only", `{"total":{"total":5}}`, "-/5"},
		{"finished only", `{"finished":{"total":2}}`, "2/-"},
		{"zero counts", `{"total":{"total":0},"finished":{"total":0}}`, "-/-"},
		{"both counts", `{"total":{"total":5},"finished":{"total":2}}`, "2/5"},
	} {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if value := recover(); value != nil {
					t.Fatalf("sparse progress caused a panic: %v", value)
				}
			}()
			var payload operations.GetWorkflowsOKBody
			input := fmt.Sprintf(
				`{"items":[{"name":"a.1","created":"2026-12-23T00:00:00","status":"created","progress":%s}]}`,
				test.progress,
			)
			if err := json.Unmarshal([]byte(input), &payload); err != nil {
				t.Fatal(err)
			}
			out := new(bytes.Buffer)
			cmd := &cobra.Command{}
			cmd.SetOut(out)
			header := buildListHeader(
				"batch",
				false,
				false,
				true,
				true,
				false,
				"",
				"",
			)
			if err := displayListPayload(cmd, &payload, header, nil, "", nil, "created", true, false); err != nil {
				t.Fatal(err)
			}
			rows := decodeJSONOutputRows(t, out)
			if len(rows) != 1 {
				t.Fatalf("got %d rows, want 1", len(rows))
			}
			if rows[0]["progress"] != test.expected {
				t.Errorf(
					"progress = %#v, want %q",
					rows[0]["progress"],
					test.expected,
				)
			}
			for _, field := range []string{"started", "ended", "duration"} {
				if rows[0][field] != nil {
					t.Errorf("%s = %#v, want null", field, rows[0][field])
				}
			}
		})
	}
}
