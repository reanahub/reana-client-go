/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package client

import (
	"bytes"
	"io"

	"github.com/go-openapi/runtime"

	"github.com/reanahub/reana-client-go/pkg/serverreply"
)

// ServerError is an error reply of the REANA server, with what the server says
// about it. Newer servers may answer with statuses that the client's OpenAPI
// specification does not declare, or with replies that are not JSON, for
// example from a proxy; the message is shown to the user in every case. The
// error returned by the generated client stays available through Unwrap, and
// the HTTP status also when the reply cannot be decoded.
type ServerError struct {
	Err     error
	Message string
	Status  int
}

func (e *ServerError) Error() string {
	return e.Message
}

func (e *ServerError) Unwrap() error {
	return e.Err
}

// HTTPStatus returns the HTTP status of the server reply.
func (e *ServerError) HTTPStatus() int {
	return e.Status
}

// bufferedResponse keeps the body of an error reply, so that the generated
// reader can decode it and the message can still be shown afterwards.
type bufferedResponse struct {
	runtime.ClientResponse
	body []byte
}

func (response *bufferedResponse) Body() io.ReadCloser {
	return io.NopCloser(bytes.NewReader(response.body))
}

// serverErrorReader reads the replies of an operation, and adds what the
// server says to the errors of unsuccessful ones.
func serverErrorReader(
	reader runtime.ClientResponseReader,
) runtime.ClientResponseReader {
	return runtime.ClientResponseReaderFunc(
		func(response runtime.ClientResponse, consumer runtime.Consumer) (any, error) {
			if response.Code() >= 200 && response.Code() < 300 {
				return reader.ReadResponse(response, consumer)
			}
			// Keep the whole reply for the generated reader, within the
			// limit of other API replies.
			body, err := io.ReadAll(
				io.LimitReader(response.Body(), maxAPIResponseBytes+1),
			)
			if err != nil {
				return nil, err
			}
			if len(body) > maxAPIResponseBytes {
				return nil, ErrResponseTooLarge
			}
			buffered := &bufferedResponse{ClientResponse: response, body: body}
			result, err := reader.ReadResponse(buffered, consumer)
			if err == nil {
				return result, nil
			}
			return result, &ServerError{
				Err:    err,
				Status: response.Code(),
				Message: serverreply.Message(
					response.Code(), response.Message(), body,
				),
			}
		},
	)
}
