/*
This file is part of REANA.
Copyright (C) 2022, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package workflows

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/pkg/auth"

	httptransport "github.com/go-openapi/runtime/client"
	"github.com/spf13/viper"
)

func useWorkflowServer(t *testing.T, handler http.Handler) {
	t.Helper()
	startWorkflowServer(t, httptest.NewUnstartedServer(handler))
}

func startWorkflowServer(t *testing.T, server *httptest.Server) {
	t.Helper()
	t.Setenv("REANA_CLIENT_CONFIG", t.TempDir()+"/client.json")
	t.Setenv("REANA_SERVER_TLS_VERIFY", "")
	t.Setenv("REANA_SERVER_URL", "")
	server.StartTLS()
	viper.Set("server-url", server.URL)
	store, err := auth.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	verify := false
	if _, err := store.Put(server.URL, auth.Credentials{TLS: &auth.TLSSettings{Verify: &verify}}, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		viper.Reset()
		server.Close()
	})
}

func TestWorkflowOperations(t *testing.T) {
	dir := t.TempDir()
	localFile := filepath.Join(dir, "local.txt")
	if err := os.WriteFile(localFile, []byte("file contents"), 0o600); err != nil {
		t.Fatal(err)
	}

	var requests []string
	useWorkflowServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests = append(requests, r.Method+" "+r.URL.Path)
			if got := r.Header.Get("Authorization"); got != "Bearer token" {
				t.Errorf("expected bearer token, got %q", got)
			}
			if r.URL.Query().Has("access_token") {
				t.Errorf("access token leaked into query: %s", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodPut &&
				strings.HasSuffix(r.URL.Path, "/status"):
				if got := r.URL.Query().Get("status"); got != "deleted" {
					t.Errorf("expected deleted status, got %q", got)
				}
				var body map[string]bool
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if !body["workspace"] || !body["all_runs"] {
					t.Errorf("unexpected status body %#v", body)
				}
				_, _ = w.Write([]byte(`{"message":"updated"}`))
			case r.Method == http.MethodGet &&
				strings.HasSuffix(r.URL.Path, "/status"):
				_, _ = w.Write([]byte(`{"name":"analysis","status":"running"}`))
			case strings.HasSuffix(r.URL.Path, "/specification"):
				_, _ = w.Write([]byte(`{"parameters":{"events":10}}`))
			case r.Method == http.MethodPost &&
				strings.HasSuffix(r.URL.Path, "/workspace"):
				assertUploadedFile(
					t,
					r,
					"canonical/reana.yaml",
					"file contents",
				)
				_, _ = w.Write([]byte(`{"message":"uploaded"}`))
			case r.Method == http.MethodGet &&
				strings.Contains(r.URL.Path, "/workspace/"):
				w.Header().Set(
					"Content-Disposition",
					`attachment; filename="results.zip"`,
				)
				w.Header().Set("Content-Type", "application/zip")
				_, _ = w.Write([]byte("zip contents"))
			default:
				http.NotFound(w, r)
			}
		}),
	)

	if err := UpdateStatus("token", "analysis", "deleted", true, true); err != nil {
		t.Fatal(err)
	}
	status, err := GetStatus("token", "analysis")
	if err != nil {
		t.Fatal(err)
	}
	if status.Name != "analysis" || status.Status != "running" {
		t.Errorf("unexpected status payload %#v", status)
	}
	specification, err := GetWorkflowSpecification("token", "analysis")
	if err != nil {
		t.Fatal(err)
	}
	parameters, ok := specification.Parameters.(map[string]interface{})
	if !ok || fmt.Sprint(parameters["events"]) != "10" {
		t.Errorf("unexpected specification payload %#v", specification)
	}
	message, err := UploadFileAs(
		"token", "analysis", localFile, "canonical/reana.yaml",
	)
	if err != nil {
		t.Fatal(err)
	}
	if message != "uploaded" {
		t.Errorf("unexpected upload response %q", message)
	}
	name, contents, zipped, err := DownloadFile(
		"token", "analysis", "results/*.txt",
	)
	if err != nil {
		t.Fatal(err)
	}
	if name != "results.zip" || contents.String() != "zip contents" || !zipped {
		t.Errorf(
			"unexpected download name=%q contents=%q zipped=%t",
			name,
			contents.String(),
			zipped,
		)
	}
	if len(requests) != 5 {
		t.Errorf("expected five API requests, got %v", requests)
	}
}

func assertUploadedFile(
	t *testing.T,
	r *http.Request,
	workspaceName, expectedContents string,
) {
	t.Helper()
	if got := r.URL.Query().Get("file_name"); got != workspaceName {
		t.Errorf("expected workspace name %q, got %q", workspaceName, got)
	}
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("unexpected content type %q", r.Header.Get("Content-Type"))
	}
	if r.ContentLength != int64(len(expectedContents)) {
		t.Errorf("unexpected content length %d", r.ContentLength)
	}
	contents, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != expectedContents {
		t.Errorf("unexpected uploaded contents %q", contents)
	}
}

func TestListRunsUsesStoredOIDCToken(t *testing.T) {
	useWorkflowServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); got != "Bearer stored.jwt.token" {
				t.Errorf("Authorization = %q, want stored token", got)
			}
			if r.URL.Query().Has("access_token") {
				t.Errorf("access token leaked into query: %s", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
                "items":[{"name":"analysis.1","status":"finished"}],
                "total":1
            }`))
		}),
	)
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

	runs, total, err := ListRuns("", "analysis", []string{"finished"}, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(runs) != 1 || runs[0].Name != "analysis.1" {
		t.Errorf("unexpected runs: %+v, total %d", runs, total)
	}
}

func TestUploadFileUsesLocalName(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("input.txt", []byte("input"), 0o600); err != nil {
		t.Fatal(err)
	}
	useWorkflowServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			wantAgent := "reana-client-go/" + strings.TrimPrefix(
				auth.ClientVersion,
				"v",
			)
			if got := r.UserAgent(); got != wantAgent {
				t.Errorf("upload User-Agent = %q, want %q", got, wantAgent)
			}
			assertUploadedFile(t, r, "input.txt", "input")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"message":"uploaded"}`))
		}),
	)

	if _, err := UploadFile("token", "analysis", "input.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestUploadFileUsesStoredOIDCToken(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("input.txt", []byte("input"), 0o600); err != nil {
		t.Fatal(err)
	}
	useWorkflowServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); got != "Bearer stored.jwt.token" {
				t.Errorf("Authorization = %q, want stored token", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"message":"uploaded"}`))
		}),
	)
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

	if _, err := UploadFile("", "analysis", "input.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestUploadEmptyFileHasKnownZeroLength(t *testing.T) {
	localFile := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(localFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength != 0 {
				t.Errorf(
					"expected zero content length, got %d",
					r.ContentLength,
				)
			}
			if len(r.TransferEncoding) != 0 {
				t.Errorf(
					"empty upload used transfer encoding %v",
					r.TransferEncoding,
				)
			}
			contents, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			if len(contents) != 0 {
				t.Errorf("expected an empty body, got %q", contents)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"message":"uploaded"}`))
		}),
	)
	defer server.Close()
	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := uploadFileAs(
		server.Client(), serverURL, "token", "analysis", localFile, "empty",
	); err != nil {
		t.Fatal(err)
	}
}

func TestUploadWorkflowNameIsEscapedOnce(t *testing.T) {
	tests := []struct {
		workflow    string
		escapedPath string
	}{
		{"analysis space", "/api/workflows/analysis%20space/workspace"},
		{"analysis#fragment", "/api/workflows/analysis%23fragment/workspace"},
		{"analysis?query", "/api/workflows/analysis%3Fquery/workspace"},
		{"analysis%percent", "/api/workflows/analysis%25percent/workspace"},
		{
			"../../etc/passwd",
			"/api/workflows/..%2F..%2Fetc%2Fpasswd/workspace",
		},
	}
	for _, test := range tests {
		t.Run(test.workflow, func(t *testing.T) {
			localFile := filepath.Join(t.TempDir(), "input")
			if err := os.WriteFile(localFile, []byte("input"), 0o600); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if got := r.URL.EscapedPath(); got != test.escapedPath {
						t.Errorf(
							"expected escaped path %q, got %q",
							test.escapedPath,
							got,
						)
					}
					assertUploadedFile(t, r, "input.txt", "input")
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"message":"uploaded"}`))
				}),
			)
			defer server.Close()
			serverURL, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := uploadFileAs(
				server.Client(), serverURL, "token", test.workflow, localFile, "input.txt",
			); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDownloadFileDefaultsFilename(t *testing.T) {
	useWorkflowServer(
		t,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", "attachment")
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("result"))
		}),
	)

	name, contents, zipped, err := DownloadFile(
		"token", "analysis", "result.txt",
	)
	if err != nil {
		t.Fatal(err)
	}
	if name != "downloaded_file" || contents.String() != "result" || zipped {
		t.Errorf(
			"unexpected download name=%q contents=%q zipped=%t",
			name,
			contents.String(),
			zipped,
		)
	}
}

func TestDownloadFileAllowsLargeResponses(t *testing.T) {
	// File downloads are not subject to validation's control-response cap.
	payload := bytes.Repeat([]byte("x"), 16*1024*1024+1)
	for _, testCase := range []struct {
		name          string
		contentLength bool
	}{
		{"known length", true},
		{"chunked", false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			useWorkflowServer(
				t,
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Disposition", "attachment")
					w.Header().Set("Content-Type", "application/octet-stream")
					if testCase.contentLength {
						w.Header().Set(
							"Content-Length",
							strconv.Itoa(len(payload)),
						)
					} else {
						w.WriteHeader(http.StatusOK)
						w.(http.Flusher).Flush()
					}
					_, _ = w.Write(payload)
				}),
			)

			_, contents, _, err := DownloadFile(
				"token", "analysis", "large-result.bin",
			)
			if err != nil {
				t.Fatal(err)
			}
			if contents.Len() != len(payload) {
				t.Fatalf(
					"expected %d downloaded bytes, got %d",
					len(payload),
					contents.Len(),
				)
			}
		})
	}
}

func TestDownloadFileOutlastsDefaultRequestTimeout(t *testing.T) {
	// The generated parameters copy go-openapi's default request timeout,
	// so lowering it keeps a download that outlasts it quick to test.
	defaultTimeout := httptransport.DefaultTimeout
	httptransport.DefaultTimeout = 100 * time.Millisecond
	t.Cleanup(func() { httptransport.DefaultTimeout = defaultTimeout })

	for _, testCase := range []struct {
		name          string
		responseDelay time.Duration
		chunkDelay    time.Duration
	}{
		{"slow response", 300 * time.Millisecond, 0},
		{"slow body", 0, 150 * time.Millisecond},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			useWorkflowServer(
				t,
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					time.Sleep(testCase.responseDelay)
					w.Header().Set(
						"Content-Disposition",
						`attachment; filename="result.txt"`,
					)
					w.Header().Set("Content-Type", "application/octet-stream")
					w.WriteHeader(http.StatusOK)
					for _, chunk := range []string{"slow ", "but ", "complete"} {
						_, _ = w.Write([]byte(chunk))
						w.(http.Flusher).Flush()
						time.Sleep(testCase.chunkDelay)
					}
				}),
			)

			_, contents, _, err := DownloadFile(
				"token", "analysis", "result.txt",
			)
			if err != nil {
				t.Fatal(err)
			}
			if contents.String() != "slow but complete" {
				t.Fatalf("unexpected download contents %q", contents.String())
			}
		})
	}
}

func TestWorkflowOperationErrors(t *testing.T) {
	for _, status := range []string{"invalid", "start"} {
		t.Run("invalid status "+status, func(t *testing.T) {
			err := UpdateStatus("token", "workflow", status, false, false)
			want := "invalid value for 'status': '" + status + "'"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("expected invalid status error, got %v", err)
			}
		})
	}

	t.Run("missing upload file", func(t *testing.T) {
		_, err := UploadFile(
			"token",
			"workflow",
			filepath.Join(t.TempDir(), "missing"),
		)
		if err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("expected missing file error, got %v", err)
		}
	})

	t.Run("server responses", func(t *testing.T) {
		useWorkflowServer(
			t,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"server failed"}`))
			}),
		)
		file := filepath.Join(t.TempDir(), "input.txt")
		if err := os.WriteFile(file, []byte("input"), 0o600); err != nil {
			t.Fatal(err)
		}
		checks := []struct {
			name string
			call func() error
		}{
			{"update", func() error {
				return UpdateStatus(
					"token",
					"workflow",
					"deleted",
					false,
					false,
				)
			}},
			{"status", func() error {
				_, err := GetStatus("token", "workflow")
				return err
			}},
			{"specification", func() error {
				_, err := GetWorkflowSpecification("token", "workflow")
				return err
			}},
			{"upload", func() error {
				_, err := UploadFile("token", "workflow", file)
				return err
			}},
			{"download", func() error {
				_, _, _, err := DownloadFile(
					"token", "workflow", "result.txt",
				)
				return err
			}},
		}
		for _, check := range checks {
			t.Run(check.name, func(t *testing.T) {
				if err := check.call(); err == nil {
					t.Errorf("expected %s server error", check.name)
				}
			})
		}
	})

	t.Run("malformed content disposition", func(t *testing.T) {
		useWorkflowServer(
			t,
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Disposition", `"unterminated`)
				_, _ = fmt.Fprint(w, "result")
			}),
		)
		_, _, _, err := DownloadFile("token", "workflow", "result.txt")
		if err == nil {
			t.Fatal("expected malformed Content-Disposition error")
		}
	})
}

// countConnections starts a server that counts its connections, and shares one
// manager between the requests as the commands do.
func countConnections(
	t *testing.T,
	http2 bool,
	handler http.HandlerFunc,
) *atomic.Int32 {
	t.Helper()
	connections := new(atomic.Int32)
	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = http2
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	startWorkflowServer(t, server)
	manager, err := auth.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	client.SetAuthManager(manager)
	t.Cleanup(func() { client.SetAuthManager(nil) })
	return connections
}

func writeInput(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.txt")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRequestsShareConnection(t *testing.T) {
	input := writeInput(t, "input")
	requests := map[string]func() error{
		"upload": func() error {
			_, err := UploadFile("token", "analysis", input)
			return err
		},
		"download": func() error {
			_, _, _, err := DownloadFile("token", "analysis", "output.txt")
			return err
		},
		"status": func() error {
			_, err := GetStatus("token", "analysis")
			return err
		},
	}
	for name, request := range requests {
		for _, http2 := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/http2=%t", name, http2), func(t *testing.T) {
				connections := countConnections(t, http2, func(
					w http.ResponseWriter, r *http.Request,
				) {
					if (r.ProtoMajor == 2) != http2 {
						t.Errorf("protocol = %s", r.Proto)
					}
					if name == "download" {
						w.Header().
							Set("Content-Type", "application/octet-stream")
						w.Header().
							Set("Content-Disposition", "attachment; filename=output.txt")
					} else {
						w.Header().Set("Content-Type", "application/json")
					}
					_, _ = w.Write([]byte(`{"message":"uploaded"}`))
				})
				for range 5 {
					if err := request(); err != nil {
						t.Fatal(err)
					}
				}
				if count := connections.Load(); count != 1 {
					t.Errorf("connections = %d, want 1", count)
				}
			})
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	return function(request)
}

func TestUploadCanBeSentAgain(t *testing.T) {
	var sent []string
	httpClient := &http.Client{Transport: roundTripFunc(func(
		request *http.Request,
	) (*http.Response, error) {
		again, err := request.GetBody()
		if err != nil {
			return nil, err
		}
		for _, body := range []io.Reader{request.Body, again} {
			contents, err := io.ReadAll(body)
			if err != nil {
				return nil, err
			}
			sent = append(sent, string(contents))
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body: io.NopCloser(
				strings.NewReader(`{"message":"uploaded"}`),
			),
		}, nil
	})}
	if _, err := uploadFileAs(
		httpClient,
		&url.URL{Scheme: "https", Host: "reana.example.org"},
		"token", "analysis", writeInput(t, "input"), "input.txt",
	); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []string{"input", "input"}) {
		t.Errorf("sent = %q, want the whole file twice", sent)
	}
}
