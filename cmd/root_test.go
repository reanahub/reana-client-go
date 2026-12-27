/*
This file is part of REANA.
Copyright (C) 2022, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	httptransport "github.com/go-openapi/runtime/client"

	"github.com/reanahub/reana-client-go/pkg/auth"
	"github.com/reanahub/reana-client-go/pkg/datautils"
	"github.com/reanahub/reana-client-go/pkg/errorhandler"
	"github.com/reanahub/reana-client-go/pkg/validator"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	log "github.com/sirupsen/logrus"

	"github.com/spf13/viper"
)

// ExecuteCommand executes a cobra command with the given args.
// Returns the output of the command and any error it may provide.
func ExecuteCommand(
	cmd *cobra.Command,
	args ...string,
) (output string, err error) {
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)

	err = cmd.Execute()

	return buf.String(), errorhandler.HandleApiError(err)
}

// executeCommandStreams runs a command like ExecuteCommand, but returns its
// standard output and standard error separately.
func executeCommandStreams(
	cmd *cobra.Command,
	args ...string,
) (stdout, stderr string, err error) {
	outBuf, errBuf := new(bytes.Buffer), new(bytes.Buffer)
	cmd.SetOut(outBuf)
	cmd.SetErr(errBuf)
	cmd.SetArgs(args)

	err = cmd.Execute()

	return outBuf.String(), errBuf.String(), errorhandler.HandleApiError(err)
}

type TestCmdParams struct {
	cmd             string
	serverResponses map[string]ServerResponse
	args            []string
	expected        []string
	unwanted        []string
	// expectedStdout and expectedStderr must appear in that stream only.
	expectedStdout []string
	expectedStderr []string
	wantError      bool
	// wantErrorIs, if set, must match the returned error with errors.Is.
	wantErrorIs   error
	serverURL     string
	responseDelay time.Duration
}

type ServerResponse struct {
	statusCode              int
	responseFile            string
	responseHeaders         map[string]string
	expectedQueryParams     map[string]string
	additionalResponseFiles []string
}

func TestRootCommandGroups(t *testing.T) {
	output, err := ExecuteCommand(NewRootCmd(), "--help")
	if err != nil {
		t.Fatalf("Got unexpected error '%s'", err.Error())
	}

	managementStart := strings.Index(
		output,
		"Workflow management commands:",
	)
	executionStart := strings.Index(
		output,
		"Workflow execution commands:",
	)
	sharingStart := strings.Index(output, "Workflow sharing commands:")
	if managementStart == -1 || executionStart == -1 || sharingStart == -1 ||
		managementStart >= executionStart || executionStart >= sharingStart {
		t.Fatalf("Expected workflow command groups in output, got '%s'", output)
	}

	managementCommands := output[managementStart:executionStart]
	if !strings.Contains(managementCommands, "\n  create ") {
		t.Errorf(
			"Expected create in workflow management commands, got '%s'",
			managementCommands,
		)
	}

	executionCommands := output[executionStart:sharingStart]
	if strings.Contains(executionCommands, "\n  create ") {
		t.Errorf(
			"Did not expect create in workflow execution commands, got '%s'",
			executionCommands,
		)
	}
}

// getResponseFile returns the response file for the given call number,
// allowing for additional response files to be used for the same endpoint,
// i. e. when the endpoint is called multiple times.
func getResponseFile(callSeqNum int, serverResponse ServerResponse) string {
	if len(serverResponse.additionalResponseFiles) == 0 {
		return serverResponse.responseFile
	}

	if callSeqNum == 0 {
		return serverResponse.responseFile
	}

	if callSeqNum < len(serverResponse.additionalResponseFiles)+1 {
		return serverResponse.additionalResponseFiles[callSeqNum-1]
	}

	return serverResponse.responseFile
}

func testCmdRun(t *testing.T, p TestCmdParams) {
	callSeqNum := 0
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authorization := r.Header.Get("Authorization"); authorization != "Bearer 1234" {
				t.Errorf(
					"Expected Authorization 'Bearer 1234', got '%v'",
					authorization,
				)
			}
			if r.URL.Query().Has("access_token") {
				t.Errorf("Access token leaked into query: %s", r.URL.RawQuery)
			}
			if strings.HasSuffix(r.URL.Path, "/interactive-session-secret") {
				w.Header().Add("Content-Type", "application/json")
				_, _ = w.Write(
					[]byte(
						`{"session_secret":"session-secret","path":"/session"}`,
					),
				)
				return
			}
			time.Sleep(p.responseDelay)
			res, validPath := p.serverResponses[r.URL.Path]
			if validPath {
				for name, expected := range res.expectedQueryParams {
					if got := r.URL.Query().Get(name); got != expected {
						t.Errorf(
							"Expected query parameter '%s' to be '%s', got '%s'",
							name,
							expected,
							got,
						)
					}
				}
				w.Header().Add("Content-Type", "application/json")
				for name, value := range res.responseHeaders {
					w.Header().Add(name, value)
				}
				w.WriteHeader(res.statusCode)

				var body []byte
				responseFile := getResponseFile(callSeqNum, res)
				callSeqNum++
				if responseFile != "" {
					var err error
					body, err = os.ReadFile(
						"../testdata/inputs/" + responseFile,
					)
					if err != nil {
						t.Fatalf("Error while reading response file: %v", err)
					}
				}
				_, err := w.Write(body)
				if err != nil {
					t.Fatalf("Error while writing response body: %v", err)
				}
			} else {
				t.Fatalf("Unexpected request to '%v'", r.URL.Path)
			}
		}),
	)

	savedTestServer(t, server.URL, false)
	viper.Set("server-url", server.URL)
	if p.serverURL != "" {
		viper.Set("server-url", p.serverURL)
	}
	t.Cleanup(func() {
		server.Close()
		viper.Reset()
	})

	rootCmd := NewRootCmd()
	args := append([]string{p.cmd, "-t", "1234"}, p.args...)
	stdout, stderr, err := executeCommandStreams(rootCmd, args...)
	output := stdout + stderr

	if !p.wantError && err != nil {
		t.Fatalf("Got unexpected error '%s'", err.Error())
	}
	if p.wantError && err == nil {
		t.Fatalf("Expected error, instead got '%s'", output)
	}
	if p.wantErrorIs != nil && !errors.Is(err, p.wantErrorIs) {
		t.Errorf("Expected error %v, got %v", p.wantErrorIs, err)
	}

	for _, test := range p.expected {
		if !p.wantError && !strings.Contains(output, test) {
			t.Errorf("Expected '%s' in output, instead got '%s'", test, output)
		}
		if p.wantError && !strings.Contains(err.Error(), test) &&
			!strings.Contains(output, test) {
			t.Errorf(
				"Expected '%s' in error output, instead got '%s'",
				test,
				err.Error(),
			)
		}
	}

	checkStream := func(name, stream, other string, expected []string) {
		for _, test := range expected {
			if !strings.Contains(stream, test) {
				t.Errorf(
					"Expected '%s' in %s, instead got '%s'",
					test,
					name,
					stream,
				)
			}
			if strings.Contains(other, test) {
				t.Errorf(
					"Expected '%s' only in %s, also got '%s'",
					test,
					name,
					other,
				)
			}
		}
	}
	checkStream("stdout", stdout, stderr, p.expectedStdout)
	checkStream("stderr", stderr, stdout, p.expectedStderr)

	for _, forbidden := range p.unwanted {
		if !p.wantError && strings.Contains(output, forbidden) {
			t.Errorf(
				"Expected '%s' not to be in output, instead got '%s'",
				forbidden,
				output,
			)
		}
		if p.wantError && (strings.Contains(err.Error(), forbidden) ||
			strings.Contains(output, forbidden)) {
			t.Errorf(
				"Expected '%s' not to be in error output, instead got '%s'",
				forbidden,
				err.Error(),
			)
		}
	}
}

func TestValidateFlags(t *testing.T) {
	tests := map[string]struct {
		hasToken           bool
		token              string
		hasServerURL       bool
		serverURL          string
		hasWorkflow        bool
		isWorkflowOptional bool
		workflow           string
		wantError          bool
		errorMsg           string
	}{
		"invalid token": {
			hasToken: true, token: "",
			hasServerURL: false, hasWorkflow: false,
			wantError: true, errorMsg: auth.NoServerMessage,
		},
		"invalid server url": {
			hasToken: true, token: "token",
			hasServerURL: true, serverURL: "",
			hasWorkflow: false,
			wantError:   true, errorMsg: auth.NoServerMessage,
		},
		"no workflow": {
			hasToken: true, token: "token",
			hasServerURL: true, serverURL: "https://localhost:8080",
			hasWorkflow: false, wantError: false,
		},
		"invalid mandatory workflow": {
			hasToken: false, hasServerURL: false,
			hasWorkflow: true, isWorkflowOptional: false, workflow: "",
			wantError: true, errorMsg: validator.InvalidWorkflowMsg,
		},
		"optional workflow": {
			hasToken: false, hasServerURL: false,
			hasWorkflow: true, isWorkflowOptional: true,
			workflow: "", wantError: false,
		},
		"valid mandatory workflow": {
			hasToken: false, hasServerURL: false,
			hasWorkflow: true, isWorkflowOptional: false,
			workflow: "workflow", wantError: false,
		},
		"all info": {
			hasToken: true, token: "token",
			hasServerURL: true, serverURL: "https://localhost:8080",
			hasWorkflow: true, isWorkflowOptional: false,
			workflow: "workflow", wantError: false,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv("REANA_CLIENT_CONFIG", t.TempDir()+"/credentials.json")
			t.Setenv("REANA_SERVER_URL", "")
			t.Setenv("REANA_ACCESS_TOKEN", "")
			viper.Reset()
			t.Cleanup(viper.Reset)
			cmd := NewRootCmd()
			f := cmd.Flags()
			if test.hasToken {
				f.String("access-token", test.token, "")
			}
			if test.hasServerURL {
				viper.Set("server-url", test.serverURL)
			}
			if test.hasWorkflow {
				f.String("workflow", test.workflow, "")
				if test.isWorkflowOptional {
					err := f.SetAnnotation(
						"workflow",
						"properties",
						[]string{"optional"},
					)
					if err != nil {
						t.Fatal(err)
					}
				}
			}

			err := validateFlags(cmd)
			if test.wantError {
				if err == nil {
					t.Error("Expected error, instead got nil")
				} else if err.Error() != test.errorMsg {
					t.Errorf("Expected '%s' in error output, instead got '%s'", test.errorMsg, err.Error())
				}
			} else if err != nil {
				t.Errorf("Got unexpected error '%s'", err.Error())
			}
		})
	}
}

func TestSetupViper(t *testing.T) {
	tests := map[string]struct {
		env       string
		viperProp string
		value     string
	}{
		"access token": {
			env:       "REANA_ACCESS_TOKEN",
			viperProp: "access-token",
			value:     "1234",
		},
		"workflow": {
			env:       "REANA_WORKON",
			viperProp: "workflow",
			value:     "workflow",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv(test.env, test.value)
			err := setupViper()
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				viper.Reset()
			})

			viperValue := viper.GetString(test.viperProp)
			if viperValue != test.value {
				t.Errorf(
					"Expected '%s' to be '%s', instead got '%s'",
					test.viperProp,
					test.value,
					viperValue,
				)
			}
		})
	}
}

func TestMalformedEnvironmentAccessTokenIsRejected(t *testing.T) {
	t.Setenv("REANA_ACCESS_TOKEN", "legacy-opaque-token")
	savedTestServer(t, "https://reana.example.org", true)
	viper.Reset()
	t.Cleanup(viper.Reset)

	_, err := ExecuteCommand(NewRootCmd(), "ping")
	if err == nil || !strings.Contains(err.Error(), "must contain a JWT") {
		t.Fatalf("expected JWT migration error, got %v", err)
	}
}

func TestSetupLogger(t *testing.T) {
	tests := map[string]struct {
		level   string
		isValid bool
	}{
		"valid debug": {level: "DEBUG", isValid: true},
		"valid info":  {level: "INFO", isValid: true},
		"invalid":     {level: "QUIET", isValid: false},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := setupLogger(test.level)
			if test.isValid {
				if err != nil {
					t.Errorf("Got unexpected error '%s'", err.Error())
				} else {
					loglevel := log.GetLevel().String()
					if loglevel != strings.ToLower(test.level) {
						t.Errorf("Expected log level '%s', instead got '%s'", test.level, loglevel)
					}
				}
			} else if err == nil {
				t.Error("Expected error, instead got nil")
			}
		})
	}
}

func TestLogMessagesAreLabelled(t *testing.T) {
	oldLevel := log.GetLevel()
	oldOutput := log.StandardLogger().Out
	oldFormatter := log.StandardLogger().Formatter
	t.Cleanup(func() {
		log.SetLevel(oldLevel)
		log.SetOutput(oldOutput)
		log.SetFormatter(oldFormatter)
	})
	if err := setupLogger("INFO"); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	log.SetOutput(&output)

	log.Info("Connecting to server")
	log.Warn("Token expires soon")
	log.Error("Request failed")
	want := "Info: Connecting to server\n" +
		"Warning: Token expires soon\n" +
		"Error: Request failed\n"
	if output.String() != want {
		t.Errorf("got %q, want %q", output.String(), want)
	}

	// With DEBUG, log messages keep their detail.
	if err := setupLogger("DEBUG"); err != nil {
		t.Fatal(err)
	}
	log.SetOutput(&output)
	output.Reset()
	log.Warn("Token expires soon")
	if !strings.Contains(
		output.String(),
		`level=warning msg="Token expires soon"`,
	) {
		t.Errorf("expected a detailed log line, got %q", output.String())
	}
}

func TestLogCmdFlagsRedactsAccessToken(t *testing.T) {
	oldLevel := log.GetLevel()
	oldOutput := log.StandardLogger().Out
	log.SetLevel(log.DebugLevel)
	var output bytes.Buffer
	log.SetOutput(&output)
	t.Cleanup(func() {
		log.SetLevel(oldLevel)
		log.SetOutput(oldOutput)
	})

	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().String("access-token", "", "")
	cmd.Flags().String("workflow", "", "")
	if err := cmd.Flags().Set("access-token", "secret-jwt"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("workflow", "analysis"); err != nil {
		t.Fatal(err)
	}

	logCmdFlags(cmd)
	logged := output.String()
	if strings.Contains(logged, "secret-jwt") {
		t.Fatalf("access token was logged: %s", logged)
	}
	if !strings.Contains(logged, "access-token: [REDACTED]") {
		t.Fatalf("redaction marker missing: %s", logged)
	}
	if !strings.Contains(logged, "workflow: analysis") {
		t.Fatalf("non-sensitive flag missing: %s", logged)
	}
}

func TestValidateFlagsResolvesServerURLFromActiveCredentialStore(t *testing.T) {
	t.Setenv("REANA_CLIENT_CONFIG", t.TempDir()+"/credentials.json")
	t.Setenv("REANA_SERVER_URL", "")
	t.Setenv("REANA_ACCESS_TOKEN", "")
	viper.Reset()
	t.Cleanup(viper.Reset)

	store, err := auth.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put("https://reana.example.org", auth.Credentials{
		AccessToken: "a.b.c",
		AccessTokenExpiresAt: time.Now().
			Add(time.Hour).
			Format(time.RFC3339),
	}, true); err != nil {
		t.Fatal(err)
	}

	cmd := NewRootCmd()
	cmd.Flags().String("access-token", "", "")

	if err := validateFlags(cmd); err != nil {
		t.Fatalf("Got unexpected error '%s'", err.Error())
	}
	if got := viper.GetString("server-url"); got != "https://reana.example.org" {
		t.Fatalf(
			"server-url = %q, want the active credential store server",
			got,
		)
	}
}

func TestBindViperToCmdFlagPropagatesSetError(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	viper.Set("retries", "not-a-number")

	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.Int("retries", 0, "")
	flag := flags.Lookup("retries")

	if err := bindViperToCmdFlag(flag); err == nil {
		t.Fatal(
			"expected an error when the viper value cannot be applied to the flag",
		)
	}
}

func accountToken(subject string) string {
	payload := fmt.Sprintf(`{"iss":"issuer","sub":%q}`, subject)
	return "header." + base64.RawURLEncoding.EncodeToString([]byte(payload)) +
		".signature"
}

func saveAccountLogin(
	t *testing.T,
	serverURL, subject string,
	expiresIn time.Duration,
) {
	t.Helper()
	store, err := auth.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(serverURL, auth.Credentials{
		Issuer:        serverURL,
		ClientID:      "reana-client",
		TokenEndpoint: serverURL + "/token",
		AccessToken:   accountToken(subject),
		AccessTokenExpiresAt: time.Now().
			Add(expiresIn).
			Format(time.RFC3339),
		RefreshToken: subject,
	}, true); err != nil {
		t.Fatal(err)
	}
}

// lostLoginServer answers the requests of all tested commands and calls a
// function after the chosen number of API requests. It issues access tokens
// that expire at once, so that commands check the login before every request.
type lostLoginServer struct {
	*httptest.Server
	tokens          []string
	failRefreshes   bool
	failedRefreshes int
	failRequest     int
	changeAfter     int
	change          func()
}

func newLostLoginServer(t *testing.T, changeAfter int) *lostLoginServer {
	t.Helper()
	server := &lostLoginServer{changeAfter: changeAfter, change: func() {}}
	server.Server = httptest.NewTLSServer(http.HandlerFunc(server.serve))
	t.Cleanup(server.Close)
	t.Cleanup(viper.Reset)
	trustAuthTestServer(t, server.Server)
	savedTestServer(t, server.URL, true)
	t.Setenv("REANA_ACCESS_TOKEN", "")
	saveAccountLogin(t, server.URL, "jane", -time.Hour)
	return server
}

func (server *lostLoginServer) serve(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/token" {
		if server.failRefreshes {
			server.failedRefreshes++
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprint(w, `{"error":"try again later"}`)
			return
		}
		user := r.PostFormValue("refresh_token")
		_, _ = fmt.Fprintf(
			w,
			`{"access_token":%q,"refresh_token":%q,`+
				`"token_type":"Bearer","expires_in":0}`,
			accountToken(user),
			user,
		)
		return
	}
	server.tokens = append(
		server.tokens,
		strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "),
	)
	if len(server.tokens) == server.changeAfter {
		server.change()
	}
	if len(server.tokens) == server.failRequest {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, `{"message":"database is busy"}`)
		return
	}
	serveLostLoginAPI(w, r)
}

func serveLostLoginAPI(w http.ResponseWriter, r *http.Request) {
	const run = `{"id":"id-%[1]s","name":"analysis.%[1]s","user":"user",` +
		`"status":"finished","created":"2026-12-15T10:00:00","progress":{},` +
		`"size":{"raw":0,"human_readable":"0"},` +
		`"session_uri":"/session","session_status":"created"}`
	switch path := r.URL.Path; {
	case path == "/api/workflows":
		_, _ = fmt.Fprintf(
			w,
			`{"items":[`+run+`,`+strings.ReplaceAll(run, "[1]", "[2]")+`,`+
				strings.ReplaceAll(run, "[1]", "[3]")+`],"total":3}`,
			"1", "1.1", "1.2",
		)
	case path == "/api/info":
		_, _ = fmt.Fprint(w, `{}`)
	case strings.HasSuffix(path, "/status"):
		_, _ = fmt.Fprintf(w, run, "1")
	case strings.HasSuffix(path, "/interactive-session-secret"):
		_, _ = fmt.Fprint(w, `{"session_secret":"secret","path":"/session"}`)
	case strings.Contains(path, "/workspace/") && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set(
			"Content-Disposition",
			"attachment; filename="+filepath.Base(path),
		)
		_, _ = fmt.Fprint(w, "data")
	case strings.Contains(path, "/workspace/"):
		_, _ = fmt.Fprintf(
			w,
			`{"deleted":{%q:{"size":1}},"failed":{}}`,
			filepath.Base(path),
		)
	default:
		_, _ = fmt.Fprint(
			w,
			`{"message":"OK","workflow_id":"id-1","workflow_name":"analysis.1"}`,
		)
	}
}

// multiRequestCommands are the commands that make several similar requests,
// together with the number of requests after which the login changes.
func multiRequestCommands(t *testing.T) map[string]struct {
	changeAfter int
	args        []string
} {
	t.Helper()
	directory := t.TempDir()
	var files []string
	for _, name := range []string{"a", "b", "c"} {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	feature := writeCommandFeature(t, "login.feature", passingFeature)
	users := []string{
		"--user", "a@example.org", "--user", "b@example.org",
		"--user", "c@example.org",
	}
	return map[string]struct {
		changeAfter int
		args        []string
	}{
		"upload": {1, append([]string{"upload"}, files...)},
		"download": {
			1,
			[]string{"download", "a", "b", "c", "-o", t.TempDir()},
		},
		"rm":           {1, []string{"rm", "a", "b", "c"}},
		"share-add":    {1, append([]string{"share-add"}, users...)},
		"share-remove": {1, append([]string{"share-remove"}, users...)},
		// The status, the list of runs and the first deletion.
		"delete": {3, []string{"delete", "--include-all-restarts"}},
		"info":   {1, []string{"info"}},
		// The list of runs and the first session.
		"list": {2, []string{"list", "--sessions"}},
		"test": {1, []string{"test", "-n", feature}},
	}
}

func TestCommandStopsWhenItsLoginIsLost(t *testing.T) {
	for name, command := range multiRequestCommands(t) {
		for loss, message := range map[string]string{
			"other account":  "changed to another account",
			"failed refresh": "try again later",
		} {
			t.Run(name+", "+loss, func(t *testing.T) {
				server := newLostLoginServer(t, command.changeAfter)
				server.change = func() {
					if loss == "other account" {
						saveAccountLogin(t, server.URL, "john", time.Hour)
					} else {
						server.failRefreshes = true
					}
				}
				args := command.args
				if name != "list" && name != "info" {
					args = append(args, "-w", "analysis.1")
				}
				output, err := ExecuteCommand(NewRootCmd(), args...)
				if err == nil {
					t.Fatalf("expected an error, got output %q", output)
				}
				shown := output + err.Error()
				if strings.Count(shown, message) != 1 {
					t.Errorf("expected one %q in %q", message, shown)
				}
				if len(server.tokens) != command.changeAfter {
					t.Errorf("got %d API requests", len(server.tokens))
				}
				for _, token := range server.tokens {
					if token != accountToken("jane") {
						t.Errorf("request with unexpected token %q", token)
					}
				}
				if server.failedRefreshes > 1 {
					t.Errorf("got %d failed refreshes", server.failedRefreshes)
				}
			})
		}
	}
}

func TestExplicitTokenDoesNotDependOnSavedLogin(t *testing.T) {
	explicitToken := accountToken("robot")
	command := multiRequestCommands(t)["upload"]
	server := newLostLoginServer(t, command.changeAfter)
	server.change = func() {
		saveAccountLogin(t, server.URL, "john", -time.Hour)
	}
	args := append(command.args, "-w", "analysis.1", "-t", explicitToken)
	if output, err := ExecuteCommand(NewRootCmd(), args...); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if len(server.tokens) != 3 {
		t.Errorf("got %d API requests", len(server.tokens))
	}
	for _, token := range server.tokens {
		if token != explicitToken {
			t.Errorf("request with unexpected token %q", token)
		}
	}
}

func TestCommandsOutlastDefaultRequestTimeout(t *testing.T) {
	defaultTimeout := httptransport.DefaultTimeout
	httptransport.DefaultTimeout = 50 * time.Millisecond
	t.Cleanup(func() { httptransport.DefaultTimeout = defaultTimeout })

	workflowName := "my_workflow"
	tests := map[string]TestCmdParams{
		"ping": {
			cmd: "ping",
			serverResponses: map[string]ServerResponse{
				pingServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "ping.json",
				},
			},
		},
		"list": {
			cmd: "list",
			serverResponses: map[string]ServerResponse{
				listServerPath: {
					statusCode:   http.StatusOK,
					responseFile: "list.json",
				},
			},
		},
		"ls": {
			cmd: "ls",
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(lsPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "ls_complete.json",
				},
			},
			args: []string{"-w", workflowName},
		},
		"status": {
			cmd: "status",
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(statusPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "status_finished.json",
				},
			},
			args: []string{"-w", workflowName},
		},
		"du": {
			cmd: "du",
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(duPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "du_regular_files.json",
				},
			},
			args: []string{"-w", workflowName},
		},
		"start": {
			cmd: "start",
			serverResponses: map[string]ServerResponse{
				fmt.Sprintf(startPathTemplate, workflowName): {
					statusCode:   http.StatusOK,
					responseFile: "start_success.json",
				},
			},
			args:     []string{"-w", workflowName},
			expected: []string{workflowName + " is running"},
		},
	}

	for name, params := range tests {
		t.Run(name, func(t *testing.T) {
			params.responseDelay = 200 * time.Millisecond
			testCmdRun(t, params)
		})
	}
}

func TestExitCodeTellsUsageErrorsApart(t *testing.T) {
	t.Setenv("REANA_CLIENT_CONFIG", t.TempDir()+"/credentials.json")
	t.Setenv("REANA_SERVER_URL", "")
	t.Setenv("REANA_ACCESS_TOKEN", "")
	t.Setenv("REANA_WORKON", "")
	viper.Reset()
	t.Cleanup(viper.Reset)
	store, err := auth.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	// A saved login lets the commands get past the login lookup without
	// contacting a server; every case below fails before any request.
	if _, err := store.Put("https://reana.example.org", auth.Credentials{
		AccessToken:          "a.b.c",
		AccessTokenExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339),
	}, true); err != nil {
		t.Fatal(err)
	}

	tests := map[int][][]string{
		2: {
			{"foo"},
			{"list", "--nonexistent"},
			{"status", "-w", "x", "extra"},
			{"start", "-w", "x", "-p", "novalue"},
			{"list", "--loglevel", "BOGUS"},
			{"delete", "-w", "x", "--include-workspace=false"},
			{"secrets-add"},
			{"secrets-add", "--file", "/nonexistent/secret"},
			{"share-add", "-w", "x"},
			{
				"share-add",
				"-w",
				"x",
				"--user",
				"a@b.c",
				"--valid-until",
				"2099",
			},
			{"share-remove", "-w", "x"},
			{"quota-show"},
			{"quota-show", "--resource", "cpu", "--report", "bogus"},
			{"open", "-w", "x", "bogus"},
			{"restart", "-w", "x", "--file", "/nonexistent/reana.yaml"},
			{"create", "-f", "/nonexistent/reana.yaml"},
			{"run", "-f", "/nonexistent/reana.yaml"},
			{"validate", "-f", "/nonexistent/reana.yaml"},
			{"upload", "-w", "x", "/nonexistent/input.txt"},
			{"login", "--server", "a.example", "--server-url", "b.example"},
			{"login", "--tls-verify", "--no-tls-verify"},
			{"login", "--headless", "--callback-port", "0"},
			{"login", "--callback-port", "65536"},
			{"server-add", "a.example", "--tls-verify", "--no-tls-verify"},
			{"ls", "-w", "x", "--json", "--url"},
			{"logs", "-w", "x", "--json", "--follow"},
			{"logs", "-w", "x", "--follow", "--page", "1"},
			{"logs", "-w", "x", "--follow", "--size", "5"},
			{"list", "--shared-by", "a@b.c", "--shared-with", "d@e.f"},
			{"validate", "--pull"},
			{"secrets-add", "--env", "NOVALUE"},
			{"list", "--profile", "bogus"},
		},
		1: {
			{"status"},
		},
	}
	for want, cases := range tests {
		for _, args := range cases {
			viper.Reset()
			root := NewRootCmd()
			root.SetOut(new(bytes.Buffer))
			root.SetErr(new(bytes.Buffer))
			root.SetArgs(args)
			executed, err := root.ExecuteC()
			if err == nil {
				t.Errorf("%v: expected an error", args)
				continue
			}
			if got := ExitCode(root, executed, err); got != want {
				t.Errorf("%v: exit code %d, want %d (%v)", args, got, want, err)
			}
		}
	}
}

func TestCommandsShowMessagesOfNewerServers(t *testing.T) {
	const message = "This server needs reana-client-go 1.7 or newer for this command."
	replies := map[string]struct {
		contentType, body, expected string
	}{
		"json": {
			"application/json",
			`{"message":"` + message + `"}`,
			message,
		},
		"problem-json": {
			"application/problem+json",
			`{"message":"` + message + `"}`,
			message,
		},
		"html": {
			"text/html",
			"<html><body><h1>Upgrade</h1><p>" + message + "</p></body></html>",
			"426 Upgrade Required: Upgrade " + message,
		},
	}
	commands := map[string][]string{
		"ping":           {"ping"},
		"info":           {"info"},
		"list":           {"list"},
		"create":         {"create", "-f", "reana.yaml"},
		"validate":       {"validate", "-f", "reana.yaml"},
		"status":         {"status", "-w", "wf"},
		"upload":         {"upload", "-w", "wf", "input.txt"},
		"download":       {"download", "-w", "wf", "input.txt"},
		"ls":             {"ls", "-w", "wf"},
		"quota-show":     {"quota-show", "--resource", "disk"},
		"secrets-list":   {"secrets-list"},
		"secrets-delete": {"secrets-delete", "SECRET"},
	}

	for replyName, reply := range replies {
		for name, args := range commands {
			t.Run(replyName+"/"+name, func(t *testing.T) {
				t.Chdir(t.TempDir())
				writeFile(t, "reana.yaml", "workflow:\n  type: serial\n")
				writeFile(t, "input.txt", "input")
				// A newer server answers with a status that the client's
				// OpenAPI specification does not declare.
				server := httptest.NewTLSServer(withPingFunc(
					func(w http.ResponseWriter, r *http.Request) {
						w.Header().Set("Content-Type", reply.contentType)
						w.WriteHeader(http.StatusUpgradeRequired)
						_, _ = w.Write([]byte(reply.body))
					},
				))
				t.Cleanup(server.Close)
				savedTestServer(t, server.URL, false)
				viper.Set("server-url", server.URL)
				t.Cleanup(viper.Reset)

				out, err := ExecuteCommand(
					NewRootCmd(), append(args, "-t", "1234")...,
				)
				if err == nil {
					t.Fatal("expected the command to fail")
				}
				// Commands handling several files report each failure in
				// their output.
				if !strings.Contains(out+err.Error(), reply.expected) {
					t.Errorf(
						"expected %q, got %q and error %q",
						reply.expected, out, err,
					)
				}
			})
		}
	}
}

func TestSecretsDeleteNamesOnlyListedSecrets(t *testing.T) {
	for body, expected := range map[string]string{
		`["SECRET"]`:          "secrets SECRET do not exist",
		`[{"name":"SECRET"}]`: `404 Not Found: [{"name":"SECRET"}]`,
		`[null]`:              "404 Not Found: [null]",
		`[]`:                  "404 Not Found: []",
		`{"message":"Gone"}`:  "Gone",
	} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewTLSServer(withPingFunc(
				func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(body))
				},
			))
			t.Cleanup(server.Close)
			savedTestServer(t, server.URL, false)
			viper.Set("server-url", server.URL)
			t.Cleanup(viper.Reset)

			_, err := ExecuteCommand(
				NewRootCmd(), "secrets-delete", "SECRET", "-t", "1234",
			)
			if err == nil || !strings.Contains(err.Error(), expected) {
				t.Errorf("expected %q, got %v", expected, err)
			}
		})
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// runCommandWithReplies runs a command against a test server that replies to
// each path with a file of testdata/inputs, and returns its standard output.
func runCommandWithReplies(
	t *testing.T,
	replies map[string]string,
	args ...string,
) string {
	t.Helper()
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			file, ok := replies[r.URL.Path]
			if !ok {
				t.Errorf("Unexpected request to '%v'", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
				return
			}
			body, err := os.ReadFile("../testdata/inputs/" + file)
			if err != nil {
				t.Errorf("Error while reading response file: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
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
		append(args, "-t", "1234")...,
	)
	if err != nil {
		t.Fatalf("Got unexpected error '%v', standard error:\n%s", err, stderr)
	}
	return stdout
}

// decodeJSONText decodes JSON text and keeps its numbers as written.
func decodeJSONText(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := datautils.DecodeJSON([]byte(text), &value); err != nil {
		t.Fatalf("Could not decode JSON %q: %v", text, err)
	}
	return value
}
