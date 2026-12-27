/*
This file is part of REANA.
Copyright (C) 2026 CERN.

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
	"testing"
	"time"

	"github.com/reanahub/reana-client-go/pkg/auth"
	"github.com/reanahub/reana-client-go/pkg/config"

	"github.com/spf13/viper"
)

const passingFeature = `Feature: command
Scenario: workflow passed
  When the workflow is finished
  Then the workflow status should be finished
`

func writeCommandFeature(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func serveTestStatus(w http.ResponseWriter, status string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(
		w,
		`{"name":"analysis.1","status":%q,"progress":{}}`,
		status,
	)
}

func configureTestServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	t.Cleanup(func() {
		server.Close()
		viper.Reset()
	})
}

func requireTestToken(t *testing.T, request *http.Request) {
	t.Helper()
	if got := request.Header.Get("Authorization"); got != "Bearer 1234" {
		t.Errorf("got Authorization %q, want Bearer 1234", got)
	}
	if request.URL.Query().Has("access_token") {
		t.Errorf("access token leaked into query: %s", request.URL.RawQuery)
	}
}

func TestTestCommandUsesStoredOIDCToken(t *testing.T) {
	t.Setenv("REANA_ACCESS_TOKEN", "")
	t.Setenv("REANA_CLIENT_CONFIG", t.TempDir()+"/credentials.json")
	feature := writeCommandFeature(t, "stored.feature", passingFeature)
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer stored.jwt.token" {
			t.Errorf("got Authorization %q, want stored token", got)
		}
		if r.URL.Query().Has("access_token") {
			t.Errorf("access token leaked into query: %s", r.URL.RawQuery)
		}
		serveTestStatus(w, "finished")
	})
	store, err := auth.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Put(viper.GetString("server-url"), auth.Credentials{
		AccessToken:          "stored.jwt.token",
		AccessTokenExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339),
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	output, err := ExecuteCommand(
		NewRootCmd(), "test", "-w", "analysis.1", "-n", feature,
	)
	if err != nil {
		t.Fatalf("test command failed: %v", err)
	}
	if !strings.HasSuffix(output, "==> Test results\n1 passed\n") {
		t.Errorf("unexpected output: %q", output)
	}
}

func TestTestCommandUsesRepeatedFeatureFileOptions(t *testing.T) {
	first := writeCommandFeature(t, "first.feature", passingFeature)
	second := writeCommandFeature(t, "second.feature", passingFeature)
	statusCalls := 0
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		switch r.URL.Path {
		case "/api/workflows/analysis.1/status":
			statusCalls++
			serveTestStatus(w, "finished")
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
	})

	output, err := ExecuteCommand(
		NewRootCmd(),
		"test",
		"-t", "1234",
		"-w", "analysis.1",
		"-n", first,
		"-n", second,
	)
	if err != nil {
		t.Fatalf("test command failed: %v", err)
	}
	for _, expected := range []string{
		"==> Testing file " + first + "\n",
		"==> Testing file " + second + "\n",
		"==> Test results\n2 passed\n",
	} {
		if !strings.Contains(output, expected) {
			t.Errorf("expected %q in output, got %q", expected, output)
		}
	}
	// Initial status plus two status assertions in each feature.
	if statusCalls != 5 {
		t.Errorf("got %d status calls, want 5", statusCalls)
	}
}

func TestTestCommandLoadsFeatureFilesFromSpecification(t *testing.T) {
	feature := writeCommandFeature(t, "from-spec.feature", passingFeature)
	specificationCalls := 0
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		switch r.URL.Path {
		case "/api/workflows/analysis.1/status":
			serveTestStatus(w, "finished")
		case "/api/workflows/analysis.1/specification":
			specificationCalls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(
				w,
				`{"parameters":{},"specification":{"tests":{"files":[%q]}}}`,
				feature,
			)
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
	})

	output, err := ExecuteCommand(
		NewRootCmd(),
		"test",
		"-t", "1234",
		"-w", "analysis.1",
	)
	if err != nil {
		t.Fatalf("test command failed: %v", err)
	}
	if specificationCalls != 1 {
		t.Errorf("got %d specification calls, want 1", specificationCalls)
	}
	if !strings.Contains(output, "==> Testing file "+feature+"\n") {
		t.Errorf("feature from specification missing in output: %q", output)
	}
}

func TestTestCommandRequiresFinishedWorkflow(t *testing.T) {
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		serveTestStatus(w, "running")
	})

	_, errOutput, err := executeCommandStreams(
		NewRootCmd(),
		"test",
		"-t", "1234",
		"-w", "analysis.1",
		"-n", "unused.feature",
	)
	want := "Error: ``analysis.1`` is running. It must be finished to run tests.\n"
	if !errors.Is(err, config.ErrEmpty) || errOutput != want {
		t.Fatalf(
			"expected unfinished-workflow error, got %v, %q",
			err,
			errOutput,
		)
	}
}

func TestTestCommandReportsUnknownWorkflow(t *testing.T) {
	tests := map[string]struct {
		status    int
		message   string
		plainText bool
		errOutput string
		err       string
	}{
		"not found": {
			status:    http.StatusNotFound,
			message:   "Workflow analysis.1 does not exist.",
			errOutput: "Error: Could not find workflow ``analysis.1``.\n",
			err:       config.ErrEmpty.Error(),
		},
		"missing role": {
			status:  http.StatusForbidden,
			message: "User does not have the required 'reana' role.",
			err:     "User does not have the required 'reana' role.",
		},
		"bad request": {
			status:  http.StatusBadRequest,
			message: "Malformed request.",
			err:     "Malformed request.",
		},
		"not found from a proxy": {
			status:    http.StatusNotFound,
			message:   "route unavailable",
			plainText: true,
			errOutput: "Error: Could not find workflow ``analysis.1``.\n",
			err:       config.ErrEmpty.Error(),
		},
		"forbidden by a proxy": {
			status:    http.StatusForbidden,
			message:   "access denied",
			plainText: true,
			err:       "403 Forbidden: access denied",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configureTestServer(
				t,
				func(w http.ResponseWriter, r *http.Request) {
					requireTestToken(t, r)
					if test.plainText {
						w.Header().Set("Content-Type", "text/plain")
						w.WriteHeader(test.status)
						_, _ = fmt.Fprint(w, test.message)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(test.status)
					_, _ = fmt.Fprintf(w, `{"message":%q}`, test.message)
				},
			)

			_, errOutput, err := executeCommandStreams(
				NewRootCmd(),
				"test",
				"-t",
				"1234",
				"-w",
				"analysis.1",
				"-n",
				"unused.feature",
			)
			if err == nil || err.Error() != test.err ||
				errOutput != test.errOutput {
				t.Fatalf(
					"expected error %q and output %q, got %v, %q",
					test.err,
					test.errOutput,
					err,
					errOutput,
				)
			}
		})
	}
}

func TestTestCommandFailsWhenScenarioFails(t *testing.T) {
	feature := writeCommandFeature(t, "failure.feature", `Feature: command
Scenario: workflow failed
  When the workflow is finished
  Then the engine logs should contain "missing text"
`)
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		switch r.URL.Path {
		case "/api/workflows/analysis.1/status":
			serveTestStatus(w, "finished")
		case "/api/workflows/analysis.1/logs":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(
				`{"workflow_id":"workflow-uuid","logs":{"workflow_logs":"present","job_logs":[],"service_logs":{},"engine_specific":null}}`,
			))
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
	})

	output, errOutput, err := executeCommandStreams(
		NewRootCmd(),
		"test",
		"-t", "1234",
		"-w", "analysis.1",
		"-n", feature,
	)
	if !errors.Is(err, config.ErrEmpty) {
		t.Fatalf("expected silent failure exit, got %v", err)
	}
	// A failed scenario is a result, so it stays on standard output.
	wantOutput := `Scenario "workflow failed" failed.
  Step: the engine logs should contain "missing text"
  Reason: The engine logs do not contain "missing text".
1 failed
`
	if output != wantOutput {
		t.Errorf("got stdout %q, want %q", output, wantOutput)
	}
	wantErrOutput := "==> Testing file " + feature + "\n" +
		"==> Test results\n" +
		`Error: Scenario "workflow failed" in ` + feature + " failed.\n"
	if errOutput != wantErrOutput {
		t.Errorf("got stderr %q, want %q", errOutput, wantErrOutput)
	}
}

func TestTestCommandReportsSkippedScenarios(t *testing.T) {
	feature := writeCommandFeature(t, "skipped.feature", passingFeature+`
Scenario: workflow failed
  When the workflow is failed
  Then the workflow status should be failed
`)
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		serveTestStatus(w, "finished")
	})

	output, _, err := executeCommandStreams(
		NewRootCmd(), "test", "-t", "1234", "-w", "analysis.1", "-n", feature,
	)
	if err != nil {
		t.Fatalf("test command failed: %v", err)
	}
	want := "Scenario \"workflow passed\" passed.\n" +
		"Scenario \"workflow failed\" skipped.\n" +
		"1 passed, 1 skipped\n"
	if output != want {
		t.Errorf("got stdout %q, want %q", output, want)
	}
}

func TestTestCommandReportsFailedScenariosBeforeTestFileError(t *testing.T) {
	failing := writeCommandFeature(t, "failure.feature", `Feature: command
Scenario: workflow failed
  When the workflow is finished
  Then the engine logs should contain "missing text"
`)
	undefined := writeCommandFeature(t, "undefined.feature", `Feature: command
Scenario: workflow undefined
  When the workflow is finished
  Then the workflow should dance
`)
	unreadable := t.TempDir()
	notUTF8 := writeCommandFeature(t, "latin1.feature", "Feature: caf\xe9\n")
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		switch r.URL.Path {
		case "/api/workflows/analysis.1/status":
			serveTestStatus(w, "finished")
		case "/api/workflows/analysis.1/logs":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(
				`{"workflow_id":"workflow-uuid","logs":{"workflow_logs":"present","job_logs":[],"service_logs":{},"engine_specific":null}}`,
			))
		}
	})

	for name, test := range map[string]struct {
		testFile string
		message  string
	}{
		"missing":    {"missing.feature", "Test file missing.feature not found.\n"},
		"unreadable": {unreadable, "Test file " + unreadable + " cannot be read.\n"},
		"not UTF-8":  {notUTF8, "Test file " + notUTF8 + " cannot be read.\n"},
		"undefined step": {
			undefined,
			"Error parsing feature file " + undefined +
				": no step definition found for step: the workflow should dance\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, errOutput, err := executeCommandStreams(
				NewRootCmd(), "test", "-t", "1234", "-w", "analysis.1",
				"-n", failing, "-n", test.testFile,
			)
			if !errors.Is(err, config.ErrEmpty) {
				t.Fatalf("expected silent failure exit, got %v", err)
			}
			want := `Error: Scenario "workflow failed" in ` + failing + " failed.\n" +
				"Error: " + test.message
			if !strings.HasSuffix(errOutput, want) {
				t.Errorf(
					"got stderr %q, want it to end with %q",
					errOutput,
					want,
				)
			}
		})
	}
}

func TestTestCommandReportsMissingFeatureFile(t *testing.T) {
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		serveTestStatus(w, "finished")
	})

	_, errOutput, err := executeCommandStreams(
		NewRootCmd(),
		"test",
		"-t", "1234",
		"-w", "analysis.1",
		"-n", "missing.feature",
	)
	if !errors.Is(err, config.ErrEmpty) ||
		!strings.HasSuffix(
			errOutput,
			"Error: Test file missing.feature not found.\n",
		) {
		t.Fatalf(
			"expected feature-file-not-found error, got %v, %q",
			err,
			errOutput,
		)
	}
}

func TestTestCommandRequiresFeatureFiles(t *testing.T) {
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		switch r.URL.Path {
		case "/api/workflows/analysis.1/status":
			serveTestStatus(w, "finished")
		case "/api/workflows/analysis.1/specification":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"parameters":{},"specification":{}}`))
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
	})

	_, errOutput, err := executeCommandStreams(
		NewRootCmd(),
		"test",
		"-t", "1234",
		"-w", "analysis.1",
	)
	want := "Error: No test files specified in reana.yaml and no -n option provided.\n"
	if !errors.Is(err, config.ErrEmpty) || errOutput != want {
		t.Fatalf(
			"expected missing-test-files error, got %v, %q",
			err,
			errOutput,
		)
	}
}

func TestTestCommandAcceptsEmptyListOfTestFiles(t *testing.T) {
	configureTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requireTestToken(t, r)
		switch r.URL.Path {
		case "/api/workflows/analysis.1/status":
			serveTestStatus(w, "finished")
		case "/api/workflows/analysis.1/specification":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(
				`{"parameters":{},"specification":{"tests":{"files":[]}}}`,
			))
		}
	})

	output, errOutput, err := executeCommandStreams(
		NewRootCmd(), "test", "-t", "1234", "-w", "analysis.1",
	)
	if err != nil || output != "0 passed\n" ||
		errOutput != "==> Test results\n" {
		t.Fatalf(
			"expected an empty report, got %v, %q, %q",
			err,
			output,
			errOutput,
		)
	}
}

func TestTestCommandReportsFailedScenariosBeforeLoginFailure(t *testing.T) {
	failing := writeCommandFeature(t, "failure.feature", `Feature: command
Scenario: workflow failed
  When the workflow is finished
  Then the workflow status should be failed
`)
	second := writeCommandFeature(t, "second.feature", passingFeature)
	// The initial check and the first file pass, then the login is lost.
	server := newLostLoginServer(t, 3)
	server.change = func() { server.failRefreshes = true }

	_, errOutput, err := executeCommandStreams(
		NewRootCmd(), "test", "-w", "analysis.1", "-n", failing, "-n", second,
	)
	if !auth.IsAuthenticationError(err) {
		t.Fatalf("expected the login error to be returned, got %v", err)
	}
	want := `Error: Scenario "workflow failed" in ` + failing + " failed.\n"
	if !strings.HasSuffix(errOutput, want) {
		t.Errorf("got stderr %q, want it to end with %q", errOutput, want)
	}
}
