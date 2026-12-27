/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package tester

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type downloadMockFetcher struct {
	*mockFetcher
	download DownloadedFile
	err      error
}

func (f *downloadMockFetcher) Download(
	_, _ string,
) (DownloadedFile, error) {
	return f.download, f.err
}

func TestWorkspaceDownloadPathUsesRelativePath(t *testing.T) {
	if got := workspaceDownloadPath(`"/result.txt"`); got != "result.txt" {
		t.Errorf("got %q, want result.txt", got)
	}
}

func TestHumanReadableToBytesRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{
		"invalid",
		// Overflow float64 to exercise the ParseFloat error branch.
		strings.Repeat("9", 400),
		"1 KB",
	} {
		if _, err := humanReadableToBytes(value); err == nil {
			t.Errorf("expected %q to be rejected", value)
		}
	}
}

func TestLogsContainStructuredEngineDataAndJobOutput(t *testing.T) {
	logs := WorkflowLogs{
		EngineSpecific: json.RawMessage(`{"dag":{"nodes":[]}}`),
		JobLogs:        []JobLog{{Logs: "job output"}, {}},
	}
	if !strings.Contains(engineSpecificText(logs.EngineSpecific), `"dag"`) {
		t.Error("engine-specific JSON was not rendered")
	}
	if engineSpecificText(nil) != "" {
		t.Error("empty engine-specific data was not ignored")
	}
	if !logsContain(logs, "job output") {
		t.Error("job log content was not found")
	}
	if logsContain(logs, "missing") {
		t.Error("unexpected log content was found")
	}
}

func TestEngineSpecificTextMatchesPythonClient(t *testing.T) {
	for content, want := range map[string]string{
		"":     "",
		"null": "",
		"{}":   "",
		`{ "dag" : { "nodes" : ["a,b: \"c\"", 1] , "n" : 12345678901234567890 } }`: `{"dag": {"nodes": ["a,b: \"c\"", 1], "n": 12345678901234567890}}`,
		`"engine output"`:                  `"engine output"`,
		`{"nodes": ["r\u00e9co", "a\\b"]}`: `{"nodes": ["réco", "a\\b"]}`,
	} {
		got := engineSpecificText(json.RawMessage(content))
		if got != want {
			t.Errorf("engineSpecificText(%q) = %q, want %q", content, got, want)
		}
	}
}

func TestParseWorkflowTimeRejectsInvalidValue(t *testing.T) {
	if _, err := parseWorkflowTime("not-a-timestamp"); err == nil {
		t.Error("expected invalid timestamp error")
	}
}

func TestAssertWorkflowStatusReportsMismatch(t *testing.T) {
	fetcher := newMockFetcher()
	handler := assertWorkflowStatus(fetcher)
	if err := handler(
		"analysis.1",
		map[string]string{"status_workflow": `"failed"`},
	); err == nil {
		t.Error("expected workflow status mismatch")
	}
	if err := handler(
		"analysis.1",
		map[string]string{"status_workflow": `"finished"`},
	); err != nil {
		t.Fatalf("unexpected workflow status error: %v", err)
	}
}

func TestAssertFileContainsRejectsUnsupportedContent(t *testing.T) {
	t.Run("archive", func(t *testing.T) {
		fetcher := &downloadMockFetcher{
			mockFetcher: newMockFetcher(),
			download:    DownloadedFile{IsArchive: true},
		}
		err := assertFileContains(fetcher)(
			"analysis.1",
			map[string]string{
				"filename": `"results/archive.zip"`,
				"content":  "value",
			},
		)
		var skipped *stepSkipped
		if !errors.As(err, &skipped) {
			t.Fatalf("expected archive assertion to be skipped, got %v", err)
		}
	})

	t.Run("non-UTF-8", func(t *testing.T) {
		fetcher := &downloadMockFetcher{
			mockFetcher: newMockFetcher(),
			download:    DownloadedFile{Content: []byte{0xff}},
		}
		err := assertFileContains(fetcher)(
			"analysis.1",
			map[string]string{
				"filename": `"results/data.bin"`,
				"content":  "value",
			},
		)
		if err == nil || !strings.Contains(err.Error(), "valid UTF-8") {
			t.Fatalf("expected UTF-8 error, got %v", err)
		}
	})

}

