/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

// Package auth implements OIDC authentication for the REANA command-line client.
package auth

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	configPathEnv          = "REANA_CLIENT_CONFIG"
	caCertsEnv             = "REANA_SERVER_CA_CERTS"
	tlsVerifyEnv           = "REANA_SERVER_TLS_VERIFY"
	retiredLoopbackPortEnv = "REANA_CLIENT_LOGIN_LOOPBACK_PORT"
)

// NormalizeServerURL returns the canonical credential-store key for a server.
// REANA runs only at the top level of a host, so the URL must not have a path,
// credentials, a query or a fragment.
func NormalizeServerURL(serverURL string) (string, error) {
	parsed, err := parseServerURL(serverURL)
	if err != nil {
		return "", err
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		strings.Trim(parsed.EscapedPath(), "/") != "" {
		// Show only the scheme and the host, never the credentials.
		return "", fmt.Errorf(
			"REANA server URL must be the address of the server only, such as %s://%s",
			parsed.Scheme,
			parsed.Host,
		)
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func parseServerURL(serverURL string) (*url.URL, error) {
	serverURL = strings.TrimSpace(serverURL)
	if serverURL == "" {
		return nil, errors.New("REANA server URL is not set")
	}
	if !strings.Contains(serverURL, "://") {
		serverURL = "https://" + serverURL
	}
	parsed, err := url.Parse(serverURL)
	// A "%" left in the host is an IPv6 zone, such as [fe80::1%25eth0].
	if err != nil || parsed.Scheme == "" || parsed.Hostname() == "" ||
		strings.Contains(parsed.Host, "%") {
		return nil, errors.New("REANA server URL must include scheme and host")
	}
	if port := parsed.Port(); strings.HasSuffix(parsed.Host, ":") ||
		(port != "" && !validPort(port)) {
		return nil, errors.New("REANA server URL has an invalid port")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	// DNS hostnames are case-insensitive; without this, two otherwise-
	// identical server URLs differing only in host casing would normalize
	// to different credential-store keys instead of being recognized as
	// the same server.
	parsed.Host = strings.ToLower(parsed.Host)
	if parsed.Scheme != "https" {
		host := parsed.Hostname()
		ip := net.ParseIP(host)
		if parsed.Scheme != "http" || (!strings.EqualFold(host, "localhost") &&
			(ip == nil || !ip.IsLoopback())) {
			return nil, errors.New("REANA server URL must use HTTPS")
		}
	}
	return parsed, nil
}

func validPort(port string) bool {
	number, err := strconv.Atoi(port)
	return err == nil && number >= 1 && number <= 65535
}

// ConfigPath returns the shared Python/Go client credential-store path.
func ConfigPath() (string, error) {
	if configured := strings.TrimSpace(os.Getenv(configPathEnv)); configured != "" {
		if strings.HasPrefix(configured, "~"+string(filepath.Separator)) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			configured = filepath.Join(
				home,
				strings.TrimPrefix(configured, "~"+string(filepath.Separator)),
			)
		}
		return filepath.Abs(configured)
	}
	return defaultConfigPath()
}

func defaultConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "reana", "reana-client.json"), nil
}

// NewHTTPClient builds an HTTP client using the REANA server TLS settings.
func NewHTTPClient(serverURLs ...string) (*http.Client, error) {
	serverURL := ""
	if len(serverURLs) > 0 {
		serverURL = serverURLs[0]
	}
	return serverHTTPClient(serverURL, nil)
}

// TLSVerify resolves the effective policy after applying a CA bundle override.
func TLSVerify(serverURL string, explicit *bool) (bool, error) {
	if err := CheckRetiredEnvironment(); err != nil {
		return false, err
	}
	if explicit != nil || os.Getenv(caCertsEnv) != "" || serverURL == "" {
		return resolveTLSVerify(nil, explicit)
	}
	store, err := NewStore()
	if err != nil {
		return false, err
	}
	entry, err := store.Get(serverURL)
	if err != nil {
		return false, err
	}
	return resolveTLSVerify(entry.TLS, explicit)
}

// resolveTLSVerify applies invocation overrides to a saved TLS policy.
func resolveTLSVerify(saved *TLSSettings, explicit *bool) (bool, error) {
	if os.Getenv(caCertsEnv) != "" {
		if explicit != nil && !*explicit {
			return false, authenticationError(
				"--no-tls-verify conflicts with REANA_SERVER_CA_CERTS. Unset the CA bundle override first.",
			)
		}
		return true, nil
	}
	if explicit != nil {
		return *explicit, nil
	}
	if saved != nil && saved.Verify != nil {
		return *saved.Verify, nil
	}
	return true, nil
}

func serverHTTPClient(serverURL string, explicit *bool) (*http.Client, error) {
	verify, err := TLSVerify(serverURL, explicit)
	if err != nil {
		return nil, err
	}
	return newHTTPClient(verify)
}

// effectiveTLSVerify binds the saved policy to this manager's invocation.
func (m *Manager) effectiveTLSVerify(serverURL string) (bool, error) {
	m.tlsMutex.Lock()
	defer m.tlsMutex.Unlock()
	if verify, ok := m.tlsPolicies[serverURL]; ok {
		return verify, nil
	}
	verify, err := TLSVerify(serverURL, m.TLSVerify)
	if err != nil {
		return false, err
	}
	if m.tlsPolicies == nil {
		m.tlsPolicies = make(map[string]bool)
	}
	m.tlsPolicies[serverURL] = verify
	return verify, nil
}

func (m *Manager) serverHTTPClient(serverURL string) (*http.Client, error) {
	verify, err := m.effectiveTLSVerify(serverURL)
	if err != nil {
		return nil, err
	}
	return newHTTPClient(verify)
}

// apiIdleTimeout is the time after which an unused connection to the REANA
// server is closed. Requests that closely follow each other share a connection,
// whereas a command that waits between its requests opens a new one, because the
// old one may not survive a sleeping computer or a change of network.
const apiIdleTimeout = 2 * time.Second

// apiTransport shares connections between API requests. After a failure, later
// requests open new connections, because HTTP/2 connections would otherwise
// stay in use after a timeout even if they are dead.
type apiTransport struct {
	mutex   sync.Mutex
	current *http.Transport
}

func (t *apiTransport) transport() *http.Transport {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	return t.current
}

func (t *apiTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	transport := t.transport()
	request = request.Clone(request.Context())
	setREANAUserAgent(request)
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.replace(transport)
		return nil, err
	}
	response.Body = &apiResponseBody{
		ReadCloser: response.Body,
		onFailure:  func() { t.replace(transport) },
	}
	return response, nil
}

