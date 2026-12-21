// This file is part of REANA.
// Copyright (C) 2026 CERN.
//
// REANA is free software; you can redistribute it and/or modify it
// under the terms of the MIT License; see LICENSE file for more details.

package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/reanahub/reana-client-go/client/operations"

	"github.com/spf13/viper"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	return function(request)
}

type trackedBody struct {
	io.Reader
	closed bool
}

func (body *trackedBody) Close() error {
	body.closed = true
	return nil
}

func TestBoundedResponseBodyRejectsBytesPastLimit(t *testing.T) {
	body := &boundedResponseBody{
		body:      io.NopCloser(strings.NewReader("four")),
		remaining: 3,
	}
	contents, err := io.ReadAll(body)
	if err == nil ||
		!strings.Contains(err.Error(), ErrResponseTooLarge.Error()) {
		t.Fatalf("expected response limit error, got %q and %v", contents, err)
	}
	if !bytes.Equal(contents, []byte("fou")) {
		t.Fatalf("unexpected bounded contents %q", contents)
	}
}

func TestBoundedResponseBodyAcceptsExactLimit(t *testing.T) {
	body := &boundedResponseBody{
		body:      io.NopCloser(strings.NewReader("three")),
		remaining: 5,
	}
	contents, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(contents, []byte("three")) {
		t.Fatalf("unexpected contents %q", contents)
	}
}

func TestBoundedResponseBodyCloseDelegatesToUnderlyingBody(t *testing.T) {
	underlying := &trackedBody{Reader: strings.NewReader("response")}
	body := &boundedResponseBody{body: underlying, remaining: 8}
	if err := body.Close(); err != nil {
		t.Fatal(err)
	}
	if !underlying.closed {
		t.Fatal("expected the underlying body to be closed")
	}
}

func TestKnownLengthMultipartTransportSpoolsBodyForExactContentLength(
	t *testing.T,
) {
	const payload = "--boundary\r\nContent-Disposition: form-data; name=\"file\"\r\n\r\ndata\r\n--boundary--\r\n"
	original := &trackedBody{Reader: strings.NewReader(payload)}
	request := httptest.NewRequest(
		http.MethodPost,
		"https://reana.test/upload",
		original,
	)
	request.ContentLength = -1
	request.Header.Set("Content-Type", "multipart/form-data; boundary=boundary")
	request.Header.Set("Transfer-Encoding", "chunked")

	var seen *http.Request
	var spooled []byte
	var readErr error
	transport := &knownLengthMultipartTransport{
		transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = r
			// The spooled temp file is closed by a defer once RoundTrip
			// returns, so it must be read from inside this callback.
			spooled, readErr = io.ReadAll(r.Body)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		}),
	}
	if _, err := transport.RoundTrip(request); err != nil {
		t.Fatal(err)
	}
	if !original.closed {
		t.Fatal("expected the original body to be closed after spooling")
	}
	if seen.ContentLength != int64(len(payload)) {
		t.Fatalf(
			"Content-Length = %d, want %d",
			seen.ContentLength,
			len(payload),
		)
	}
	if seen.TransferEncoding != nil {
		t.Fatalf("TransferEncoding = %v, want nil", seen.TransferEncoding)
	}
	if seen.Header.Get("Transfer-Encoding") != "" {
		t.Fatal("Transfer-Encoding header was not removed")
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(spooled) != payload {
		t.Fatalf("spooled body = %q, want %q", spooled, payload)
	}
}

func TestKnownLengthMultipartTransportPassesThroughNonMultipartRequests(
	t *testing.T,
) {
	original := &trackedBody{Reader: strings.NewReader(`{"a":1}`)}
	request := httptest.NewRequest(
		http.MethodPost,
		"https://reana.test/api",
		original,
	)
	request.ContentLength = -1
	request.Header.Set("Content-Type", "application/json")

	var seen *http.Request
	transport := &knownLengthMultipartTransport{
		transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = r
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		}),
	}
	if _, err := transport.RoundTrip(request); err != nil {
		t.Fatal(err)
	}
	if seen != request {
		t.Fatal("expected the original request to pass through unchanged")
	}
	if original.closed {
		t.Fatal(
			"did not expect the body to be closed for a passthrough request",
		)
	}
}

