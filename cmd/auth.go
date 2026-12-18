/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"time"

	"github.com/reanahub/reana-client-go/pkg/auth"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/validator"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func newLoginCmd() *cobra.Command {
	var serverURL, serverAlias string
	var verifyTLS, noVerifyTLS bool
	var headless bool
	var callbackPort int
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate against REANA Server using OIDC.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if serverURL != "" && serverAlias != "" {
				first, e1 := auth.NormalizeServerURL(serverURL)
				second, e2 := auth.NormalizeServerURL(serverAlias)
				if e1 != nil {
					return e1
				}
				if e2 != nil {
					return e2
				}
				if first != second {
					return validator.NewUsageError(errors.New(
						"--server and --server-url specify different servers",
					))
				}
			}
			if cmd.Flags().Changed("tls-verify") &&
				cmd.Flags().Changed("no-tls-verify") {
				return validator.NewUsageError(errors.New(
					"--tls-verify and --no-tls-verify cannot be used together",
				))
			}
			// An omitted option differs from an explicit 0, which forces
			// an OS-assigned port.
			var explicitCallbackPort *int
			if cmd.Flags().Changed("callback-port") {
				if headless {
					return validator.NewUsageError(errors.New(
						"--headless and --callback-port cannot be used together: " +
							"device login does not use a callback port",
					))
				}
				if callbackPort < 0 || callbackPort > 65535 {
					return validator.NewUsageError(fmt.Errorf(
						"--callback-port must be an integer between 0 and 65535, got %d",
						callbackPort,
					))
				}
				explicitCallbackPort = &callbackPort
			}
			if !headless {
				// Fail before any network request, so that a stale export
				// is reported even when the server cannot be reached.
				if err := auth.CheckRetiredLoopbackPortEnv(); err != nil {
					return err
				}
			}
			manager, err := auth.NewManager()
			if err != nil {
				return err
			}
			if serverAlias != "" {
				serverURL = serverAlias
			}
			if serverURL == "" {
				serverURL = viper.GetString("server-url")
			}
			if serverURL == "" {
				serverURL, err = manager.Store.ActiveServer()
				if err != nil {
					return err
				}
			}
			if serverURL == "" {
				return fmt.Errorf("%s", auth.NoServerMessage)
			}
			normalized, err := auth.NormalizeServerURL(serverURL)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("no-tls-verify") {
				verifyTLS = !noVerifyTLS
			}
			if cmd.Flags().Changed("tls-verify") ||
				cmd.Flags().Changed("no-tls-verify") {
				manager.TLSVerify = &verifyTLS
			}
			status, err := manager.TLSStatus(normalized)
			if err != nil {
				return err
			}
			loginContext, cancel := context.WithTimeout(
				cmd.Context(),
				5*time.Minute,
			)
			defer cancel()
			if headless {
				_, err = manager.LoginDevice(
					loginContext,
					normalized,
					func(prompt auth.DevicePrompt) {
						if prompt.VerificationURIComplete != "" {
							cmd.PrintErrf(
								"Open the following URL to authenticate:\n%s\n",
								prompt.VerificationURIComplete,
							)
							return
						}
						cmd.PrintErrf(
							"Open the following URL to authenticate:\n%s\nCode: %s\n",
							prompt.VerificationURI,
							prompt.UserCode,
						)
					},
				)
			} else {
				_, err = manager.LoginBrowser(loginContext, normalized, explicitCallbackPort, func(authorizationURL string) {
					cmd.PrintErrf("Opening your browser to authenticate. If it does not open automatically, visit:\n%s\n", authorizationURL)
				}, openBrowser)
			}
			if err != nil {
				source := "saved login"
				if cmd.Flags().Changed("server") ||
					cmd.Flags().Changed("server-url") {
					source = "login option"
				}
				return auth.ForServer(normalized, source, err)
			}
			cmd.Printf(
				"Logged in to %s\nTLS verification: %s\n",
				normalized,
				status,
			)
			if status == "disabled" {
				displayer.DisplayMessage(
					auth.TLSDisabledWarning(normalized),
					displayer.Warning,
					false,
					cmd,
				)
			}
			return nil
		},
	}
	cmd.Flags().
		StringVar(&serverURL, "server-url", "", "REANA server URL to authenticate against.")
	cmd.Flags().
		StringVar(&serverAlias, "server", "", "REANA server URL (alias for --server-url).")
	cmd.Flags().
		BoolVar(&verifyTLS, "tls-verify", false, "Verify the server certificate and save the choice.")
	cmd.Flags().
		BoolVar(&noVerifyTLS, "no-tls-verify", false, "Disable certificate verification for this server and save the choice.")
	cmd.Flags().
		BoolVar(&headless, "headless", false, "Use device login instead of opening a local browser.")
	cmd.Flags().
		IntVar(&callbackPort, "callback-port", 0, "Local port for the browser login callback. "+
			"By default the port advertised by the REANA server is used, if any, "+
			"or else a free port selected by the operating system. "+
			"Use 0 to force a free port. "+
			"The identity provider must accept the resulting redirect URI.")
	return cmd
}

func newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Log out from the active REANA Server.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			manager, err := auth.NewManager()
			if err != nil {
				return err
			}
			serverURL, err := manager.Store.ActiveServer()
			if err != nil {
				return err
			}
			warning, err := manager.Logout(cmd.Context(), serverURL)
			if err != nil {
				return err
			}
			if warning != "" {
				displayer.DisplayMessage(warning, displayer.Warning, false, cmd)
			}
			cmd.Printf("Logged out from %s\n", serverURL)
			return nil
		},
	}
}

func openBrowser(target string) error {
	var command string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		command, args = "open", []string{target}
	case "windows":
		command, args = "rundll32", []string{
			"url.dll,FileProtocolHandler",
			target,
		}
	default:
		command, args = "xdg-open", []string{target}
	}
	path, err := exec.LookPath(command)
	if err != nil {
		return fmt.Errorf("could not find browser opener %q: %w", command, err)
	}
	return exec.Command(path, args...).Start()
}
