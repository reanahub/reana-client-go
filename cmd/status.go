/*
This file is part of REANA.
Copyright (C) 2022, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"fmt"
	"strings"

	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/formatter"
	"github.com/reanahub/reana-client-go/pkg/workflows"

	"golang.org/x/exp/slices"

	"github.com/go-gota/gota/dataframe"
	"github.com/go-gota/gota/series"

	"github.com/spf13/cobra"
)

const statusDesc = `
Get status of a workflow.

The ` + "``status``" + ` command allow to retrieve status of a workflow. The status
can be created, queued, running, failed, etc. You can increase verbosity or
filter retrieved information by passing appropriate command-line options.

Examples:

  $ reana-client status -w myanalysis.42

  $ reana-client status -w myanalysis.42 -v --json
`

const statusFormatFlagDesc = `Format output by displaying only certain columns.
E.g. --format name,status.`

type statusOptions struct {
	token           string
	workflow        string
	formatFilters   []string
	jsonOutput      bool
	verbose         bool
	includeDuration bool
}

// newStatusCmd creates a command to get status of a workflow.
func newStatusCmd() *cobra.Command {
	o := &statusOptions{}

	cmd := &cobra.Command{
		Use:   "status",
		Short: "Get status of a workflow.",
		Long:  statusDesc,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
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
	f.StringVarP(
		&o.workflow,
		"workflow",
		"w",
		"",
		"Name or UUID of the workflow. Overrides value of REANA_WORKON environment variable.",
	)
	f.StringSliceVar(
		&o.formatFilters,
		"format",
		[]string{},
		statusFormatFlagDesc,
	)
	f.BoolVar(&o.jsonOutput, "json", false, "Get output in JSON format.")
	f.BoolVarP(
		&o.verbose,
		"verbose",
		"v",
		false,
		"Set status information verbosity.",
	)
	f.BoolVar(
		&o.includeDuration,
		"include-duration",
		false,
		`Include the duration of the workflows in seconds.
In case a workflow is in progress, its duration as of now will be shown.`,
	)

	return cmd
}

func (o *statusOptions) run(cmd *cobra.Command) error {
	payload, err := workflows.GetStatus(o.token, o.workflow)
	if err != nil {
		return err
	}

	header := buildStatusHeader(
		o.verbose,
		o.includeDuration,
		payload.Progress,
		payload.Status,
	)
	parsedFormatFilters := formatter.ParseFormatParameters(
		o.formatFilters,
		true,
	)
	// Columns shown only when the workflow has their values.
	optionalColumns := []string{"started", "ended", "progress"}
	if o.verbose {
		optionalColumns = append(optionalColumns, "command")
	}
	err = displayStatusPayload(
		cmd,
		payload,
		header,
		parsedFormatFilters,
		optionalColumns,
		o.jsonOutput,
	)
	if err != nil {
		return err
	}

	return nil
}

// displayStatusPayload displays the status payload, according to the given header, filters and output format.
func displayStatusPayload(
	cmd *cobra.Command,
	p *operations.GetWorkflowStatusOKBody,
	header []string,
	filters []formatter.FormatFilter,
	optionalColumns []string,
	jsonOutput bool,
) error {
	var df dataframe.DataFrame
	for _, col := range header {
		colSeries := buildStatusSeries(col)
		name, runNumber := workflows.GetNameAndRunNumber(p.Name)
		var value any

		switch col {
		case "name":
			value = name
		case "run_number":
			value = runNumber
		case "created":
			value = p.Created
		case "status":
			value = p.Status
		case "progress":
			value = getStatusProgress(p.Progress)
		case "started":
			value = *p.Progress.RunStartedAt
		case "ended":
			value = *p.Progress.RunFinishedAt
		case "id":
			value = p.ID
		case "user":
			value = p.User
		case "command":
			value = getStatusCommand(p.Progress)
		case "duration":
			var err error
			value, err = workflows.GetDuration(
				p.Progress.RunStartedAt,
				p.Progress.RunFinishedAt,
				p.Progress.RunStoppedAt,
			)
			if err != nil {
				return err
			}
		}

		colSeries.Append(value)
		df = df.CBind(dataframe.New(colSeries))
	}

	presentFilters, rowsMatch, err := formatter.SplitOptionalFormatFilters(
		filters,
		df.Names(),
		optionalColumns,
	)
	if err != nil {
		return err
	}
	if len(filters) > 0 && len(presentFilters) == 0 {
		// Every selected column is absent: the row has none of them.
		rows := []map[string]any{}
		if rowsMatch {
			rows = append(rows, map[string]any{})
		}
		if jsonOutput {
			return displayer.DisplayJsonOutput(rows, cmd.OutOrStdout())
		}
		return nil
	}
	df, err = formatter.FormatDataFrame(df, presentFilters)
	if err != nil {
		return err
	}
	if !rowsMatch {
		df = df.Subset([]int{})
	}

	if jsonOutput {
		err := displayer.DisplayJsonOutput(df.Maps(), cmd.OutOrStdout())
		if err != nil {
			return err
		}
	} else {
		data := formatter.DataFrameToStringData(df)
		displayer.DisplayTable(df.Names(), data, cmd.OutOrStdout())
	}

	return nil
}

// buildStatusHeader builds the header of the status table, according to whether to include
// verbose information and additional headers.
func buildStatusHeader(
	verbose bool,
	includeDuration bool,
	progress *operations.GetWorkflowStatusOKBodyProgress,
	status string,
) []string {
	headers := []string{"name", "run_number", "created"}

	includeProgress := progress.Total != nil
	hasRunStarted := slices.Contains(
		[]string{"running", "finished", "failed", "stopped"},
		status,
	)
	includeStarted := progress.RunStartedAt != nil
	includeEnded := progress.RunFinishedAt != nil
	includeCommand := progress.CurrentCommand != nil ||
		progress.CurrentStepName != nil

	if hasRunStarted && includeStarted {
		headers = append(headers, "started")
		if includeEnded {
			headers = append(headers, "ended")
		}
	}
	headers = append(headers, "status")
	if includeProgress {
		headers = append(headers, "progress")
	}
	if verbose {
		headers = append(headers, "id", "user")
		if includeCommand {
			headers = append(headers, "command")
		}
	}
	if verbose || includeDuration {
		headers = append(headers, "duration")
	}
	return headers
}

// getStatusProgress formats the progress of the workflow as finished/total.
func getStatusProgress(
	progress *operations.GetWorkflowStatusOKBodyProgress,
) any {
	var totalJobs, finishedJobs int64
	if progress.Total != nil {
		totalJobs = progress.Total.Total
	}
	if progress.Finished != nil {
		finishedJobs = progress.Finished.Total
	}
	if totalJobs > 0 {
		return fmt.Sprintf("%d/%d", finishedJobs, totalJobs)
	}
	return "-/-"
}

// getStatusCommand gets the current command of the workflow.
// If the command isn't available, it returns the current step name.
func getStatusCommand(
	progress *operations.GetWorkflowStatusOKBodyProgress,
) string {
	if progress.CurrentCommand == nil {
		return *progress.CurrentStepName
	}
	currentCmd := *progress.CurrentCommand
	if strings.HasPrefix(currentCmd, "bash -c \"cd ") {
		commaIdx := strings.Index(currentCmd, ";")
		currentCmd = currentCmd[commaIdx+2 : len(currentCmd)-2]
	}
	return currentCmd
}

// buildStatusSeries returns a Series of the right type, according to the column name.
func buildStatusSeries(col string) series.Series {
	if col == "duration" {
		return series.New([]int{}, series.Int, col)
	}
	return series.New([]string{}, series.String, col)
}
