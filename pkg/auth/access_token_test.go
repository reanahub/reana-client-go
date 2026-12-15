// This file is part of REANA.
// Copyright (C) 2026 CERN.
//
// REANA is free software; you can redistribute it and/or modify it
// under the terms of the MIT License; see LICENSE file for more details.

package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

const commandTestServer = "https://reana.example.org"

// commandIssuer issues tokens by its own clock, which may differ from the
// clock of the client.
type commandIssuer struct {
	manager     *Manager
	now         time.Time
	clientError time.Duration
	lifetime    time.Duration
	failure     string
	issued      int
	refreshes   int
}

func newCommandIssuer(t *testing.T, lifetime time.Duration) *commandIssuer {
	t.Helper()
	issuer := &commandIssuer{
		now:      time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
		lifetime: lifetime,
	}
	issuer.manager = testManager(
		t,
		func(request *http.Request) (*http.Response, error) {
			issuer.refreshes++
			if issuer.failure != "" {
				return jsonResponse(
					http.StatusServiceUnavailable,
					fmt.Sprintf(`{"error":%q}`, issuer.failure),
				), nil
			}
			subject := readForm(t, request).Get("refresh_token")
			return jsonResponse(http.StatusOK, fmt.Sprintf(
				`{"access_token":%q,"refresh_token":%q,`+
					`"token_type":"Bearer","expires_in":%d}`,
				issuer.token(subject),
				subject,
				int(issuer.lifetime.Seconds()),
			)), nil
		},
	)
	issuer.manager.Now = func() time.Time {
		return issuer.now.Add(issuer.clientError)
	}
	return issuer
}

func (issuer *commandIssuer) token(subject string) string {
	issuer.issued++
	claims := map[string]any{
		"iss":    "https://issuer.example.org",
		"sub":    subject,
		"number": issuer.issued,
		"exp":    issuer.now.Add(issuer.lifetime).Unix(),
	}
	payload, _ := json.Marshal(claims)
	return "header." + base64.RawURLEncoding.EncodeToString(payload) +
		".signature"
}

func (issuer *commandIssuer) login(t *testing.T, subject string) {
	t.Helper()
	credentials := expiredCredentials(issuer.now)
	credentials.AccessToken = issuer.token(subject)
	credentials.AccessTokenExpiresAt = issuer.manager.Now().
		Add(issuer.lifetime).
		Format(time.RFC3339)
	credentials.RefreshToken = subject
	if _, err := issuer.manager.Store.Put(
		commandTestServer,
		credentials,
		true,
	); err != nil {
		t.Fatal(err)
	}
}

// request returns the token of the next request, which has to be still valid.
func (issuer *commandIssuer) request(t *testing.T) string {
	t.Helper()
	token, err := issuer.manager.CommandAccessToken(
		context.Background(),
		commandTestServer,
	)
	if err != nil {
		t.Fatal(err)
	}
	expiresAt, err := decodeTokenClaims(token).ExpiresAt.Int64()
	if err != nil || expiresAt <= issuer.now.Unix() {
		t.Fatalf("request with an expired token at %s", issuer.now)
	}
	return token
}

func TestCommandOutlivesAccessTokens(t *testing.T) {
	for _, test := range []struct {
		lifetime     time.Duration
		maxRefreshes int
	}{
		{300 * time.Second, 2},
		{60 * time.Second, 20},
		{45 * time.Second, 30},
		{20 * time.Second, 60},
	} {
		for _, clientError := range []time.Duration{
			-time.Hour, -25 * time.Second, 0, 25 * time.Second, time.Hour,
		} {
			name := fmt.Sprintf("%s, clock %s", test.lifetime, clientError)
			t.Run(name, func(t *testing.T) {
				issuer := newCommandIssuer(t, test.lifetime)
				issuer.clientError = clientError
				issuer.login(t, "jane")
				for range 10 * 12 {
					issuer.request(t)
					issuer.now = issuer.now.Add(5 * time.Second)
				}
				if issuer.refreshes > test.maxRefreshes {
					t.Errorf("too many refreshes: %d", issuer.refreshes)
				}
			})
		}
	}
}

func TestCommandOutlivesClockSetBack(t *testing.T) {
	for _, change := range []time.Duration{
		20 * time.Second, time.Minute, time.Hour,
	} {
		t.Run(change.String(), func(t *testing.T) {
			issuer := newCommandIssuer(t, 300*time.Second)
			issuer.login(t, "jane")
			for second := 0; second < 1000; second += 5 {
				if second == 25 {
					issuer.clientError = -change
				}
				issuer.request(t)
				issuer.now = issuer.now.Add(5 * time.Second)
			}
			if issuer.refreshes > 5 {
				t.Errorf("too many refreshes: %d", issuer.refreshes)
			}
		})
	}
}

func TestCommandKeepsItsAccount(t *testing.T) {
	issuer := newCommandIssuer(t, 300*time.Second)
	issuer.login(t, "jane")
	first := issuer.request(t)

	// The same user logs in again.
	issuer.login(t, "jane")
	issuer.now = issuer.now.Add(30 * time.Second)
	if second := issuer.request(t); second == first {
		t.Error("the new login of the same user was not used")
	}

	issuer.login(t, "john")
	issuer.now = issuer.now.Add(30 * time.Second)
	for range 2 {
		_, err := issuer.manager.CommandAccessToken(
			context.Background(),
			commandTestServer,
		)
		if !IsAuthenticationError(err) ||
			!strings.Contains(err.Error(), "changed to another account") ||
			!strings.Contains(err.Error(), commandTestServer) {
			t.Fatalf("expected an error about the account, got %v", err)
		}
	}
}

func TestCommandReportsFailedRefresh(t *testing.T) {
	issuer := newCommandIssuer(t, 300*time.Second)
	issuer.login(t, "jane")
	issuer.request(t)
	issuer.failure = "try again later"
	issuer.now = issuer.now.Add(250 * time.Second)

	_, err := issuer.manager.CommandAccessToken(
		context.Background(),
		commandTestServer,
	)
	if !IsAuthenticationError(err) ||
		!strings.Contains(err.Error(), "try again later") ||
		!strings.Contains(err.Error(), commandTestServer) {
		t.Fatalf("expected an error about the refresh, got %v", err)
	}
}

func TestCommandKeepsItsAccountForAnySpellingOfServer(t *testing.T) {
	for _, serverURL := range []string{
		"", "reana.example.org", "HTTPS://REANA.example.org/",
	} {
		t.Run(serverURL, func(t *testing.T) {
			issuer := newCommandIssuer(t, 300*time.Second)
			issuer.login(t, "jane")
			issuer.request(t)
			issuer.login(t, "john")

			// Setting the clock back also covers the immediate refresh.
			issuer.clientError = -time.Hour
			_, err := issuer.manager.CommandAccessToken(
				context.Background(),
				serverURL,
			)
			if err == nil ||
				!strings.Contains(err.Error(), "changed to another account") {
				t.Fatalf("expected an error about the account, got %v", err)
			}
		})
	}
}

func TestCheckInterval(t *testing.T) {
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for expiry, want := range map[string]time.Duration{
		"2026-01-01T00:05:00Z": 30 * time.Second,
		"2026-01-01T00:00:20Z": 10 * time.Second,
		"2026-01-01T00:00:00Z": 0,
		"":                     30 * time.Second,
		"later":                30 * time.Second,
	} {
		credentials := Credentials{AccessTokenExpiresAt: expiry}
		if got := checkInterval(credentials, now); got != want {
			t.Errorf("%q: got %s, want %s", expiry, got, want)
		}
	}
}
