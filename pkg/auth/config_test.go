/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package auth

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reanahub/reana-client-go/pkg/config"

	log "github.com/sirupsen/logrus"
)

func captureTLSWarning(t *testing.T) *bytes.Buffer {
	t.Helper()
	output := &bytes.Buffer{}
	logger := log.StandardLogger()
	previousOutput := logger.Out
	logger.SetOutput(output)
	t.Cleanup(func() { logger.SetOutput(previousOutput) })
	return output
}

// Commands do not warn about verification that the user disabled at login.
func TestNewHTTPClientDoesNotWarnWhenVerificationDisabled(t *testing.T) {
	output := captureTLSWarning(t)
	savedTestServer(t, "https://reana.example.org", false)
	t.Setenv(caCertsEnv, "")

	if _, err := NewHTTPClient("https://reana.example.org"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewHTTPClient("https://reana.example.org"); err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	client, err := manager.NewHTTPClient("https://reana.example.org")
	if err != nil {
		t.Fatal(err)
	}
	client.CloseIdleConnections()
	if output.Len() != 0 {
		t.Fatalf("disabled verification warned: %q", output.String())
	}
}

func TestNewHTTPClientRejectsRetiredTLSVariable(t *testing.T) {
	output := captureTLSWarning(t)
	t.Setenv(tlsVerifyEnv, "banana")
	t.Setenv(caCertsEnv, "")

	_, err := NewHTTPClient("https://reana.example.org")
	if err == nil ||
		!strings.Contains(err.Error(), "no longer client inputs") ||
		!strings.Contains(err.Error(), tlsVerifyEnv) {
		t.Fatalf("expected invalid %s error, got %v", tlsVerifyEnv, err)
	}
	if output.Len() != 0 {
		t.Fatalf("invalid setting warned: %q", output.String())
	}
}

func TestDefaultConfigPathErrorsWhenHomeIsUnset(t *testing.T) {
	t.Setenv("HOME", "")
	if _, err := defaultConfigPath(); err == nil {
		t.Fatal("expected an error when the home directory cannot be resolved")
	}
}

func TestConfigPathReturnsAbsolutePathFromEnv(t *testing.T) {
	t.Setenv(configPathEnv, "relative/credentials.json")
	got, err := ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("relative/credentials.json")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("ConfigPath() = %q, want %q", got, want)
	}
}

func TestConfigPathExpandsTildePrefix(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(
		configPathEnv,
		"~"+string(filepath.Separator)+"custom"+string(
			filepath.Separator,
		)+"credentials.json",
	)
	got, err := ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "custom", "credentials.json")
	if got != want {
		t.Fatalf("ConfigPath() = %q, want %q", got, want)
	}
}

func TestConfigPathTildeExpansionErrorsWhenHomeIsUnset(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv(
		configPathEnv,
		"~"+string(filepath.Separator)+"credentials.json",
	)
	if _, err := ConfigPath(); err == nil {
		t.Fatal("expected an error when the home directory cannot be resolved")
	}
}

func TestNewHTTPClientKeepsVerificationAndCABundlePrecedenceSilent(
	t *testing.T,
) {
	output := captureTLSWarning(t)
	savedTestServer(t, "https://reana.example.org", true)
	if _, err := NewHTTPClient("https://reana.example.org"); err != nil {
		t.Fatal(err)
	}
	if output.Len() != 0 {
		t.Fatalf("enabled verification warned: %q", output.String())
	}

	savedTestServer(t, "https://reana.example.org", false)
	caPath := t.TempDir() + "/invalid-ca.pem"
	if err := os.WriteFile(caPath, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(caCertsEnv, caPath)
	if _, err := NewHTTPClient("https://reana.example.org"); err == nil {
		t.Fatal("invalid CA bundle unexpectedly accepted")
	}
	if output.Len() != 0 {
		t.Fatalf("CA precedence emitted insecure warning: %q", output.String())
	}
}

func TestManagerSharesAPIConnections(t *testing.T) {
	savedTestServer(t, "https://reana.example.org", true)
	t.Setenv(caCertsEnv, "")
	manager, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	shared := func(client *http.Client, err error) *apiTransport {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		// Callers change their client, which must not affect the others.
		defer func() { client.Transport = nil }()
		return client.Transport.(*apiTransport)
	}

	first := shared(manager.NewHTTPClient("https://reana.example.org"))
	if shared(manager.NewHTTPClient("https://reana.example.org")) != first {
		t.Error("clients of the same server do not share connections")
	}
	if shared(manager.NewHTTPClient("https://other.example.org")) == first {
		t.Error("clients of different servers share connections")
	}
	// Commands that follow a workflow use a new connection for every check.
	interval := time.Duration(config.CheckInterval) * time.Second
	if idle := first.current.IdleConnTimeout; idle <= 0 || idle >= interval {
		t.Errorf("idle timeout = %s, want less than %s", idle, interval)
	}
}

// startAPIServer returns a client for the server and the number of connections
// that the server received.
func startAPIServer(
	t *testing.T,
	server *httptest.Server,
) (*http.Client, *atomic.Int32) {
	t.Helper()
	connections := new(atomic.Int32)
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	savedTestServer(t, server.URL, false)
	manager, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	client, err := manager.NewHTTPClient(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client, connections
}

func TestAPIClientClosesIdleConnections(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(
		w http.ResponseWriter, _ *http.Request,
	) {
		_, _ = w.Write([]byte("response"))
	}))
	client, connections := startAPIServer(t, server)
	for want := int32(1); want <= 2; want++ {
		response, err := client.Get(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if count := connections.Load(); count != want {
			t.Errorf("connections = %d, want %d", count, want)
		}
		client.CloseIdleConnections()
	}
}

func TestAPIClientReplacesFailedConnection(t *testing.T) {
	for _, when := range []string{"before response", "during response"} {
		t.Run(when, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(
				w http.ResponseWriter, r *http.Request,
			) {
				if r.ProtoMajor != 2 {
					t.Errorf("protocol = %s, want HTTP/2", r.Proto)
				}
				failed := requests.Add(1) == 2
				if !failed || when == "during response" {
					_, _ = w.Write([]byte("partial"))
					_ = http.NewResponseController(w).Flush()
				}
				if failed {
					// This keeps the HTTP/2 connection open.
					panic(http.ErrAbortHandler)
				}
			}))
			server.EnableHTTP2 = true
			client, connections := startAPIServer(t, server)
			for number, want := range []struct {
				failed      bool
				connections int32
			}{{false, 1}, {true, 1}, {false, 2}, {false, 2}} {
				response, err := client.Get(server.URL)
				if err == nil {
					_, err = io.ReadAll(response.Body)
					_ = response.Body.Close()
				}
				if failed := err != nil; failed != want.failed {
					t.Fatalf("request %d: error = %v", number+1, err)
				}
				if count := connections.Load(); count != want.connections {
					t.Errorf(
						"request %d: connections = %d, want %d",
						number+1, count, want.connections,
					)
				}
			}
		})
	}
}

func TestTLSDisabledWarningQuotesServerURL(t *testing.T) {
	tests := map[string]string{
		"https://reana.example.org": "https://reana.example.org",
		"https://[::1]:30443":       "'https://[::1]:30443'",
	}
	for serverURL, argument := range tests {
		want := "login --server " + argument + " --tls-verify"
		if got := TLSDisabledWarning(serverURL); !strings.Contains(got, want) {
			t.Errorf("warning %q does not contain %q", got, want)
		}
	}
	if got := shellQuote("it's"); got != `'it'"'"'s'` {
		t.Errorf("shellQuote(\"it's\") = %s", got)
	}
}
