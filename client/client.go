// This file is part of REANA.
// Copyright (C) 2022, 2025, 2026 CERN.
//
// REANA is free software; you can redistribute it and/or modify it
// under the terms of the MIT License; see LICENSE file for more details.

// Package client provides the automatically generated API client, provided by the swagger tool.
package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/auth"

	"github.com/go-openapi/runtime"
	"github.com/go-openapi/strfmt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/viper"

	httptransport "github.com/go-openapi/runtime/client"
)

const maxAPIResponseBytes = 16 * 1024 * 1024

// responseIdleTimeout is the longest wait for the next data from the REANA
// server. API requests have no overall deadline, like those of the Python
// client, whose read timeout has the same value.
var responseIdleTimeout = 5 * time.Minute

// ResponseStalledError reports a REANA server that stopped sending a response.
type ResponseStalledError struct {
	Timeout time.Duration
}

func (err *ResponseStalledError) Error() string {
	return "REANA server sent no data for " + describeDuration(err.Timeout)
}

// describeDuration spells whole minutes and seconds out for users.
func describeDuration(duration time.Duration) string {
	for _, unit := range []struct {
		length time.Duration
		name   string
	}{{time.Minute, "minute"}, {time.Second, "second"}} {
		if duration >= unit.length && duration%unit.length == 0 {
			count := int64(duration / unit.length)
			if count == 1 {
				return "1 " + unit.name
			}
			return fmt.Sprintf("%d %ss", count, unit.name)
		}
	}
	return duration.String()
}

// ErrResponseTooLarge identifies a bounded control-plane response overflow.
var ErrResponseTooLarge = errors.New(
	"REANA server response exceeds 16 MiB limit",
)

type boundedResponseBody struct {
	body      io.ReadCloser
	remaining int64
}

func (body *boundedResponseBody) Read(buffer []byte) (int, error) {
	if body.remaining == 0 {
		var probe [1]byte
		read, err := body.body.Read(probe[:])
		if read > 0 {
			return 0, ErrResponseTooLarge
		}
		return 0, err
	}
	if int64(len(buffer)) > body.remaining {
		buffer = buffer[:body.remaining]
	}
	read, err := body.body.Read(buffer)
	body.remaining -= int64(read)
	return read, err
}

func (body *boundedResponseBody) Close() error {
	return body.body.Close()
}

type boundedResponseTransport struct {
	transport http.RoundTripper
}

// knownLengthMultipartTransport gives generated multipart requests an exact
// Content-Length. go-openapi streams multipart bodies through an io.Pipe, which
// otherwise makes Go send them chunked; deployed uWSGI post-buffering does not
// deliver such request bodies to the application.
type knownLengthMultipartTransport struct {
	transport http.RoundTripper
}

func (transport *knownLengthMultipartTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	mediaType, _, _ := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if request.Body == nil || request.Body == http.NoBody ||
		request.ContentLength > 0 || mediaType != "multipart/form-data" {
		return transport.transport.RoundTrip(request)
	}

	body, err := os.CreateTemp("", "reana-multipart-*")
	if err != nil {
		return nil, fmt.Errorf("could not spool multipart request: %w", err)
	}
	path := body.Name()
	defer func() {
		_ = body.Close()
		_ = os.Remove(path)
	}()

	length, copyErr := io.Copy(body, request.Body)
	closeErr := request.Body.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("could not spool multipart request: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf(
			"could not close multipart request: %w",
			closeErr,
		)
	}
	if _, err := body.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("could not rewind multipart request: %w", err)
	}

	request.Body = body
	request.ContentLength = length
	request.TransferEncoding = nil
	request.Header.Del("Transfer-Encoding")
	if length == 0 {
		request.Body = http.NoBody
	}
	return transport.transport.RoundTrip(request)
}

func (transport *boundedResponseTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	response, err := transport.transport.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if response.ContentLength > maxAPIResponseBytes {
		_ = response.Body.Close()
		return nil, ErrResponseTooLarge
	}
	response.Body = &boundedResponseBody{
		body:      response.Body,
		remaining: maxAPIResponseBytes,
	}
	return response, nil
}

// idleTimeoutTransport fails a request when the REANA server sends no data for
// longer than the timeout, before or during the response body. Unlike a
// deadline for the whole request, it lets slow transfers finish.
type idleTimeoutTransport struct {
	transport http.RoundTripper
	timeout   time.Duration
}