func TestKnownLengthMultipartTransportPassesThroughWhenContentLengthKnown(
	t *testing.T,
) {
	original := &trackedBody{Reader: strings.NewReader("data")}
	request := httptest.NewRequest(
		http.MethodPost,
		"https://reana.test/upload",
		original,
	)
	request.ContentLength = 4
	request.Header.Set("Content-Type", "multipart/form-data; boundary=boundary")

	transport := &knownLengthMultipartTransport{
		transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		}),
	}
	if _, err := transport.RoundTrip(request); err != nil {
		t.Fatal(err)
	}
	if original.closed {
		t.Fatal(
			"did not expect the body to be spooled when Content-Length is already known",
		)
	}
}

func TestKnownLengthMultipartTransportSetsNoBodyForEmptyMultipartPayload(
	t *testing.T,
) {
	original := &trackedBody{Reader: strings.NewReader("")}
	request := httptest.NewRequest(
		http.MethodPost,
		"https://reana.test/upload",
		original,
	)
	request.ContentLength = -1
	request.Header.Set("Content-Type", "multipart/form-data; boundary=boundary")

	var seen *http.Request
	transport := &knownLengthMultipartTransport{
		transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = r
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       http.NoBody,
			}, nil
		}),
	}
	if _, err := transport.RoundTrip(request); err != nil {
		t.Fatal(err)
	}
	if seen.Body != http.NoBody {
		t.Fatalf("body = %v, want http.NoBody", seen.Body)
	}
	if seen.ContentLength != 0 {
		t.Fatalf("Content-Length = %d, want 0", seen.ContentLength)
	}
}

func TestBoundedResponseTransportPropagatesUnderlyingTransportError(
	t *testing.T,
) {
	transport := &boundedResponseTransport{
		transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection reset")
		}),
	}
	_, err := transport.RoundTrip(
		httptest.NewRequest(http.MethodGet, "https://reana.test", nil),
	)
	if err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("expected the underlying transport error, got %v", err)
	}
}

func TestBoundedResponseTransportRejectsDeclaredOversize(t *testing.T) {
	body := &trackedBody{Reader: strings.NewReader("response")}
	transport := &boundedResponseTransport{transport: roundTripFunc(func(
		*http.Request,
	) (*http.Response, error) {
		return &http.Response{
			Body:          body,
			ContentLength: maxAPIResponseBytes + 1,
		}, nil
	})}
	_, err := transport.RoundTrip(
		httptest.NewRequest(http.MethodGet, "https://reana.test", nil),
	)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("expected %v, got %v", ErrResponseTooLarge, err)
	}
	if !body.closed {
		t.Error("expected rejected response body to be closed")
	}
}

func TestAPIClientBoundsControlResponses(t *testing.T) {
	payload := `{"status":"` + strings.Repeat("x", maxAPIResponseBytes) + `"}`
	server := httptest.NewTLSServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = w.Write([]byte(payload))
		}),
	)
	defer server.Close()
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)
	savedTestServer(t, viper.GetString("server-url"), false)

	api, err := ControlAPIClient("token")
	if err != nil {
		t.Fatal(err)
	}
	params := operations.NewGetWorkflowStatusParams().
		WithWorkflowIDOrName("analysis")
	_, err = api.Operations.GetWorkflowStatus(params, nil)
	if err == nil ||
		!strings.Contains(err.Error(), ErrResponseTooLarge.Error()) {
		t.Fatalf("expected bounded response error, got %v", err)
	}
}

type clientConstructor func(...string) (*AuthenticatedClient, error)

// apiClients are both REANA API clients, which share the idle timeout.
var apiClients = map[string]clientConstructor{
	"ApiClient":        ApiClient,
	"ControlAPIClient": ControlAPIClient,
}

func idleTimeoutTestClient(
	t *testing.T,
	newClient clientConstructor,
	timeout time.Duration,
	handler http.HandlerFunc,
) *AuthenticatedClient {
	t.Helper()
	idleTimeout := responseIdleTimeout
	responseIdleTimeout = timeout
	t.Cleanup(func() { responseIdleTimeout = idleTimeout })
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	viper.Set("server-url", server.URL)
	t.Cleanup(viper.Reset)
	savedTestServer(t, server.URL, false)

	api, err := newClient("token")
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func download(
	api *AuthenticatedClient,
	params *operations.DownloadFileParams,
) (string, error) {
	var contents bytes.Buffer
	params.SetWorkflowIDOrName("analysis")
	params.SetFileName("result.txt")
	_, err := api.Operations.DownloadFile(params, nil, &contents)
	return contents.String(), err
}

// downloadWithIdleTimeout downloads a file from a fake server through the API
// client, with no overall deadline and a short idle timeout.
func downloadWithIdleTimeout(
	t *testing.T,
	timeout time.Duration,
	handler http.HandlerFunc,
) (string, error) {
	t.Helper()
	api := idleTimeoutTestClient(t, ApiClient, timeout, handler)
	return download(api, operations.NewDownloadFileParams())
}

func stall(r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(10 * time.Second):
	}
}