func TestAssertFileContainsReportsContentMismatch(t *testing.T) {
	fetcher := &downloadMockFetcher{
		mockFetcher: newMockFetcher(),
		download:    DownloadedFile{Content: []byte("present")},
	}
	if err := assertFileContains(fetcher)(
		"analysis.1",
		map[string]string{
			"filename": `"results/message.txt"`,
			"content":  "missing",
		},
	); err == nil {
		t.Error("expected file content mismatch")
	}
}

func TestAssertFileChecksumReportsMismatch(t *testing.T) {
	if err := assertFileChecksum(newMockFetcher())(
		"analysis.1",
		map[string]string{
			"algorithm": "sha256",
			"filename":  `"results/message.txt"`,
			"checksum":  "wrong",
		},
	); err == nil {
		t.Error("expected checksum mismatch")
	}
}

// reasonFetcher returns the same workflow data as the Python client tests in
// reana-commons, so that both clients can be checked for the same reasons.
type reasonFetcher struct {
	files     []FileInfo
	diskUsage int64
	download  DownloadedFile
	calls     int
}

func (f *reasonFetcher) Status(string) (WorkflowStatus, error) {
	f.calls++
	return WorkflowStatus{
		Name:          "test-workflow",
		Status:        "finished",
		RunStartedAt:  "2018-10-29T12:51:04",
		RunFinishedAt: "2018-10-29T12:55:01",
	}, nil
}

func (f *reasonFetcher) Specification(string) (WorkflowSpecification, error) {
	f.calls++
	return WorkflowSpecification{OutputFiles: []string{"plot.png"}}, nil
}

func (f *reasonFetcher) Files(string, string) ([]FileInfo, error) {
	f.calls++
	return f.files, nil
}

func (f *reasonFetcher) DiskUsage(
	_ string,
	summarize bool,
) ([]FileInfo, error) {
	f.calls++
	if summarize {
		return []FileInfo{{Size: f.diskUsage}}, nil
	}
	return []FileInfo{{Name: "/input.txt"}}, nil
}

func (f *reasonFetcher) Logs(_ string, steps []string) (WorkflowLogs, error) {
	f.calls++
	logs := WorkflowLogs{
		WorkflowLogs: "This is the workflow engine log output.",
		JobLogs: []JobLog{
			{
				ID:         "job-id-1",
				JobName:    "job-name-1",
				Logs:       "Job logs of the job 1",
				StartedAt:  "2018-10-29T12:51:04",
				FinishedAt: "2018-10-29T12:51:37",
			},
			{
				ID:         "job-id-2",
				JobName:    "job-name-2",
				Logs:       "Job logs of the job 2",
				StartedAt:  "2018-10-29T12:51:38",
				FinishedAt: "2018-10-29T12:55:01",
			},
			{
				ID:        "job-id-3",
				JobName:   "job-name-3",
				StartedAt: "2018-10-29T12:55:02",
			},
		},
	}
	if len(steps) > 0 {
		var jobs []JobLog
		for _, job := range logs.JobLogs {
			if job.JobName == steps[0] {
				jobs = append(jobs, job)
			}
		}
		logs.JobLogs = jobs
	}
	return logs, nil
}

func (f *reasonFetcher) Download(string, string) (DownloadedFile, error) {
	f.calls++
	return f.download, nil
}