func (transport *idleTimeoutTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	ctx, cancel := context.WithCancel(request.Context())
	watchdog := newIdleWatchdog(request.Context(), transport.timeout, cancel)
	outgoing := request.WithContext(ctx)
	// Sending a large request body, such as a workflow specification bundle,
	// keeps the request alive as well.
	if request.Body != nil && request.Body != http.NoBody {
		outgoing.Body = &idleTimeoutRequestBody{
			ReadCloser: request.Body,
			watchdog:   watchdog,
		}
		if request.GetBody != nil {
			outgoing.GetBody = func() (io.ReadCloser, error) {
				body, err := request.GetBody()
				if err != nil {
					return nil, err
				}
				return &idleTimeoutRequestBody{
					ReadCloser: body,
					watchdog:   watchdog,
				}, nil
			}
		}
	}
	response, err := transport.transport.RoundTrip(outgoing)
	if err != nil {
		watchdog.stop()
		cancel()
		return nil, watchdog.explain(err)
	}
	// The response headers are data too, so the body gets a full timeout.
	watchdog.progress()
	response.Body = &idleTimeoutBody{
		body:     response.Body,
		watchdog: watchdog,
		cancel:   cancel,
	}
	return response, nil
}

// idleWatchdog cancels a request that has received no data for too long.
type idleWatchdog struct {
	parent  context.Context
	cancel  context.CancelFunc
	timeout time.Duration
	timer   *time.Timer

	mutex    sync.Mutex
	deadline time.Time
	stopped  bool
	expired  bool
}

func newIdleWatchdog(
	parent context.Context,
	timeout time.Duration,
	cancel context.CancelFunc,
) *idleWatchdog {
	watchdog := &idleWatchdog{
		parent:   parent,
		cancel:   cancel,
		timeout:  timeout,
		deadline: time.Now().Add(timeout),
	}
	watchdog.timer = time.AfterFunc(timeout, watchdog.fire)
	return watchdog
}

// fire cancels the request unless it was stopped or data arrived in the
// meantime, which also covers a timer that fired just before progress.
func (watchdog *idleWatchdog) fire() {
	watchdog.mutex.Lock()
	if watchdog.stopped || time.Now().Before(watchdog.deadline) {
		watchdog.mutex.Unlock()
		return
	}
	watchdog.expired = true
	watchdog.mutex.Unlock()
	watchdog.cancel()
}

// progress restarts the wait after data has arrived.
func (watchdog *idleWatchdog) progress() {
	watchdog.mutex.Lock()
	defer watchdog.mutex.Unlock()
	if watchdog.stopped || watchdog.expired {
		return
	}
	// Set the deadline before restarting the timer, so that the timer never
	// fires before the deadline.
	watchdog.deadline = time.Now().Add(watchdog.timeout)
	watchdog.timer.Reset(watchdog.timeout)
}

// stop ends the watchdog; it no longer expires afterwards.
func (watchdog *idleWatchdog) stop() {
	watchdog.mutex.Lock()
	defer watchdog.mutex.Unlock()
	watchdog.stopped = true
	watchdog.timer.Stop()
}

// explain replaces the error of a request cancelled by an expired watchdog,
// including the end of data, because a server may end its response normally
// when it notices the cancellation. The error of the request's own context
// takes precedence.
func (watchdog *idleWatchdog) explain(err error) error {
	watchdog.mutex.Lock()
	expired := watchdog.expired
	watchdog.mutex.Unlock()
	if err == nil || !expired {
		return err
	}
	if parentErr := watchdog.parent.Err(); parentErr != nil {
		return parentErr
	}
	return &ResponseStalledError{Timeout: watchdog.timeout}
}

// idleTimeoutRequestBody counts request data read for sending as progress.
type idleTimeoutRequestBody struct {
	io.ReadCloser
	watchdog *idleWatchdog
}

func (body *idleTimeoutRequestBody) Read(buffer []byte) (int, error) {
	read, err := body.ReadCloser.Read(buffer)
	if read > 0 {
		body.watchdog.progress()
	}
	return read, err
}

type idleTimeoutBody struct {
	body     io.ReadCloser
	watchdog *idleWatchdog
	cancel   context.CancelFunc
}

func (body *idleTimeoutBody) Read(buffer []byte) (int, error) {
	read, err := body.body.Read(buffer)
	if read > 0 {
		body.watchdog.progress()
	}
	if err == io.EOF {
		body.watchdog.stop()
	}
	return read, body.watchdog.explain(err)
}

func (body *idleTimeoutBody) Close() error {
	body.watchdog.stop()
	err := body.body.Close()
	body.cancel()
	return err
}