// CloseIdleConnections lets http.Client close the shared idle connections.
func (t *apiTransport) CloseIdleConnections() {
	t.transport().CloseIdleConnections()
}

func (t *apiTransport) replace(failed *http.Transport) {
	t.mutex.Lock()
	if t.current == failed {
		t.current = failed.Clone()
	}
	t.mutex.Unlock()
	failed.CloseIdleConnections()
}

// apiResponseBody reports connections that fail in the middle of a response.
type apiResponseBody struct {
	io.ReadCloser
	onFailure func()
}

func (body *apiResponseBody) Read(buffer []byte) (int, error) {
	read, err := body.ReadCloser.Read(buffer)
	if err != nil && err != io.EOF {
		body.onFailure()
	}
	return read, err
}

// apiClientKey identifies API clients that can share their connections.
type apiClientKey struct {
	serverURL string
}

// NewHTTPClient returns an API client using this invocation's resolved policy.
// Clients for the same server share their connections.
func (m *Manager) NewHTTPClient(serverURL string) (*http.Client, error) {
	return m.apiClient(apiClientKey{serverURL: serverURL})
}

func (m *Manager) apiClient(key apiClientKey) (*http.Client, error) {
	m.apiClientsMutex.Lock()
	defer m.apiClientsMutex.Unlock()
	client, ok := m.apiClients[key]
	if !ok {
		var err error
		client, err = m.serverHTTPClient(key.serverURL)
		if err != nil {
			return nil, err
		}
		transport, ok := client.Transport.(*http.Transport)
		if !ok {
			return nil, errors.New("unexpected REANA HTTP transport")
		}
		transport.IdleConnTimeout = apiIdleTimeout
		client.Transport = &apiTransport{current: transport}
		if m.apiClients == nil {
			m.apiClients = make(map[apiClientKey]*http.Client)
		}
		m.apiClients[key] = client
	}
	// Callers set their own timeout and wrap the shared transport.
	shared := *client
	return &shared, nil
}

