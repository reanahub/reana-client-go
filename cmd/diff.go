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

The ` + "``diff``" + ` command compares two workflow runs, workflow_a and workflow_b,
given as arguments. The output shows the differences in their REANA
specifications, including the input parameters given when starting them,
and in the files of their workspaces.

As ` + "``diff``" + ` does, the command exits with 0 when the workflows do not differ,
with 1 when they differ, and with 2 on errors. It also exits with 2 when the
workspaces cannot be compared completely, after showing the differences
found and the reasons as warnings.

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
		Annotations: map[string]string{
			diffExitStatusAnnotation: "",
		},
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
		"Show only which workspace files differ, without their line differences.",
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

	differ, complete := displayDiffPayload(
		cmd,
		diffResp.Payload,
		o.workflowA,
		o.workflowB,
	)
	if differ || !complete {
		// Cobra skips PersistentPostRunE when RunE returns an error, so stop
		// the profiler of the successful comparison here.
		if err := stopProfiler(); err != nil {
			return err
		}
	}
	if !complete {
		// Exit with 2, without a message, after the warnings.
		return config.ErrIncompleteComparison
	}
	if differ {
		// Exit with 1, without a message.
		return config.ErrEmpty
	}
	return nil
}

// workspaceWarnings returns why the workspace comparison of a diff reply is
// incomplete.
func workspaceWarnings(p *operations.GetWorkflowDiffOKBody) []string {
	if p.WorkspaceListing == nil && len(p.WorkspaceWarnings) == 0 {
		return []string{"The workspaces could not be compared."}
	}
	return p.WorkspaceWarnings
}

// displayDiffPayload shows the differences on the standard output and the
// reasons for an incomplete workspace comparison as warnings. It returns
// whether the workflows differ and whether the comparison is complete.
func displayDiffPayload(
	cmd *cobra.Command,
	p *operations.GetWorkflowDiffOKBody,
	workflowA, workflowB string,
) (bool, bool) {
	specificationDiffers := false
	for _, lines := range p.ReanaSpecification {
		if len(lines) != 0 {
			specificationDiffers = true
		}
	}
	workspaceDiffers := p.WorkspaceListing != nil && *p.WorkspaceListing != ""
	warnings := workspaceWarnings(p)

	switch {
	case !specificationDiffers && !workspaceDiffers && len(warnings) == 0:
		cmd.Printf(
			"Workflow runs %s and %s have identical specifications and "+
				"workspaces.\n",
			workflowA,
			workflowB,
		)
	case len(p.ReanaSpecification) != 0 && !specificationDiffers:
		cmd.Println("No differences in REANA specifications.")
	}

	for _, section := range diffSections(p.ReanaSpecification) {
		lines := p.ReanaSpecification[section]
		if len(lines) == 0 {
			continue
		}
		if section == "workflow" {
			section = "specification"
		}
		displayer.WriteMessage(
			"Differences in workflow "+section,
			displayer.Info,
			false,
			cmd.OutOrStdout(),
		)
		printDiff(lines, cmd.OutOrStdout())
	}

	if workspaceDiffers {
		if len(p.ReanaSpecification) != 0 {
			cmd.Println() // Separate the workspace section
		}
		// Keep empty lines, dropping only the end of the last line.
		workspaceDiff := strings.Split(
			strings.TrimSuffix(*p.WorkspaceListing, "\n"),
			"\n",
		)

		displayer.WriteMessage(
			"Differences in workflow workspace",
			displayer.Info,
			false,
			cmd.OutOrStdout(),
		)
		printDiff(workspaceDiff, cmd.OutOrStdout())
	}

	for _, warning := range warnings {
		displayer.WriteMessage(
			warning,
			displayer.Warning,
			false,
			cmd.ErrOrStderr(),
		)
	}
	return specificationDiffers || workspaceDiffers, len(warnings) == 0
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
