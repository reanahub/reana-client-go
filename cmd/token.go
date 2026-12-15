/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/pkg/auth"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const tokenDesc = `
Print the access token for the active REANA server.

The ` + "``token``" + ` command prints the access token that the other commands use.
A saved token that is about to expire is refreshed first. To call the REANA
REST API directly, send the token in the ` + "``Authorization: Bearer``" + ` header.

Keep the token private. Anyone who has it can act on your behalf until it
expires.

Examples:

  $ reana-client-go token
`

// newTokenCmd creates a command to print the current access token.
func newTokenCmd() *cobra.Command {
	var token string

	cmd := &cobra.Command{
		Use:   "token",
		Short: "Print the access token for the active REANA server.",
		Long:  tokenDesc,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			accessToken, err := client.AccessToken(cmd.Context(), token)
			if err != nil {
				return auth.ForServer(
					viper.GetString("server-url"),
					"saved login",
					err,
				)
			}
			cmd.Println(accessToken)
			return nil
		},
	}

	cmd.Flags().StringVarP(
		&token,
		"access-token",
		"t",
		"",
		"Access token of the current user.",
	)

	return cmd
}