// TLSStatus reports the same policy used by this manager's transports.
func (m *Manager) TLSStatus(serverURL string) (string, error) {
	verify, err := m.effectiveTLSVerify(serverURL)
	if err != nil {
		return "", err
	}
	return tlsStatus(verify), nil
}

// TLSStatus describes effective verification, including CA overrides.
func TLSStatus(serverURL string, explicit *bool) (string, error) {
	verify, err := TLSVerify(serverURL, explicit)
	if err != nil {
		return "", err
	}
	return tlsStatus(verify), nil
}

// TLSDisabledWarning describes disabled verification when the user saves this
// choice. Commands do not warn about it later.
func TLSDisabledWarning(serverURL string) string {
	return fmt.Sprintf(
		"TLS certificate verification is disabled for %s and stays disabled "+
			"for all commands. To enable it, run "+
			"`reana-client-go login --server %s --tls-verify`.",
		serverURL,
		shellQuote(serverURL),
	)
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// shellQuote quotes a word for POSIX shells, as Python's shlex.quote does,
// so that suggested commands also work for IPv6 server URLs.
func shellQuote(word string) string {
	if shellSafe.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

func tlsStatus(verify bool) string {
	if !verify {
		return "disabled"
	}
	return "enabled"
}

// NewStrictHTTPClient verifies identity-provider certificates regardless of
// saved REANA bypass settings, while still trusting REANA_SERVER_CA_CERTS.
func NewStrictHTTPClient() (*http.Client, error) {
	if err := CheckRetiredEnvironment(); err != nil {
		return nil, err
	}
	return newHTTPClient(true)
}

// sameHTTPSOrigin compares hosts and effective ports without trusting DNS aliases.
func sameHTTPSOrigin(serverURL, endpoint string) bool {
	server, err := url.Parse(serverURL)
	if err != nil {
		return false
	}
	target, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	ports := [2]int{}
	for i, parsed := range []*url.URL{server, target} {
		if parsed.Scheme != "https" || parsed.Hostname() == "" ||
			parsed.User != nil {
			return false
		}
		ports[i] = 443
		if raw := parsed.Port(); raw != "" {
			port, err := strconv.Atoi(raw)
			if err != nil || port < 1 || port > 65535 {
				return false
			}
			ports[i] = port
		}
	}
	return strings.EqualFold(server.Hostname(), target.Hostname()) &&
		ports[0] == ports[1]
}

func newHTTPClient(verify bool) (*http.Client, error) {
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if caPath := strings.TrimSpace(os.Getenv(caCertsEnv)); caPath != "" {
		roots, err := x509.SystemCertPool()
		if err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		pem, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("could not read REANA CA bundle: %w", err)
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New(
				"REANA CA bundle does not contain a valid certificate",
			)
		}
		tlsConfig.RootCAs = roots
	} else {
		tlsConfig.InsecureSkipVerify = !verify //nolint:gosec // Explicit per-server choice.
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// CheckRetiredEnvironment rejects stale exports before using a saved destination.
func CheckRetiredEnvironment() error {
	names := []string{}
	for _, name := range []string{"REANA_SERVER_URL", tlsVerifyEnv} {
		if os.Getenv(name) != "" {
			names = append(names, name)
		}
	}
	if len(names) != 0 {
		return authenticationError(
			"%s are no longer client inputs. Unset them, then run `reana-client-go login --server https://your-reana-server`. For self-signed development HTTPS, add --no-tls-verify.",
			strings.Join(names, " and "),
		)
	}
	return nil
}
