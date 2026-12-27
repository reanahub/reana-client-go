/*
This file is part of REANA.
Copyright (C) 2022, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package displayer

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/reanahub/reana-client-go/pkg/datautils"

	"github.com/jedib0t/go-pretty/v6/text"
)

func TestDisplayTable(t *testing.T) {
	tests := map[string]struct {
		headers []string
		rows    [][]any
	}{
		"uppercase headers": {
			headers: []string{"HEADER1", "HEADER2"},
		},
		"lowercase headers": {
			headers: []string{"header1", "header2"},
		},
		"one row": {
			headers: []string{"HEADER1", "HEADER2"},
			rows: [][]any{
				{1, "test"},
			},
		},
		"many rows": {
			headers: []string{"HEADER1", "header2", "HEADER3"},
			rows: [][]any{
				{1, "test", true},
				{2, "test2", false},
				{3, "test3", true},
				{4.5, "this row is built different", false},
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			DisplayTable(test.headers, test.rows, buf)
			result := buf.String()

			lines := datautils.SplitLinesNoEmpty(result)
			if len(lines) != len(test.rows)+1 {
				t.Fatalf(
					"Expected %d table lines, got %d",
					len(test.rows)+1,
					len(lines),
				)
			}

			for _, header := range test.headers {
				header = strings.ToUpper(header)
				if !strings.Contains(lines[0], header) {
					t.Fatalf(
						"Expected to contain header: \"%s\", got: \"%s\"",
						header,
						result,
					)
				}
			}

			for i, row := range test.rows {
				for j, col := range row {
					if !strings.Contains(lines[i+1], fmt.Sprintf("%v", col)) {
						t.Fatalf(
							"Expected to contain row %d column %d: '%s', got: '%s'",
							i,
							j,
							col,
							result,
						)
					}
				}
			}
		})
	}
}

func TestDisplayJsonOutput(t *testing.T) {
	tests := map[string]struct {
		arg      any
		expected string
	}{
		"string": {
			arg: "test", expected: "\"test\"\n",
		},
		"int": {
			arg: 1, expected: "1\n",
		},
		"float": {
			arg: 1.1, expected: "1.1\n",
		},
		"array of strings": {
			arg: []string{
				"test",
				"test2",
			}, expected: "[\n  \"test\",\n  \"test2\"\n]\n",
		},
		"array of any": {
			arg: []any{1, "test"}, expected: "[\n  1,\n  \"test\"\n]\n",
		},
		"map of strings": {
			arg: map[string]string{
				"key": "value",
			}, expected: "{\n  \"key\": \"value\"\n}\n",
		},
		"map of any": {
			arg: map[string]any{
				"key":  1,
				"key2": true,
			}, expected: "{\n  \"key\": 1,\n  \"key2\": true\n}\n",
		},
		// The same output as in the tests of the Python client.
		"characters kept as they are": {
			arg: []map[string]string{{
				"status": "finished",
				"cmd":    "mkdir x && cat <in >out",
				"name":   "café",
			}},
			expected: `[
  {
    "cmd": "mkdir x && cat <in >out",
    "name": "café",
    "status": "finished"
  }
]
`,
		},
		"nested keys sorted": {
			arg: map[string]any{
				"job_logs": map[string]any{
					"b": map[string]any{"z": 1, "a": nil},
					"a": map[string]any{},
				},
				"engine": "",
			},
			expected: `{
  "engine": "",
  "job_logs": {
    "a": {},
    "b": {
      "a": null,
      "z": 1
    }
  }
}
`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			err := DisplayJsonOutput(test.arg, buf)
			if err != nil {
				t.Fatalf("Unexpected error: %s", err)
			}

			result := buf.String()
			if result != test.expected {
				t.Fatalf("Expected: '%s', got: '%s'", test.expected, result)
			}
		})
	}
}

func TestDisplayMessage(t *testing.T) {
	enableColours(t)
	arrow := text.Colors{text.Bold, text.FgBlue}.Sprint("==>")
	tests := map[string]struct {
		msg      string
		msgType  MessageType
		indented bool
		expected string
		plain    string
	}{
		"success": {
			msg:      "test success",
			msgType:  Success,
			expected: "test success\n",
			plain:    "test success\n",
		},
		"success indented": {
			msg:      "test success indented",
			msgType:  Success,
			indented: true,
			expected: "  test success indented\n",
			plain:    "  test success indented\n",
		},
		"error": {
			msg:     "test error",
			msgType: Error,
			expected: text.Colors{
				text.Bold,
				text.FgRed,
			}.Sprint(
				"Error:",
			) + " test error\n",
			plain: "Error: test error\n",
		},
		"warning is never indented": {
			msg:      "test warning",
			msgType:  Warning,
			indented: true,
			expected: text.Colors{
				text.Bold,
				text.FgYellow,
			}.Sprint(
				"Warning:",
			) + " test warning\n",
			plain: "Warning: test warning\n",
		},
		"info": {
			msg:      "test info",
			msgType:  Info,
			expected: arrow + " " + text.Bold.Sprint("test info") + "\n",
			plain:    "==> test info\n",
		},
		"info with a body": {
			msg:      "test info\nbody",
			msgType:  Info,
			expected: arrow + " " + text.Bold.Sprint("test info") + "\nbody\n",
			plain:    "==> test info\nbody\n",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			for _, terminal := range []bool{true, false} {
				setTerminal(t, terminal)
				streams := &testStreams{}
				DisplayMessage(test.msg, test.msgType, test.indented, streams)
				result, other := streams.err.String(), streams.out.String()
				if test.msgType == Success {
					result, other = other, result
				}
				expected := test.plain
				if terminal {
					expected = test.expected
				}
				if result != expected {
					t.Errorf(
						"terminal %t: expected %q, got %q",
						terminal,
						expected,
						result,
					)
				}
				if other != "" {
					t.Errorf(
						"terminal %t: unexpected output on the other stream: %q",
						terminal,
						other,
					)
				}
			}
		})
	}
}

// enableColours turns colours on, whatever the environment of the tests.
func enableColours(t *testing.T) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	text.EnableColors()
}

// setTerminal makes the displayer treat every writer as a terminal or not,
// with colours on.
func setTerminal(t *testing.T, terminal bool) {
	t.Helper()
	enableColours(t)
	saved := IsTerminal
	IsTerminal = func(io.Writer) bool { return terminal }
	t.Cleanup(func() { IsTerminal = saved })
}

func TestDisplayMessageStreams(t *testing.T) {
	tests := map[MessageType]bool{
		Success: false,
		Warning: true,
		Error:   true,
		Info:    true,
	}
	for messageType, toStderr := range tests {
		for _, indented := range []bool{false, true} {
			streams := &testStreams{}
			DisplayMessage("message", messageType, indented, streams)
			got := streams.err.Len() > 0
			if got != toStderr || (streams.out.Len() > 0) == toStderr {
				t.Errorf(
					"%s (indented %t): stdout %q, stderr %q",
					messageType,
					indented,
					streams.out.String(),
					streams.err.String(),
				)
			}
		}
	}
}

type testStreams struct {
	out, err bytes.Buffer
}

func (s *testStreams) OutOrStdout() io.Writer { return &s.out }

func (s *testStreams) ErrOrStderr() io.Writer { return &s.err }

func TestWriteDetail(t *testing.T) {
	setTerminal(t, true)
	arrow := text.Colors{text.Bold, text.FgBlue}.Sprint("==>")
	tests := map[string]struct {
		label, value string
		valueColors  []text.Color
		expected     string
	}{
		"value": {
			label: "Command", value: "echo 1",
			expected: arrow + " " + text.Bold.Sprint("Command:") + " echo 1\n",
		},
		"coloured value": {
			label: "Status", value: "failed",
			valueColors: []text.Color{text.FgRed},
			expected: arrow + " " + text.Bold.Sprint("Status:") + " " +
				text.FgRed.Sprint("failed") + "\n",
		},
		"label alone": {
			label:    "Logs",
			expected: arrow + " " + text.Bold.Sprint("Logs:") + "\n",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			WriteDetail(buf, test.label, test.value, test.valueColors...)
			if buf.String() != test.expected {
				t.Errorf("Expected %q, got %q", test.expected, buf.String())
			}
		})
	}

	setTerminal(t, false)
	buf := new(bytes.Buffer)
	WriteDetail(buf, "Status", "failed", text.FgRed)
	if buf.String() != "==> Status: failed\n" {
		t.Errorf(
			"Expected plain detail outside a terminal, got %q",
			buf.String(),
		)
	}
}

func TestPrintColorable(t *testing.T) {
	enableColours(t)
	tests := map[string]struct {
		str          string
		colorOptions []text.Color
		expected     string
	}{
		"simple text": {
			str: "test", expected: "test",
		},
		"bold": {
			str: "test\ntest", colorOptions: []text.Color{text.Bold},
			expected: text.Bold.Sprint("test\ntest"),
		},
		"bold and colored": {
			str: "test", colorOptions: []text.Color{text.Bold, text.FgRed},
			expected: text.Colors{text.Bold, text.FgRed}.Sprint("test"),
		},
		"multiple options": {
			str: "test", colorOptions: []text.Color{text.ReverseVideo, text.FgRed, text.Underline, text.Italic},
			expected: text.Colors{
				text.ReverseVideo,
				text.FgRed,
				text.Underline,
				text.Italic,
			}.Sprint(
				"test",
			),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			setTerminal(t, true)
			buf := new(bytes.Buffer)
			PrintColorable(test.str, buf, test.colorOptions...)
			result := buf.String()
			if result != test.expected {
				t.Fatalf("Expected: '%s', got: '%s'", test.expected, result)
			}
		})
	}
}

func TestNoColorDisablesColourOnTerminal(t *testing.T) {
	for _, value := range []string{"1", "0"} {
		setTerminal(t, true)
		t.Setenv("NO_COLOR", value)
		streams := &testStreams{}
		DisplayMessage("test error", Error, false, streams)
		if streams.err.String() != "Error: test error\n" {
			t.Errorf("NO_COLOR=%s: got %q", value, streams.err.String())
		}
	}
}

func TestIsTerminalRejectsFilesAndDevices(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devNull.Close() }()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	for name, out := range map[string]io.Writer{
		"device": devNull,
		"pipe":   writer,
		"buffer": &bytes.Buffer{},
	} {
		if IsTerminal(out) {
			t.Errorf("%s reported as a terminal", name)
		}
	}
}

func TestPrintColorableOutsideTerminal(t *testing.T) {
	buf := new(bytes.Buffer)
	PrintColorable("test", buf, text.Bold, text.FgRed)
	if buf.String() != "test" {
		t.Fatalf("expected no colour outside a terminal, got %q", buf.String())
	}
}
