/*
This file is part of REANA.
Copyright (C) 2022, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/datautils"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/validator"
	"github.com/spf13/cobra"

	"github.com/jedib0t/go-pretty/v6/text"
)

var diffPathTemplate = "/api/workflows/%s/diff/%s"

func TestDiff(t *testing.T) {
	workflowA := "my_workflow_a"
	workflowB := "my_workflow_b"

	tests := map[string]TestCmdParams{
		"all info": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_complete.json",
				},
			},
			args: []string{workflowA, workflowB},
			expected: []string{
				"Differences in workflow version", "@@ -1 +1 @@", "- v0.1", "+ v0.2",
				"Differences in workflow inputs", "@@ -1 +2 @@", "- removed input", "+ added input", "+ more input",
				"Differences in workflow outputs", "@@ -2 +1 @@", "- removed output", "- more output", "+ added output",
				"Differences in workflow specification", "@@ +1 @@", "+ added specs",
				"Differences in workflow workspace", "Only in my_workflow_a: test.yaml",
			},
			expectedStdout: []string{"@@ -1 +2 @@\n- removed input\n"},
			wantError:      true,
			wantErrorIs:    config.ErrEmpty,
		},
		"same specification": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_same_spec.json",
				},
			},
			args: []string{workflowA, workflowB},
			expected: []string{
				"No differences in REANA specifications",
				"Differences in workflow workspace", "Only in my_workflow_a: test.yaml",
			},
			unwanted: []string{
				"Differences in workflow version", "Differences in workflow inputs",
				"Differences in workflow specification", "Differences in workflow outputs",
			},
			wantError: true,
		},
		"no specification info": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_no_spec.json",
				},
			},
			args: []string{workflowA, workflowB},
			expected: []string{
				"Differences in workflow workspace", "Only in my_workflow_a: test.yaml",
			},
			unwanted: []string{
				"No differences in REANA specifications",
				"Differences in workflow version", "Differences in workflow inputs",
				"Differences in workflow specification", "Differences in workflow outputs",
			},
			wantError: true,
		},
		"incomplete workspace comparison": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_incomplete.json",
				},
			},
			args: []string{workflowA, workflowB},
			expectedStdout: []string{
				"No differences in REANA specifications",
				"Differences in workflow workspace", "Only in my_workflow_a: test.yaml",
			},
			expectedStderr: []string{
				"Cannot compare my_workflow_a/a and my_workflow_b/a: Permission denied.",
			},
			wantError:   true,
			wantErrorIs: config.ErrIncompleteComparison,
		},
		"workspaces not compared": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_not_compared.json",
				},
			},
			args: []string{workflowA, workflowB},
			expectedStdout: []string{
				"Differences in workflow inputs", "- removed input", "+ added input",
			},
			expectedStderr: []string{
				"Workspace of my_workflow_b does not exist.",
			},
			unwanted:    []string{"Differences in workflow workspace"},
			wantError:   true,
			wantErrorIs: config.ErrIncompleteComparison,
		},
		"lowercase unified shorthand": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_no_workspace.json",
					expectedQueryParams: map[string]string{
						"context_lines": "10",
					},
				},
			},
			args: []string{"-u", "10", workflowA, workflowB},
			expected: []string{
				"Workflow runs my_workflow_a and my_workflow_b have identical " +
					"specifications and workspaces.",
			},
			unwanted: []string{
				"No differences in REANA specifications",
				"Differences in workflow workspace",
			},
		},
		"uppercase unified shorthand": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusOK,
					responseFile: "diff_no_workspace.json",
					expectedQueryParams: map[string]string{
						"context_lines": "10",
					},
				},
			},
			args: []string{"-U", "10", workflowA, workflowB},
			expected: []string{
				"Workflow runs my_workflow_a and my_workflow_b have identical " +
					"specifications and workspaces.",
			},
			unwanted: []string{
				"No differences in REANA specifications",
				"Differences in workflow workspace",
			},
		},
		"unexisting workflow": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
					statusCode:   http.StatusNotFound,
					responseFile: "common_invalid_workflow.json",
				},
			},
			args: []string{workflowA, workflowB},
			expected: []string{
				"REANA_WORKON is set to invalid, but that workflow does not exist.",
			},
			wantError: true,
		},
		"invalid number of arguments": {
			args:      []string{workflowA},
			expected:  []string{"accepts 2 arg(s), received 1"},
			wantError: true,
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.cmd = "diff"
			testCmdRun(t, params)
		})
	}
}

func TestPrintDiff(t *testing.T) {
	tests := map[string]struct {
		lines          []string
		expectedColors []text.Color
	}{
		"default text": {
			lines:          []string{"default text"},
			expectedColors: []text.Color{text.Reset},
		},
		"diff info": {
			lines:          []string{"@@ -1,14 +1,26 @@"},
			expectedColors: []text.Color{text.FgCyan},
		},
		"removed text": {
			lines:          []string{"- removed text"},
			expectedColors: []text.Color{text.FgRed},
		},
		"added text": {
			lines:          []string{"+ added text"},
			expectedColors: []text.Color{text.FgGreen},
		},
		"empty line": {
			lines:          []string{"- removed text", "", "+ added text"},
			expectedColors: []text.Color{text.FgRed, text.Reset, text.FgGreen},
		},
		"mixed text": {
			lines: []string{
				"@@ -1 +1 @@",
				"context",
				"- removed text",
				"+ added text",
			},
			expectedColors: []text.Color{
				text.FgCyan,
				text.Reset,
				text.FgRed,
				text.FgGreen,
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			resBuf := new(bytes.Buffer)
			printDiff(test.lines, resBuf)
			result := strings.Split(
				strings.TrimSuffix(resBuf.String(), "\n"),
				"\n",
			)

			if len(result) != len(test.lines) {
				t.Fatalf(
					"Expected %d lines, got %d",
					len(test.lines),
					len(result),
				)
			}
			for i, line := range result {
				testBuf := new(bytes.Buffer)
				displayer.PrintColorable(
					test.lines[i],
					testBuf,
					test.expectedColors[i],
				)
				expected := testBuf.String()
				if line != expected {
					t.Errorf("Expected %s, got %s", expected, line)
				}
			}
		})
	}
}

func TestDiffKeepsEmptyWorkspaceLines(t *testing.T) {
	cmd := &cobra.Command{}
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	listing := "first\n\nsecond\n"
	displayDiffPayload(cmd, &operations.GetWorkflowDiffOKBody{
		WorkspaceListing: &listing,
	}, "wf.1", "wf.2")
	expected := "==> Differences in workflow workspace\nfirst\n\nsecond\n"
	if out.String() != expected {
		t.Errorf("Expected %q, got %q", expected, out.String())
	}
}

func TestPrintDiffLeavesUncolouredLinesPlain(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	text.EnableColors()
	savedIsTerminal := displayer.IsTerminal
	displayer.IsTerminal = func(io.Writer) bool { return true }
	t.Cleanup(func() { displayer.IsTerminal = savedIsTerminal })

	out := new(bytes.Buffer)
	printDiff([]string{"-a", "", " context", "+b"}, out)
	expected := text.FgRed.Sprint("-a") + "\n\n context\n" +
		text.FgGreen.Sprint("+b") + "\n"
	if out.String() != expected {
		t.Errorf("Expected %q, got %q", expected, out.String())
	}
}

func TestDiffSectionOrder(t *testing.T) {
	cmd := &cobra.Command{}
	out := new(bytes.Buffer)
	cmd.SetOut(out)
	listing := ""
	differ, _ := displayDiffPayload(cmd, &operations.GetWorkflowDiffOKBody{
		ReanaSpecification: map[string][]string{
			"workflow": {"+ added specs"},
			"outputs":  {},
			"zeta":     {"- 1", "+ 2"},
			"inputs":   {"- removed input"},
			"version":  {"+ v0.2"},
		},
		WorkspaceListing: &listing,
	}, "wf.1", "wf.2")
	if !differ {
		t.Errorf("Expected differences to be reported")
	}

	var headings []string
	for _, line := range datautils.SplitLinesNoEmpty(out.String()) {
		if strings.HasPrefix(line, config.LeadingMark) {
			headings = append(headings, line)
		}
	}
	expected := []string{
		"==> Differences in workflow inputs",
		"==> Differences in workflow version",
		"==> Differences in workflow zeta",
		"==> Differences in workflow specification",
	}
	if !slices.Equal(headings, expected) {
		t.Errorf("Expected headings %q, got %q", expected, headings)
	}
}

func TestDiffExitStatus(t *testing.T) {
	root := NewRootCmd()
	diff, _, err := root.Find([]string{"diff"})
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		err      error
		expected int
	}{
		"differences": {config.ErrEmpty, 1},
		"incomplete":  {config.ErrIncompleteComparison, 2},
		"error":       {fmt.Errorf("workflow b does not exist"), 2},
		"usage error": {validator.NewUsageError(fmt.Errorf("bad flag")), 2},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if got := ExitCode(root, diff, test.err); got != test.expected {
				t.Errorf("Expected exit status %d, got %d", test.expected, got)
			}
		})
	}
	if got := ExitCode(root, nil, fmt.Errorf("broken")); got != 1 {
		t.Errorf(
			"Expected exit status 1 without an executed command, got %d",
			got,
		)
	}
	status, _, err := root.Find([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ExitCode(root, status, fmt.Errorf("broken")); got != 1 {
		t.Errorf(
			"Expected other commands to exit with 1 on errors, got %d",
			got,
		)
	}
}

func TestDiffSeparatesSectionsWithOneEmptyLine(t *testing.T) {
	tests := map[string]struct {
		specification map[string][]string
		listing       string
		expected      string
	}{
		"identical": {
			specification: map[string][]string{"inputs": {}},
			expected: "Workflow runs wf.1 and wf.2 have identical specifications " +
				"and workspaces.\n",
		},
		"no sections": {
			specification: map[string][]string{},
			expected: "Workflow runs wf.1 and wf.2 have identical specifications " +
				"and workspaces.\n",
		},
		"specification only": {
			specification: map[string][]string{"inputs": {"-a", "+b"}},
			expected:      "==> Differences in workflow inputs\n-a\n+b\n",
		},
		"both sections": {
			specification: map[string][]string{"inputs": {"-a", "+b"}},
			listing:       "Only in wf.1: code\n",
			expected: "==> Differences in workflow inputs\n-a\n+b\n\n" +
				"==> Differences in workflow workspace\nOnly in wf.1: code\n",
		},
		"workspace only": {
			listing:  "Only in wf.1: code\n",
			expected: "==> Differences in workflow workspace\nOnly in wf.1: code\n",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := &cobra.Command{}
			out := new(bytes.Buffer)
			cmd.SetOut(out)
			listing := test.listing
			displayDiffPayload(cmd, &operations.GetWorkflowDiffOKBody{
				ReanaSpecification: test.specification,
				WorkspaceListing:   &listing,
			}, "wf.1", "wf.2")
			if out.String() != test.expected {
				t.Errorf("Expected %q, got %q", test.expected, out.String())
			}
		})
	}
}

func TestDiffWritesProfileWhenWorkflowsDiffer(t *testing.T) {
	workflowA, workflowB := "my_workflow_a", "my_workflow_b"
	dir := t.TempDir()
	inputs, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	// The command test helper reads its replies relative to the working
	// directory, so give it the test data in the temporary directory.
	if err := os.Symlink(inputs, filepath.Join(dir, "testdata")); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(dir, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	testCmdRun(t, TestCmdParams{
		cmd: "diff",
		serverResponses: map[string]ServerResponse{
			fmt.Sprintf(diffPathTemplate, workflowA, workflowB): {
				statusCode:   http.StatusOK,
				responseFile: "diff_complete.json",
			},
		},
		args:      []string{"--profile", "heap", workflowA, workflowB},
		wantError: true,
	})
	if _, err := os.Stat(fmt.Sprintf(profileOutputFormat, "heap")); err != nil {
		t.Errorf("Expected a heap profile: %v", err)
	}
}

func TestDiffReportsIncompleteWorkspaceComparisons(t *testing.T) {
	listing := "Only in wf.1: code\n"
	tests := map[string]struct {
		listing  *string
		warnings []string
		complete bool
		stderr   string
	}{
		"complete": {listing: &listing, warnings: []string{}, complete: true},
		"incomplete": {
			listing:  &listing,
			warnings: []string{"A further 2 warnings were omitted."},
			stderr:   "A further 2 warnings were omitted.",
		},
		"not compared": {
			warnings: []string{"Workspace of wf.2 does not exist."},
			stderr:   "Workspace of wf.2 does not exist.",
		},
		"not compared without warnings": {
			stderr: "The workspaces could not be compared.",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := &cobra.Command{}
			stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
			cmd.SetOut(stdout)
			cmd.SetErr(stderr)
			_, complete := displayDiffPayload(
				cmd,
				&operations.GetWorkflowDiffOKBody{
					WorkspaceListing:  test.listing,
					WorkspaceWarnings: test.warnings,
				},
				"wf.1",
				"wf.2",
			)
			if complete != test.complete {
				t.Errorf(
					"Expected complete %t, got %t",
					test.complete,
					complete,
				)
			}
			if !strings.Contains(stderr.String(), test.stderr) {
				t.Errorf(
					"Expected %q in stderr, got %q",
					test.stderr,
					stderr.String(),
				)
			}
			if test.stderr != "" &&
				strings.Contains(stdout.String(), test.stderr) {
				t.Errorf(
					"Expected no warnings in stdout, got %q",
					stdout.String(),
				)
			}
		})
	}
}

func TestDiffSummarisesOnlySpecificationsWhenIncomplete(t *testing.T) {
	cmd := &cobra.Command{}
	stdout := new(bytes.Buffer)
	cmd.SetOut(stdout)
	cmd.SetErr(new(bytes.Buffer))
	listing := ""
	displayDiffPayload(
		cmd,
		&operations.GetWorkflowDiffOKBody{
			ReanaSpecification: map[string][]string{"inputs": {}},
			WorkspaceListing:   &listing,
			WorkspaceWarnings: []string{
				"Cannot compare a and b: Permission denied.",
			},
		},
		"wf.1",
		"wf.2",
	)
	expected := "No differences in REANA specifications.\n"
	if stdout.String() != expected {
		t.Errorf("Expected %q, got %q", expected, stdout.String())
	}
}
