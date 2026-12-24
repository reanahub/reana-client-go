/*
This file is part of REANA.
Copyright (C) 2022, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/config"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"golang.org/x/exp/slices"
)

var uploadServerPath = "/api/workflows/%s/workspace"
var uploadWorkflowSpecServerPath = "/api/workflows/%s/specification"

func TestFileUpload(t *testing.T) {
	testFile := t.TempDir() + "/test.txt"
	_, err := os.Create(testFile)
	if err != nil {
		t.Fatalf("Error while creating test file: %s", err.Error())
	}

	tests := map[string]TestCmdParams{
		"valid upload": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(uploadServerPath, "my_workflow"): {
					statusCode:   http.StatusOK,
					responseFile: "upload_success.json",
				},
			},
			args: []string{"-w", "my_workflow", testFile},
			expected: []string{
				"test.txt was successfully uploaded.",
			},
		},
		"upload from response without specification": {
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(uploadWorkflowSpecServerPath, "my_workflow"): {
					statusCode:   http.StatusOK,
					responseFile: "common_empty.json",
				},
			},
			args:      []string{"-w", "my_workflow"},
			wantError: true,
			expected: []string{
				"workflow specification response is missing specification",
			},
		},
		"unexisting file": {
			args:      []string{"-w", "my_workflow", "non_existing"},
			wantError: true,
			expected: []string{
				"invalid value for 'PATHS': 'non_existing' does not exist",
			},
		},
		"unexisting workflow": {
			args:      []string{},
			wantError: true,
			expected: []string{
				"workflow name must be provided",
			},
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.cmd = "upload"
			testCmdRun(t, params)
		})
	}
}

func TestUploadContinuesAfterIndividualFailures(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"fail-first.txt",
		"success-one.txt",
		"fail-middle.txt",
		"success-two.txt",
		"fail-last.txt",
	}
	files := make([]string, 0, len(names))
	for _, name := range names {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}

	var mu sync.Mutex
	requestedFiles := make([]string, 0, len(files))
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost ||
				r.URL.Path != "/api/workflows/my_workflow/workspace" {
				t.Errorf("Unexpected request: %s %s", r.Method, r.URL.Path)
				http.NotFound(w, r)
				return
			}
			if got := r.Header.Get("Authorization"); got != "Bearer 1234" {
				t.Errorf("Expected Authorization Bearer 1234, got %q", got)
			}
			if r.URL.Query().Has("access_token") {
				t.Errorf("Access token leaked into query: %s", r.URL.RawQuery)
			}

			name := filepath.Base(r.URL.Query().Get("file_name"))
			mu.Lock()
			requestedFiles = append(requestedFiles, name)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if strings.HasPrefix(name, "fail-") {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = fmt.Fprintf(
					w,
					`{"message":"upload failed for %s"}`,
					name,
				)
				return
			}
			_, _ = w.Write([]byte(`{"message":"uploaded"}`))
		},
	))
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(func() {
		viper.Reset()
		server.Close()
	})

	rootCmd := NewRootCmd()
	args := []string{"upload", "-t", "1234", "-w", "my_workflow"}
	output, err := ExecuteCommand(rootCmd, append(args, files...)...)
	if !errors.Is(err, config.ErrEmpty) {
		t.Fatalf("Expected aggregated upload error, got %v", err)
	}
	for _, name := range names {
		if !strings.Contains(output, name) {
			t.Errorf("Expected output for %s, got %q", name, output)
		}
	}
	for _, name := range []string{"success-one.txt", "success-two.txt"} {
		if !strings.Contains(output, name+" was successfully uploaded") {
			t.Errorf("Expected successful output for %s, got %q", name, output)
		}
	}
	for _, name := range []string{
		"fail-first.txt",
		"fail-middle.txt",
		"fail-last.txt",
	} {
		if !strings.Contains(output, "upload failed for "+name) {
			t.Errorf("Expected failure output for %s, got %q", name, output)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(requestedFiles, names) {
		t.Errorf("Upload requests = %v, want %v", requestedFiles, names)
	}
}

func TestUploadStopsWhenAccessTokenIsRejected(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		filepath.Join(dir, "first.txt"),
		filepath.Join(dir, "second.txt"),
	}
	for _, file := range files {
		if err := os.WriteFile(file, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			requests++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Invalid access token."}`))
		},
	))
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(func() {
		viper.Reset()
		server.Close()
	})

	args := []string{"upload", "-t", "1234", "-w", "my_workflow"}
	_, err := ExecuteCommand(NewRootCmd(), append(args, files...)...)
	if err == nil || !strings.Contains(err.Error(), "Invalid access token.") {
		t.Fatalf("expected the server's 401 message, got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Errorf("expected one upload request, got %d", requests)
	}
}

func writeUploadTestFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func uploadDefaultFiles(
	t *testing.T,
	specification *operations.GetWorkflowSpecificationOKBodySpecification,
) ([]string, string) {
	t.Helper()
	var stderr strings.Builder
	cmd := &cobra.Command{}
	cmd.SetOut(&strings.Builder{})
	cmd.SetErr(&stderr)
	files, err := (&uploadOptions{}).defaultFiles(
		cmd,
		&operations.GetWorkflowSpecificationOKBody{
			Specification: specification,
		},
	)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	slices.Sort(files)
	return files, stderr.String()
}

func TestUploadDefaultFilesMatchPythonClient(t *testing.T) {
	t.Chdir(t.TempDir())
	writeUploadTestFiles(t, map[string]string{
		".gitignore":          "# comment\n*.root\r\n/data/top.txt\n",
		".reanaignore":        "tmp/\n!*.root\n",
		"code/main.root":      "",
		"tests/log.feature":   "",
		"tests/time.feature":  "",
		"data/keep.txt":       "",
		"data/top.txt":        "",
		"data/big.root":       "",
		"data/sub/top.txt":    "",
		"data/tmp/scratch":    "",
		"data/sub/tmp/nested": "",
	})
	if err := os.Symlink("keep.txt", "data/link"); err != nil {
		t.Fatal(err)
	}

	files, messages := uploadDefaultFiles(
		t,
		&operations.GetWorkflowSpecificationOKBodySpecification{
			Inputs: &operations.GetWorkflowSpecificationOKBodySpecificationInputs{
				// Ignore files apply only to the input directories.
				Files:       []string{"code/main.root", "tests/log.feature"},
				Directories: []string{"data"},
			},
			Tests: &operations.GetWorkflowSpecificationOKBodySpecificationTests{
				Files: []string{"tests/log.feature", "tests/time.feature"},
			},
		},
	)

	want := []string{
		"code/main.root",
		"data/keep.txt",
		"data/sub/top.txt",
		"tests/log.feature",
		"tests/time.feature",
	}
	if !slices.Equal(files, want) {
		t.Errorf("Got files %q, want %q", files, want)
	}
	for _, message := range []string{
		"Detected .gitignore file. Some files might get ignored.",
		"Detected .reanaignore file. Some files might get ignored.",
		"Ignoring symlink data/link",
	} {
		if !strings.Contains(messages, message) {
			t.Errorf("Missing message %q in %q", message, messages)
		}
	}
}

func TestUploadDefaultFilesWithoutOptionalSections(t *testing.T) {
	t.Chdir(t.TempDir())
	writeUploadTestFiles(t, map[string]string{".gitignore": "*\n"})

	for name, specification := range map[string]*operations.GetWorkflowSpecificationOKBodySpecification{
		"no sections": {},
		"empty inputs": {
			Inputs: &operations.GetWorkflowSpecificationOKBodySpecificationInputs{},
		},
		"empty tests": {
			Tests: &operations.GetWorkflowSpecificationOKBodySpecificationTests{},
		},
	} {
		t.Run(name, func(t *testing.T) {
			files, messages := uploadDefaultFiles(t, specification)
			if len(files) != 0 || messages != "" {
				t.Errorf("Got files %q and messages %q", files, messages)
			}
		})
	}
}

func TestUploadDefaultFilesWithoutIgnoreFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	writeUploadTestFiles(t, map[string]string{
		"data/a.root":  "",
		"data/b/c.txt": "",
	})

	files, messages := uploadDefaultFiles(
		t,
		&operations.GetWorkflowSpecificationOKBodySpecification{
			Inputs: &operations.GetWorkflowSpecificationOKBodySpecificationInputs{
				Directories: []string{"./data/"},
			},
		},
	)
	if want := []string{"data/a.root", "data/b/c.txt"}; !slices.Equal(
		files,
		want,
	) {
		t.Errorf("Got files %q, want %q", files, want)
	}
	if messages != "" {
		t.Errorf("Unexpected messages %q", messages)
	}
}

func TestUploadDefaultFilesUploadEachFileOnce(t *testing.T) {
	t.Chdir(t.TempDir())
	writeUploadTestFiles(t, map[string]string{
		"tests/check.feature": "",
		"tests/other.feature": "",
	})

	files, _ := uploadDefaultFiles(
		t,
		&operations.GetWorkflowSpecificationOKBodySpecification{
			Inputs: &operations.GetWorkflowSpecificationOKBodySpecificationInputs{
				Directories: []string{"tests"},
			},
			Tests: &operations.GetWorkflowSpecificationOKBodySpecificationTests{
				Files: []string{"./tests/check.feature"},
			},
		},
	)

	want := []string{"./tests/check.feature", "tests/other.feature"}
	if !slices.Equal(files, want) {
		t.Errorf("Got files %q, want %q", files, want)
	}
}

func TestUploadDefaultFilesFailOnMissingTestFile(t *testing.T) {
	t.Chdir(t.TempDir())
	_, err := (&uploadOptions{}).defaultFiles(
		&cobra.Command{},
		&operations.GetWorkflowSpecificationOKBody{
			Specification: &operations.GetWorkflowSpecificationOKBodySpecification{
				Tests: &operations.GetWorkflowSpecificationOKBodySpecificationTests{
					Files: []string{"tests/missing.feature"},
				},
			},
		},
	)
	if err == nil || !strings.Contains(err.Error(), "missing.feature") {
		t.Errorf("Expected an error naming the missing file, got %v", err)
	}
}

func TestUploadSendsOnlyFilesThatAreNotIgnored(t *testing.T) {
	t.Chdir(t.TempDir())
	writeUploadTestFiles(t, map[string]string{
		".gitignore":        "*.root\n",
		".reanaignore":      "scratch/\n",
		"code/fit.py":       "",
		"tests/fit.feature": "",
		"data/events.csv":   "",
		"data/big.root":     "",
		"data/scratch/tmp":  "",
	})

	var mu sync.Mutex
	var uploaded []string
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method + " " + r.URL.Path {
			case "GET /api/workflows/my_workflow/specification":
				_, _ = w.Write([]byte(`{"parameters": {}, "specification": {
					"inputs": {"files": ["code/fit.py"], "directories": ["data"]},
					"tests": {"files": ["tests/fit.feature"]}}}`))
			case "POST /api/workflows/my_workflow/workspace":
				mu.Lock()
				uploaded = append(uploaded, r.URL.Query().Get("file_name"))
				mu.Unlock()
				_, _ = w.Write([]byte(`{"message":"uploaded"}`))
			default:
				t.Errorf("Unexpected request: %s %s", r.Method, r.URL.Path)
				http.NotFound(w, r)
			}
		},
	))
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(func() {
		viper.Reset()
		server.Close()
	})

	_, err := ExecuteCommand(
		NewRootCmd(),
		"upload", "-t", "1234", "-w", "my_workflow",
	)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(uploaded)
	want := []string{"code/fit.py", "data/events.csv", "tests/fit.feature"}
	if !slices.Equal(uploaded, want) {
		t.Errorf("Uploaded %q, want %q", uploaded, want)
	}
}
