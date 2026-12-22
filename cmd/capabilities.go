/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"fmt"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/auth"
)

// workflowSpecificationBundlesCapability is advertised by servers that load and
// validate an uploaded workflow specification bundle themselves. Released
// servers only accept the retired client-serialized JSON protocol and omit it.
const workflowSpecificationBundlesCapability = "workflow-specification-bundles-v1"

// requireSpecificationBundleSupport refuses a server that cannot accept a
// workflow specification bundle.
//
// The capability is read from the unauthenticated ping operation so the check
// works before authentication, and support is decided by the advertised
// capability rather than by comparing version strings. Callers must invoke this
// before gathering, archiving or uploading anything, so an incompatible pairing
// fails with an actionable message instead of a wire-level error mid-transfer.
func requireSpecificationBundleSupport(api *client.API) error {
	response, err := api.Operations.Ping(operations.NewPingParams())
	if err != nil {
		return fmt.Errorf("could not check REANA server capabilities: %w", err)
	}

	payload := response.GetPayload()
	if payload != nil {
		for _, capability := range payload.APICapabilities {
			if capability == workflowSpecificationBundlesCapability {
				return nil
			}
		}
	}

	version := ""
	if payload != nil && payload.ReanaServerVersion != "" {
		version = fmt.Sprintf(" (version %s)", payload.ReanaServerVersion)
	}
	return fmt.Errorf(
		"this reana-client-go %s and the connected REANA server%s do not "+
			"support the same way of uploading workflow specifications "+
			"(missing %q); install a reana-client-go version that matches the "+
			"server, which may be newer or older than this one, or ask the "+
			"administrators of the REANA server which version to use",
		auth.ClientVersion,
		version,
		workflowSpecificationBundlesCapability,
	)
}

// bundleCapableAPIClient returns a control-plane API client only when the
// connected server implements the specification-bundle protocol.
func bundleCapableAPIClient(token string) (*client.API, error) {
	api, err := client.ControlAPIClient(token)
	if err != nil {
		return nil, err
	}
	if err := requireSpecificationBundleSupport(api.API); err != nil {
		return nil, err
	}
	return api.API, nil
}