// AuthenticatedClient combines the generated API with authentication helpers.
type AuthenticatedClient struct {
	*API

	httpClient *http.Client
}

func validateBearerTransportURL(u *url.URL) error {
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		ip := net.ParseIP(host)
		if strings.EqualFold(host, "localhost") ||
			(ip != nil && ip.IsLoopback()) {
			return nil
		}
		return fmt.Errorf(
			"refusing to send a bearer token over cleartext HTTP to %q; use HTTPS",
			u.Host,
		)
	}
	return fmt.Errorf("unsupported REANA server URL scheme %q", u.Scheme)
}

// ApiClient provides an uncapped API client used for ordinary REANA operations.
//
// Requests made through either API client have no overall deadline, but fail
// when the server sends no data for responseIdleTimeout. The per-request
// timeouts of the generated operation parameters are ignored; set a deadline
// on the request context instead.
func ApiClient(tokens ...string) (*AuthenticatedClient, error) {
	return newAPIClient(tokenOverride(tokens), false)
}

// ControlAPIClient provides a bounded client for small control-plane responses.
func ControlAPIClient(tokens ...string) (*AuthenticatedClient, error) {
	return newAPIClient(tokenOverride(tokens), true)
}

func tokenOverride(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	return tokens[0]
}

var invocationAuthManager *auth.Manager

// SetAuthManager shares one manager across the CLI's validation and requests.
// The root command replaces it at the start of every invocation. Library callers
// without a bound manager continue to resolve settings independently.
func SetAuthManager(manager *auth.Manager) {
	invocationAuthManager = manager
}

func connectionManager() (*auth.Manager, error) {
	if invocationAuthManager != nil {
		return invocationAuthManager, nil
	}
	return auth.NewManager()
}

// TLSStatus reports the policy used by this invocation's API transports.
func TLSStatus() (string, error) {
	manager, err := connectionManager()
	if err != nil {
		return "", err
	}
	return manager.TLSStatus(viper.GetString("server-url"))
}

// AccessToken returns an explicit token override or a renewable stored OIDC
// access token for the configured REANA server.
func AccessToken(ctx context.Context, token string) (string, error) {
	if token != "" {
		return token, nil
	}
	manager, err := connectionManager()
	if err != nil {
		return "", err
	}
	return manager.CommandAccessToken(ctx, viper.GetString("server-url"))
}

// StreamingHTTPClient returns a client for large raw request bodies and bounded
// control-plane responses. Like the API clients, it has no whole-request
// deadline, but fails when the server sends no data for responseIdleTimeout.
func StreamingHTTPClient() (*http.Client, *url.URL, error) {
	normalized, err := auth.NormalizeServerURL(viper.GetString("server-url"))
	if err != nil {
		return nil, nil, err
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return nil, nil, err
	}
	if err := validateBearerTransportURL(u); err != nil {
		return nil, nil, err
	}
	manager, err := connectionManager()
	if err != nil {
		return nil, nil, err
	}
	httpClient, err := manager.NewHTTPClient(normalized)
	if err != nil {
		return nil, nil, err
	}
	httpClient.Timeout = 0
	httpClient.Transport = &boundedResponseTransport{
		transport: &idleTimeoutTransport{
			transport: httpClient.Transport,
			timeout:   responseIdleTimeout,
		},
	}
	return httpClient, u, nil
}

func newAPIClient(
	token string,
	boundResponses bool,
) (*AuthenticatedClient, error) {
	// parse REANA server URL
	normalized, err := auth.NormalizeServerURL(viper.GetString("server-url"))
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return nil, err
	}
	if err := validateBearerTransportURL(u); err != nil {
		return nil, err
	}

	manager, err := connectionManager()
	if err != nil {
		return nil, err
	}
	httpClient, err := manager.NewHTTPClient(normalized)
	if err != nil {
		return nil, err
	}
	tokenProvider := func(ctx context.Context) (string, error) {
		if token != "" {
			return token, nil
		}
		return manager.CommandAccessToken(ctx, normalized)
	}

	var transport http.RoundTripper = &idleTimeoutTransport{
		transport: httpClient.Transport,
		timeout:   responseIdleTimeout,
	}
	if boundResponses {
		transport = &boundedResponseTransport{
			transport: &knownLengthMultipartTransport{transport: transport},
		}
	}
	httpClient.Timeout = 0
	httpClient.Transport = transport
	apiTransport := httptransport.NewWithClient(
		u.Host,
		strings.TrimRight(u.EscapedPath(), "/"),
		[]string{u.Scheme},
		httpClient,
	)
	apiTransport.SetLogger(log.StandardLogger())
	// Request dumps include Authorization headers and request bodies.
	apiTransport.SetDebug(false)
	apiTransport.DefaultAuthentication = runtime.ClientAuthInfoWriterFunc(
		func(request runtime.ClientRequest, registry strfmt.Registry) error {
			accessToken, err := tokenProvider(context.Background())
			if err != nil {
				return err
			}
			return request.SetHeaderParam(
				"Authorization",
				"Bearer "+accessToken,
			)
		},
	)
	apiTransport.Consumers["application/zip"] = runtime.ByteStreamConsumer()
	// Read JSON replies of any JSON media type, such as
	// application/problem+json, which newer servers or proxies may send.
	apiTransport.MatchSuffix = true

	log.Info("Connecting to ", normalized)

	return &AuthenticatedClient{
		API: New(
			&untimedOperationTransport{transport: apiTransport},
			strfmt.Default,
		),
		httpClient: httpClient,
	}, nil
}