func TestFailedStepReasons(t *testing.T) {
	fileSize := []FileInfo{{Name: "data.txt", Size: 2048}}
	hello := DownloadedFile{Content: []byte("hello")}
	tests := []struct {
		name      string
		handler   func(DataFetcher) stepHandler
		arguments map[string]string
		fetcher   reasonFetcher
		want      string
		noFetch   bool
	}{
		{
			name:      "workflow status",
			handler:   assertWorkflowStatus,
			arguments: map[string]string{"status_workflow": `"failed"`},
			want:      `The status of the workflow "test-workflow" is "finished"; expected "failed".`,
		},
		{
			name: "workspace does not contain",
			handler: func(f DataFetcher) stepHandler {
				return assertWorkspaceContains(f, true)
			},
			arguments: map[string]string{"filename": `"missing.txt"`},
			want:      `The workspace does not contain "missing.txt".`,
		},
		{
			name: "workspace contains",
			handler: func(f DataFetcher) stepHandler {
				return assertWorkspaceContains(f, false)
			},
			arguments: map[string]string{"filename": "input.txt"},
			want:      `The workspace contains "input.txt".`,
		},
		{
			name:    "outputs",
			handler: assertAllOutputs,
			want:    `The workspace does not contain "plot.png".`,
		},
		{
			name: "logs",
			handler: func(f DataFetcher) stepHandler {
				return assertLogsContain(f, "all")
			},
			arguments: map[string]string{"content": "absent"},
			want:      `The logs do not contain "absent".`,
		},
		{
			name: "engine logs",
			handler: func(f DataFetcher) stepHandler {
				return assertLogsContain(f, "engine")
			},
			arguments: map[string]string{"content": "absent"},
			want:      `The engine logs do not contain "absent".`,
		},
		{
			name: "job logs",
			handler: func(f DataFetcher) stepHandler {
				return assertLogsContain(f, "job")
			},
			arguments: map[string]string{"content": "absent"},
			want:      `The job logs do not contain "absent".`,
		},
		{
			name:    "step logs",
			handler: assertStepLogsContain,
			arguments: map[string]string{
				"step_name": "job-name-1",
				"content":   "job 2",
			},
			want: `The job logs for the step "job-name-1" do not contain "job 2".`,
		},
		{
			name:    "step logs of a missing step",
			handler: assertStepLogsContain,
			arguments: map[string]string{
				"step_name": "missing",
				"content":   "job",
			},
			want: `No job was found for the step "missing".`,
		},
		{
			name:    "file content",
			handler: assertFileContains,
			arguments: map[string]string{
				"filename": "results/data.txt",
				"content":  "absent",
			},
			fetcher: reasonFetcher{download: hello},
			want:    `The file "results/data.txt" does not contain "absent".`,
		},
		{
			name:    "file encoding",
			handler: assertFileContains,
			arguments: map[string]string{
				"filename": "plot.png",
				"content":  "x",
			},
			fetcher: reasonFetcher{
				download: DownloadedFile{Content: []byte("\x89PNG")},
			},
			want: `The file "plot.png" is not valid UTF-8 text.`,
		},
		{
			name:    "checksum",
			handler: assertFileChecksum,
			arguments: map[string]string{
				"algorithm": "SHA256",
				"filename":  "data.txt",
				"checksum":  "0000",
			},
			fetcher: reasonFetcher{download: hello},
			want: `The sha256 checksum of the file "data.txt" is ` +
				`"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"; ` +
				`expected "0000".`,
		},
		{
			name:    "checksum algorithm",
			handler: assertFileChecksum,
			arguments: map[string]string{
				"algorithm": "crc32",
				"filename":  "data.txt",
				"checksum":  "0",
			},
			want: `The checksum algorithm "crc32" is not supported; ` +
				`use sha256, sha512, md5 or adler32.`,
			noFetch: true,
		},
		{
			name:      "workflow duration",
			handler:   assertWorkflowDuration,
			arguments: map[string]string{"n_minutes": "2"},
			want:      "The workflow took 3.95 minutes; expected less than 2 minutes.",
		},
		{
			name:      "workflow duration limit",
			handler:   assertWorkflowDuration,
			arguments: map[string]string{"n_minutes": "five"},
			want:      `The duration limit "five" must be a number of minutes.`,
			noFetch:   true,
		},
		{
			name:    "step duration",
			handler: assertStepDuration,
			arguments: map[string]string{
				"step_name": "job-name-2",
				"n_minutes": "2.5",
			},
			want: `The step "job-name-2" took 3.38 minutes; expected less than 2.5 minutes.`,
		},
		{
			name:    "step duration of a missing step",
			handler: assertStepDuration,
			arguments: map[string]string{
				"step_name": "missing",
				"n_minutes": "5",
			},
			want: `No job was found for the step "missing".`,
		},
		{
			name:    "step duration of an unfinished step",
			handler: assertStepDuration,
			arguments: map[string]string{
				"step_name": "job-name-3",
				"n_minutes": "5",
			},
			want: `The step "job-name-3" has not finished.`,
		},
		{
			name:    "step logs of a job without logs",
			handler: assertStepLogsContain,
			arguments: map[string]string{
				"step_name": "job-name-3",
				"content":   "job",
			},
			want: `The job logs for the step "job-name-3" do not contain "job".`,
		},
		{
			name:    "step duration limit",
			handler: assertStepDuration,
			arguments: map[string]string{
				"step_name": "missing",
				"n_minutes": "five",
			},
			want:    `The duration limit "five" must be a number of minutes.`,
			noFetch: true,
		},
		{
			name:    "exact file size",
			handler: assertExactFileSize,
			arguments: map[string]string{
				"filename": "./data.txt",
				"dim":      "1 KiB",
			},
			fetcher: reasonFetcher{files: fileSize},
			want:    `The size of the file "./data.txt" is 2048 bytes; expected 1024 bytes.`,
		},
		{
			name:    "file size range",
			handler: assertApproximateFileSize,
			arguments: map[string]string{
				"filename": "data.txt",
				"dim1":     "4KiB",
				"dim2":     "3KiB",
			},
			fetcher: reasonFetcher{files: fileSize},
			want: `The size of the file "data.txt" is 2048 bytes; ` +
				`expected between 3072 and 4096 bytes.`,
		},
		{
			name:    "no matching entry",
			handler: assertExactFileSize,
			arguments: map[string]string{
				"filename": "data.txt",
				"dim":      "1 KiB",
			},
			want: `No workspace entry matches "data.txt".`,
		},
		{
			name:    "several matching entries",
			handler: assertExactFileSize,
			arguments: map[string]string{
				"filename": "*.txt",
				"dim":      "1 KiB",
			},
			fetcher: reasonFetcher{files: []FileInfo{
				{Name: "a.txt", Size: 2048},
				{Name: "b.txt", Size: 2048},
			}},
			want: `The workspace contains 2 entries matching "*.txt"; expected exactly one.`,
		},
		{
			name: "workspace maximum size",
			handler: func(f DataFetcher) stepHandler {
				return assertWorkspaceSize(f, true)
			},
			arguments: map[string]string{"dim": "1 KiB"},
			fetcher:   reasonFetcher{diskUsage: 2048},
			want:      "The workspace size is 2048 bytes; expected at most 1024 bytes.",
		},
		{
			name: "workspace minimum size",
			handler: func(f DataFetcher) stepHandler {
				return assertWorkspaceSize(f, false)
			},
			arguments: map[string]string{"dim": "1 MiB"},
			fetcher:   reasonFetcher{diskUsage: 2048},
			want:      "The workspace size is 2048 bytes; expected at least 1048576 bytes.",
		},
		{
			name: "unknown size unit",
			handler: func(f DataFetcher) stepHandler {
				return assertWorkspaceSize(f, true)
			},
			arguments: map[string]string{"dim": "12 XB"},
			want:      `The size "12 XB" has an unknown unit "XB".`,
			noFetch:   true,
		},
		{
			name: "unparseable size",
			handler: func(f DataFetcher) stepHandler {
				return assertWorkspaceSize(f, true)
			},
			arguments: map[string]string{"dim": "abc"},
			want:      `The size "abc" cannot be parsed.`,
			noFetch:   true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fetcher := test.fetcher
			err := test.handler(&fetcher)("test-workflow", test.arguments)
			var failed *assertionFailed
			if !errors.As(err, &failed) {
				t.Fatalf("got %v, want a failed assertion", err)
			}
			if err.Error() != test.want {
				t.Errorf("got reason %q, want %q", err.Error(), test.want)
			}
			if test.noFetch && fetcher.calls != 0 {
				t.Errorf("got %d data requests, want none", fetcher.calls)
			}
		})
	}
}
