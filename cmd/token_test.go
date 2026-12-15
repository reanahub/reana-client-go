// This file is part of REANA.
// Copyright (C) 2026 CERN.
//
// REANA is free software; you can redistribute it and/or modify it
// under the terms of the MIT License; see LICENSE file for more details.

package cmd

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/reanahub/reana-client-go/pkg/auth"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/viper"
)

// runTokenCmd runs the command and keeps its output streams separate.
func runTokenCmd(args ...string) (stdout, stderr string, err error) {
	viper.Reset()
	cmd := NewRootCmd()
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(append([]string{"token"}, args...))
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

func saveTokenLogin(t *testing.T, serverURL string, expiresIn time.Duration) {
	t.Helper()
	savedTestServer(t, serverURL, true)
	t.Cleanup(viper.Reset)
	store, err := auth.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Put(serverURL, auth.Credentials{
		Issuer:        serverURL,
		ClientID:      "reana-client",
		TokenEndpoint: serverURL + "/token",
		AccessToken:   "saved.access.token",
		AccessTokenExpiresAt: time.Now().
			Add(expiresIn).
			Format(time.RFC3339),
		RefreshToken: "refresh",
	}, true); err != nil {
		t.Fatal(err)
	}
}

func TestTokenPrintsOnlyTheToken(t *testing.T) {
	tests := map[string]struct {
		environment string
		args        []string
		expected    string
	}{
		"saved login": {expected: "saved.access.token\n"},
		"environment": {
			environment: "environment.access.token",
			expected:    "environment.access.token\n",
		},
		"option": {
			environment: "environment.access.token",
			args:        []string{"-t", "option.access.token"},
			expected:    "option.access.token\n",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			saveTokenLogin(t, "https://reana.example.org", time.Hour)
			t.Setenv("REANA_ACCESS_TOKEN", test.environment)
			stdout, stderr, err := runTokenCmd(test.args...)
			if err != nil {
				t.Fatal(err)
			}
			if stdout != test.expected || stderr != "" {
				t.Errorf("got stdout %q and stderr %q", stdout, stderr)
			}
		})
	}
}

func TestTokenRefreshesExpiredToken(t *testing.T) {
	tests := map[string]struct {
		lifetime    int
		invocations int
	}{
		"later invocations reuse the refreshed token": {300, 2},
		// Such a token is already due for another refresh when it arrives.
		"one invocation refreshes only once": {60, 1},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			refreshes := 0
			server := httptest.NewTLSServer(http.HandlerFunc(
				func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/token" {
						t.Errorf("unexpected request to %q", r.URL.Path)
						return
					}
					refreshes++
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(
						w,
						`{"access_token":"fresh.access.token",`+
							`"refresh_token":"rotated","token_type":"Bearer",`+
							`"expires_in":%d}`,
						test.lifetime,
					)
				},
			))
			defer server.Close()
			trustAuthTestServer(t, server)
			saveTokenLogin(t, server.URL, -time.Minute)

			for range test.invocations {
				stdout, stderr, err := runTokenCmd()
				if err != nil {
					t.Fatal(err)
				}
				if stdout != "fresh.access.token\n" || stderr != "" {
					t.Errorf("got stdout %q and stderr %q", stdout, stderr)
				}
			}
			if refreshes != 1 {
				t.Errorf("expected one refresh, got %d", refreshes)
			}
		})
	}
}

func TestTokenRefreshFailureNamesServer(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		},
	))
	defer server.Close()
	trustAuthTestServer(t, server)
	saveTokenLogin(t, server.URL, -time.Minute)

	stdout, _, err := runTokenCmd()
	if err == nil || !strings.Contains(err.Error(), server.URL) {
		t.Errorf("expected error naming %s, got %v", server.URL, err)
	}
	if stdout != "" {
		t.Errorf("expected no output, got %q", stdout)
	}
}

func TestTokenWithoutLoginFails(t *testing.T) {
	tests := map[string]struct {
		savedServer string
		expected    string
	}{
		"no saved server": {expected: auth.NoServerMessage},
		"no credentials": {
			savedServer: "https://reana.example.org",
			expected:    "reana-client-go login",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv("REANA_CLIENT_CONFIG", t.TempDir()+"/client.json")
			t.Cleanup(viper.Reset)
			if test.savedServer != "" {
				savedTestServer(t, test.savedServer, true)
			}
			stdout, _, err := runTokenCmd()
			if err == nil || !strings.Contains(err.Error(), test.expected) {
				t.Errorf("expected error with %q, got %v", test.expected, err)
			}
			if stdout != "" {
				t.Errorf("expected no output, got %q", stdout)
			}
		})
	}
}

func TestTokenIsNotLogged(t *testing.T) {
	saveTokenLogin(t, "https://reana.example.org", time.Hour)
	oldLevel := log.GetLevel()
	oldOutput := log.StandardLogger().Out
	t.Cleanup(func() {
		log.SetLevel(oldLevel)
		log.SetOutput(oldOutput)
	})
	var logged bytes.Buffer
	log.AddHook(&tokenLogHook{&logged})
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(log.LevelHooks{}) })

	stdout, _, err := runTokenCmd("-t", "a.b.c", "--loglevel", "DEBUG")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "a.b.c\n" {
		t.Errorf("got stdout %q", stdout)
	}
	if !strings.Contains(logged.String(), "access-token: [REDACTED]") ||
		strings.Contains(logged.String(), "a.b.c") {
		t.Errorf("unexpected log messages: %s", logged.String())
	}
}

// tokenLogHook records messages, since the command resets the log output.
type tokenLogHook struct{ buffer *bytes.Buffer }

func (*tokenLogHook) Levels() []log.Level { return log.AllLevels }

func (hook *tokenLogHook) Fire(entry *log.Entry) error {
	_, err := hook.buffer.WriteString(entry.Message + "\n")
	return err
}