// untimedOperationTransport clears the per-request timeout that generated
// operation parameters copy from httptransport.DefaultTimeout (30 seconds),
// so that requests may last as long as the server keeps sending data.
type untimedOperationTransport struct {
	transport runtime.ClientTransport
}

func (transport *untimedOperationTransport) Submit(
	operation *runtime.ClientOperation,
) (any, error) {
	untimed := *operation
	if operation.Reader != nil {
		untimed.Reader = serverErrorReader(operation.Reader)
	}
	params := operation.Params
	untimed.Params = runtime.ClientRequestWriterFunc(
		func(request runtime.ClientRequest, registry strfmt.Registry) error {
			if params != nil {
				if err := params.WriteToRequest(request, registry); err != nil {
					return err
				}
			}
			return request.SetTimeout(0)
		},
	)
	return transport.transport.Submit(&untimed)
}

// GetInteractiveSessionSecret fetches the short-lived secret used in an
// interactive session URL.
func (c *AuthenticatedClient) GetInteractiveSessionSecret(
	ctx context.Context,
	workflow string,
) (string, error) {
	params := operations.NewGetInteractiveSessionSecretParams().
		WithContext(ctx).
		WithWorkflowIDOrName(workflow)
	response, err := c.Operations.GetInteractiveSessionSecret(params, nil)
	if err != nil {
		return "", err
	}
	if response.Payload == nil || response.Payload.SessionSecret == nil ||
		*response.Payload.SessionSecret == "" {
		return "", errors.New("interactive session secret is empty")
	}
	return *response.Payload.SessionSecret, nil
}

// KeepLogsReplyBody returns an option of the GetWorkflowLogs operation that
// stores the body of a successful reply in body, as the server sent it, for
// the caller to decode. Unlike KeepReplyBody, it reads replies of any size,
// because the logs of large workflows may exceed the limit of other replies.
// The payload of the reply that the operation returns stays nil.
func KeepLogsReplyBody(body *[]byte) operations.ClientOption {
	return func(operation *runtime.ClientOperation) {
		reader := operation.Reader
		operation.Reader = runtime.ClientResponseReaderFunc(
			func(response runtime.ClientResponse, consumer runtime.Consumer) (any, error) {
				if response.Code() != http.StatusOK {
					return reader.ReadResponse(response, consumer)
				}
				data, err := io.ReadAll(response.Body())
				if err != nil {
					return nil, err
				}
				*body = data
				return operations.NewGetWorkflowLogsOK(), nil
			},
		)
	}
}

// KeepReplyBody returns an operation option that stores the body of a
// successful reply in body, so that a command can print exactly what the
// server sent, including values that the client does not know yet.
func KeepReplyBody(body *[]byte) operations.ClientOption {
	return func(operation *runtime.ClientOperation) {
		reader := operation.Reader
		operation.Reader = runtime.ClientResponseReaderFunc(
			func(response runtime.ClientResponse, consumer runtime.Consumer) (any, error) {
				if response.Code() < 200 || response.Code() >= 300 {
					return reader.ReadResponse(response, consumer)
				}
				data, err := io.ReadAll(
					io.LimitReader(response.Body(), maxAPIResponseBytes+1),
				)
				if err != nil {
					return nil, err
				}
				if len(data) > maxAPIResponseBytes {
					return nil, ErrResponseTooLarge
				}
				*body = data
				return reader.ReadResponse(
					&bufferedResponse{ClientResponse: response, body: data},
					consumer,
				)
			},
		)
	}
}
