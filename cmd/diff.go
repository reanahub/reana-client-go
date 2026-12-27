/*
This file is part of REANA.
Copyright (C) 2022, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/displayer"

	"github.com/jedib0t/go-pretty/v6/text"

	"github.com/spf13/cobra"
)

const diffDesc = `
Show diff between two workflows.

The ` + "``diff``" + ` command allows to compare two workflows, the workflow_a and
workflow_b, which must be provided as arguments. The output will show the
difference in workflow run parameters, the generated files, the logs, etc.

Examples:

	$ reana-client diff myanalysis.42 myotheranalysis.43

	$ reana-client diff myanalysis.42 myotheranalysis.43 --brief
`

type diffOptions struct {
	token     string
	workflowA string
	workflowB string
	brief     bool
	unified   int
}

// newDiffCmd creates a command to show diff between two workflows.
func newDiffCmd() *cobra.Command {
	o := &diffOptions{}

	cmd := &cobra.Command{
		Use:   "diff",
		Short: "Show diff between two workflows.",
		Long:  diffDesc,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.workflowA = args[0]
			o.workflowB = args[1]
			return o.run(cmd)
		},
	}

	f := cmd.Flags()
	f.StringVarP(
		&o.token,
		"access-token",
		"t",
		"",
		"Access token of the current user.",
	)
	f.BoolVarP(
		&o.brief,
		"brief",
		"q",
		false,
		`If not set, differences in the contents of the
files in the two workspaces are shown.`,
	)
	f.IntVarP(
		&o.unified,
		"unified",
		"u",
		5,
		"Sets number of context lines for workspace diff output (alias: -U).",
	)
	// pflag supports only one shorthand per flag. This hidden shadow flag
	// shares o.unified with --unified; Changed("unified") does not detect -U.
	f.IntVarP(
		&o.unified,
		"unified-uppercase",
		"U",
		5,
		"Alias for --unified.",
	)
	f.Lookup("unified-uppercase").Hidden = true

	return cmd
}

func (o *diffOptions) run(cmd *cobra.Command) error {
	diffParams := operations.NewGetWorkflowDiffParams()
	diffParams.SetWorkflowIDOrNamea(o.workflowA)
	diffParams.SetWorkflowIDOrNameb(o.workflowB)
	diffParams.SetBrief(&o.brief)
	contextLines := fmt.Sprintf("%d", o.unified)
	diffParams.SetContextLines(&contextLines)

	api, err := client.ApiClient(o.token)
	if err != nil {
		return err
	}
	diffResp, err := api.Operations.GetWorkflowDiff(diffParams, nil)
	if err != nil {
		return err
	}

	err = displayDiffPayload(cmd, diffResp.Payload)
	if err != nil {
		return err
	}

	return nil
}

func displayDiffPayload(
	cmd *cobra.Command,
	p *operations.GetWorkflowDiffOKBody,
) error {
	if len(p.ReanaSpecification) != 0 {
		equalSpecification := true
		for _, section := range diffSections(p.ReanaSpecification) {
			lines := p.ReanaSpecification[section]
			if len(lines) == 0 {
				continue
			}
			equalSpecification = false
			if section == "workflow" {
				section = "specification"
			}
			displayer.PrintColorable(
				fmt.Sprintf(
					"%s Differences in workflow %s\n",
					config.LeadingMark,
					section,
				),
				cmd.OutOrStdout(),
				text.FgYellow,
				text.Bold,
			)
			printDiff(lines, cmd.OutOrStdout())
		}
		if equalSpecification {
			displayer.PrintColorable(
				fmt.Sprintf(
					"%s No differences in REANA specifications.\n",
					config.LeadingMark,
				),
				cmd.OutOrStdout(),
				text.FgYellow,
				text.Bold,
			)
		}
		cmd.Println() // Separation line
	}

	if p.WorkspaceListing != nil && *p.WorkspaceListing != "" {
		// Keep empty lines, dropping only the end of the last line.
		workspaceDiff := strings.Split(
			strings.TrimSuffix(*p.WorkspaceListing, "\n"),
			"\n",
		)

		displayer.PrintColorable(
			fmt.Sprintf(
				"%s Differences in workflow workspace\n",
				config.LeadingMark,
			),
			cmd.OutOrStdout(),
			text.FgYellow,
			text.Bold,
		)
		printDiff(workspaceDiff, cmd.OutOrStdout())
	}

	return nil
}

// diffSections returns the sections of a specification diff in the order of
// display: alphabetically, with the workflow section last.
func diffSections(specificationDiff map[string][]string) []string {
	sections := make([]string, 0, len(specificationDiff))
	for section := range specificationDiff {
		sections = append(sections, section)
	}
	slices.SortFunc(sections, func(a, b string) int {
		if (a == "workflow") != (b == "workflow") {
			if a == "workflow" {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	return sections
}

func printDiff(lines []string, out io.Writer) {
	for _, line := range lines {
		lineColor := text.Reset
		switch {
		case strings.HasPrefix(line, "@"):
			lineColor = text.FgCyan
		case strings.HasPrefix(line, "-"):
			lineColor = text.FgRed
		case strings.HasPrefix(line, "+"):
			lineColor = text.FgGreen
		}
		if lineColor == text.Reset {
			fmt.Fprintln(out, line)
			continue
		}

		displayer.PrintColorable(line, out, lineColor)
		fmt.Fprintln(out)
	}
}