func TestAPIClientFailsStalledResponses(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			"before headers",
			func(w http.ResponseWriter, r *http.Request) {
				stall(r)
			},
		},
		{
			"during body",
			func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("partial"))
				w.(http.Flusher).Flush()
				stall(r)
			},
		},
	} {
		for clientName, newClient := range apiClients {
			t.Run(clientName+" "+testCase.name, func(t *testing.T) {
				api := idleTimeoutTestClient(
					t, newClient, 100*time.Millisecond, testCase.handler,
				)
				started := time.Now()
				_, err := download(api, operations.NewDownloadFileParams())
				var stalledError *ResponseStalledError
				if !errors.As(err, &stalledError) {
					t.Fatalf("expected stalled response error, got %v", err)
				}
				if stalledError.Timeout != 100*time.Millisecond {
					t.Errorf(
						"unexpected stall timeout %s",
						stalledError.Timeout,
					)
				}
				if elapsed := time.Since(started); elapsed > 5*time.Second {
					t.Errorf("stalled response failed only after %s", elapsed)
				}
			})
		}
	}
}

func TestStreamingHTTPClientFailsStalledUploads(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			"before headers",
			func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				stall(r)
			},
		},
		{
			"during body",
			func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"message":`))
				w.(http.Flusher).Flush()
				stall(r)
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			idleTimeout := responseIdleTimeout
			responseIdleTimeout = 100 * time.Millisecond
			t.Cleanup(func() { responseIdleTimeout = idleTimeout })
			server := httptest.NewTLSServer(testCase.handler)
			t.Cleanup(server.Close)
			viper.Set("server-url", server.URL)
			t.Cleanup(viper.Reset)
			savedTestServer(t, server.URL, false)

			httpClient, serverURL, err := StreamingHTTPClient()
			if err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			response, err := httpClient.Post(
				serverURL.String()+"/api/workflows/analysis/workspace",
				"application/octet-stream",
				strings.NewReader("contents"),
			)
			if err == nil {
				_, err = io.ReadAll(response.Body)
				response.Body.Close()
			}
			var stalledError *ResponseStalledError
			if !errors.As(err, &stalledError) {
				t.Fatalf("expected stalled response error, got %v", err)
			}
			if elapsed := time.Since(started); elapsed > 5*time.Second {
				t.Errorf("stalled upload failed only after %s", elapsed)
			}
		})
	}
}

func TestAPIClientsHaveNoOverallDeadline(t *testing.T) {
	setServerURL(t, "https://reana.example")
	for clientName, newClient := range apiClients {
		api, err := newClient("token")
		if err != nil {
			t.Fatal(err)
		}
		if api.httpClient.Timeout != 0 {
			t.Errorf(
				"%s has an overall deadline of %s",
				clientName,
				api.httpClient.Timeout,
			)
		}
	}
}

func TestAPIClientsIgnoreGeneratedRequestTimeouts(t *testing.T) {
	for clientName, newClient := range apiClients {
		t.Run(clientName, func(t *testing.T) {
			api := idleTimeoutTestClient(
				t,
				newClient,
				time.Minute,
				func(w http.ResponseWriter, r *http.Request) {
					time.Sleep(200 * time.Millisecond)
					w.Header().Set("Content-Type", "application/octet-stream")
					_, _ = w.Write([]byte("complete"))
				},
			)
			contents, err := download(
				api,
				operations.NewDownloadFileParams().
					WithTimeout(20*time.Millisecond),
			)
			if err != nil {
				t.Fatal(err)
			}
			if contents != "complete" {
				t.Fatalf("unexpected download contents %q", contents)
			}
		})
	}
}

// slowReader returns one byte at a time, each after a pause.
type slowReader struct {
	remaining int
	pause     time.Duration
}

func (reader *slowReader) Read(buffer []byte) (int, error) {
	if reader.remaining == 0 {
		return 0, io.EOF
	}
	time.Sleep(reader.pause)
	reader.remaining--
	buffer[0] = '.'
	return 1, nil
}

func TestIdleTimeoutTransportCountsRequestBodyAsProgress(t *testing.T) {
	// Each pause is shorter than the idle timeout, but sending the whole
	// request body takes several times longer.
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_, _ = w.Write(body)
		}),
	)
	defer server.Close()
	httpClient := &http.Client{
		Transport: &idleTimeoutTransport{
			transport: http.DefaultTransport,
			timeout:   300 * time.Millisecond,
		},
	}
	request, err := http.NewRequest(
		http.MethodPost,
		server.URL,
		&slowReader{remaining: 6, pause: 100 * time.Millisecond},
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := httpClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "......" {
		t.Fatalf("unexpected response %q", body)
	}
}

func TestAPIClientAllowsSlowResponsesThatKeepSendingData(t *testing.T) {
	// Each pause is shorter than the idle timeout, but the whole response
	// takes several times longer.
	contents, err := downloadWithIdleTimeout(
		t,
		200*time.Millisecond,
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			for range 8 {
				_, _ = w.Write([]byte("."))
				w.(http.Flusher).Flush()
				time.Sleep(80 * time.Millisecond)
			}
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if contents != "........" {
		t.Fatalf("unexpected download contents %q", contents)
	}
}

func TestAPIClientRestartsIdleTimeoutWhenHeadersArrive(t *testing.T) {
	// Each wait is shorter than the idle timeout, but together they are
	// longer, so the wait for the body must start again after the headers.
	contents, err := downloadWithIdleTimeout(
		t,
		600*time.Millisecond,
		func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(390 * time.Millisecond)
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			time.Sleep(390 * time.Millisecond)
			_, _ = w.Write([]byte("complete"))
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if contents != "complete" {
		t.Fatalf("unexpected download contents %q", contents)
	}
}

// dueWatchdog returns a watchdog whose wait has run out, so its timer callback
// is due. Its own timer is far away and does not interfere with the test.
func dueWatchdog(t *testing.T, parent context.Context) (*idleWatchdog, *bool) {
	t.Helper()
	cancelled := false
	watchdog := newIdleWatchdog(parent, time.Hour, func() { cancelled = true })
	t.Cleanup(watchdog.stop)
	watchdog.deadline = time.Now().Add(-time.Second)
	return watchdog, &cancelled
}

func TestIdleWatchdogCancelsWhenDue(t *testing.T) {
	watchdog, cancelled := dueWatchdog(t, context.Background())
	watchdog.fire()
	var stalledError *ResponseStalledError
	if !*cancelled ||
		!errors.As(watchdog.explain(context.Canceled), &stalledError) {
		t.Fatal("expected a due watchdog to cancel and report a stall")
	}
}

func TestIdleWatchdogIgnoresTimerAfterProgress(t *testing.T) {
	// Data arrives just as the timer fires.
	watchdog, cancelled := dueWatchdog(t, context.Background())
	watchdog.progress()
	watchdog.fire()
	if *cancelled {
		t.Fatal("expected data that arrived in time to keep the request")
	}
}

func TestIdleWatchdogDoesNotExpireAfterStop(t *testing.T) {
	watchdog, cancelled := dueWatchdog(t, context.Background())
	watchdog.stop()
	watchdog.fire()
	resetError := errors.New("connection reset by peer")
	if *cancelled || watchdog.explain(resetError) != resetError {
		t.Fatal("expected a stopped watchdog to keep the original error")
	}
}

func TestIdleTimeoutBodyFailsWhenResponseEndsAfterStall(t *testing.T) {
	// The server ends the response normally after the client has given up.
	watchdog, _ := dueWatchdog(t, context.Background())
	watchdog.fire()
	body := &idleTimeoutBody{
		body:     io.NopCloser(strings.NewReader("partial")),
		watchdog: watchdog,
		cancel:   func() {},
	}
	_, err := io.ReadAll(body)
	var stalledError *ResponseStalledError
	if !errors.As(err, &stalledError) {
		t.Fatalf("expected stalled response error, got %v", err)
	}
}

func TestIdleWatchdogKeepsErrorsOfEndedParentContext(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	cancelParent()
	watchdog, _ := dueWatchdog(t, parent)
	watchdog.fire()
	for _, err := range []error{context.Canceled, io.EOF} {
		if got := watchdog.explain(err); got != context.Canceled {
			t.Fatalf("expected the parent context error, got %v", got)
		}
	}
}
