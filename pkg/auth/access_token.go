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
	"strings"
	"time"
)

// maxCheckInterval is the longest time for which a command uses its access
// token without a check. A checked token lives at least for the expiry leeway,
// so this must be shorter.
const maxCheckInterval = expiryLeeway / 2

// commandAccessToken is the access token of the saved login, together with its
// account, as used by one running command.
type commandAccessToken struct {
	serverURL  string
	issuer     string
	subject    string
	token      string
	checkedAt  time.Time
	checkAfter time.Duration
}

// tokenClaims are the claims of an access token that the client looks at.
type tokenClaims struct {
	Issuer    string      `json:"iss"`
	Subject   string      `json:"sub"`
	ExpiresAt json.Number `json:"exp"`
}

// decodeTokenClaims reads the claims without validating the token. Claims that
// are missing or malformed stay empty.
func decodeTokenClaims(accessToken string) tokenClaims {
	var claims tokenClaims
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return claims
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return claims
	}
	_ = json.Unmarshal(payload, &claims)
	return claims
}

// checkInterval returns the time for which an access token can be used without
// a check, which is at most half of its remaining lifetime.
//
// Checking before every request would refresh over and over the tokens that
// live for less time than the expiry leeway. The saved expiry follows the local
// clock, even if the clock of the issuer differs, unless the issuer does not
// report the lifetime of its tokens as "expires_in".
func checkInterval(credentials Credentials, now time.Time) time.Duration {
	expiresAt, err := time.Parse(time.RFC3339, credentials.AccessTokenExpiresAt)
	if err != nil {
		return maxCheckInterval
	}
	return min(maxCheckInterval, expiresAt.Sub(now)/2)
}

// CommandAccessToken returns the access token for the next request of a running
// command, refreshing the saved login when needed.
//
// The command keeps using the account it started with. If the login cannot be
// used any more, the error is an AuthenticationError, after which the command
// should stop, because its other requests would fail as well.
func (m *Manager) CommandAccessToken(
	ctx context.Context,
	serverURL string,
) (string, error) {
	serverURL, err := m.resolveServer(serverURL)
	if err != nil {
		return "", err
	}
	m.accessTokenMutex.Lock()
	defer m.accessTokenMutex.Unlock()

	previous := m.accessToken
	if previous != nil && previous.serverURL != serverURL {
		previous = nil
	}
	clockSetBack := false
	if previous != nil {
		elapsed := m.wallClock().Sub(previous.checkedAt)
		clockSetBack = elapsed < 0
		if !clockSetBack && elapsed < previous.checkAfter {
			return previous.token, nil
		}
	}

	var credentials Credentials
	if clockSetBack {
		// The saved expiry was calculated before the change of the clock.
		credentials, err = m.Refresh(ctx, serverURL, Credentials{})
	} else {
		credentials, err = m.validCredentials(ctx, serverURL)
	}
	if err != nil {
		return "", ForServer(serverURL, "saved login", err)
	}
	claims := decodeTokenClaims(credentials.AccessToken)
	if previous != nil && (claims.Issuer != previous.issuer ||
		claims.Subject != previous.subject) {
		return "", ForServer(serverURL, "saved login", authenticationError(
			"The saved login was changed to another account, so this "+
				"command was stopped. Run it again to use the new account.",
		))
	}
	now := m.wallClock()
	m.accessToken = &commandAccessToken{
		serverURL:  serverURL,
		issuer:     claims.Issuer,
		subject:    claims.Subject,
		token:      credentials.AccessToken,
		checkedAt:  now,
		checkAfter: checkInterval(credentials, now),
	}
	return credentials.AccessToken, nil
}

// wallClock returns the current time without its monotonic reading, which may
// stand still while the computer sleeps.
func (m *Manager) wallClock() time.Time {
	return m.Now().Round(0)
}
