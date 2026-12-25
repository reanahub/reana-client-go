/*
This file is part of REANA.
Copyright (C) 2022, 2023, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/auth"
	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/datautils"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/filterer"
	"github.com/reanahub/reana-client-go/pkg/formatter"
	"github.com/reanahub/reana-client-go/pkg/validator"
	"github.com/reanahub/reana-client-go/pkg/workflows"

	"github.com/go-gota/gota/dataframe"
	"github.com/go-gota/gota/series"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const listFormatFlagDesc = `Format output according to column titles or column
values. Use <columm_name>=<column_value> format.
E.g. display workflow with failed status and named test_workflow
--format status=failed,name=test_workflow.`

const listFilterFlagDesc = `Filter workflow that contains certain filtering
criteria. Use --filter
<columm_name>=<column_value> pairs. Available
filters are 'name' and 'status'.`

const listDesc = `List all workflows and sessions.

The ` + "``list``" + ` command lists workflows and sessions. By default, a list of
owned workflows is returned. If you would like to see the list of your open
interactive sessions, you need to pass the ` + "``--sessions``" + ` command-line
option. If you would like to see the list of all workflows, including those
shared with you, you need to pass the ` + "``--shared``" + ` command-line option.

Along with specific user emails, you can pass the following special 
values to the ` + "``--shared-by``" + ` and ` + "``--shared-with``" + ` command-line options:

  - ` + "``--shared-by anybody``" + `: list workflows shared with you by anybody.

  - ` + "``--shared-with anybody``" + `: list your shared workflows exclusively.

  - ` + "``--shared-with nobody``" + `: list your unshared workflows exclusively.

  - ` + "``--shared-with bob@cern.ch``" + `: list workflows shared with bob@cern.ch

Examples:

  $ reana-client list --all

  $ reana-client list --sessions

  $ reana-client list --verbose --bytes

  $ reana-client list --shared

  $ reana-client list --shared-by bob@cern.ch

  $ reana-client list --shared-with anybody
`

type listOptions struct {
	token                string
	serverURL            string
	workflow             string
	listSessions         bool
	formatFilters        []string
	jsonOutput           bool
	showAll              bool
	verbose              bool
	humanReadable        bool
	sortColumn           string
	filters              []string
	includeDuration      bool
	includeProgress      bool
	includeWorkspaceSize bool
	showDeletedRuns      bool
	page                 int64
	size                 int64
	shared               bool
	shared_by            string
	shared_with          string
}

// newListCmd creates a new command for listing workflows and sessions.
func newListCmd() *cobra.Command {
	o := &listOptions{}

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all workflows and sessions.",
		Long:  listDesc,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			o.serverURL = viper.GetString("server-url")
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
		"List all runs of the given workflow.",
	)
	f.BoolVarP(
		&o.listSessions,
		"sessions",
		"s",
		false,
		"List all open interactive sessions.",
	)
	f.StringSliceVar(&o.formatFilters, "format", []string{}, listFormatFlagDesc)
	f.BoolVar(&o.jsonOutput, "json", false, "Get output in JSON format.")
	f.BoolVar(
		&o.showAll,
		"all",
		false,
		"Show all workflows including deleted ones.",
	)
	f.BoolVarP(
		&o.verbose,
		"verbose",
		"v",
		false,
		`Print out extra information: workflow id, user id, disk usage,
progress, duration.`,
	)
	f.BoolVarP(
		&o.humanReadable,
		"human-readable",
		"h",
		false,
		"Show disk size in human readable format.",
	)
	f.StringVar(
		&o.sortColumn,
		"sort",
		"CREATED",
		"Sort the output by specified column.",
	)
	f.StringSliceVar(&o.filters, "filter", []string{}, listFilterFlagDesc)
	f.BoolVar(
		&o.includeDuration,
		"include-duration",
		false,
		`Include the duration of the workflows in seconds.
In case a workflow is in progress, its duration as of now will be shown.`,
	)
	f.BoolVar(
		&o.includeProgress,
		"include-progress",
		false,
		"Include progress information of the workflows.",
	)
	f.BoolVar(
		&o.includeWorkspaceSize,
		"include-workspace-size",
		false,
		"Include size information of the workspace.",
	)
	f.BoolVar(
		&o.showDeletedRuns,
		"show-deleted-runs",
		false,
		"Include deleted workflows in the output.",
	)
	f.Int64Var(
		&o.page,
		"page",
		1,
		"Results page number (to be used with --size).",
	)
	f.Int64Var(
		&o.size,
		"size",
		0,
		"Number of results per page (to be used with --page).",
	)
	f.BoolVar(
		&o.shared,
		"shared",
		false,
		"List all shared (owned and unowned) workflows.",
	)
	f.StringVar(
		&o.shared_by,
		"shared-by",
		"",
		"List workflows shared by the specified user.",
	)
	f.StringVar(
		&o.shared_with,
		"shared-with",
		"",
		"List workflows shared with the specified user.",
	)
	// Remove -h shorthand
	cmd.PersistentFlags().BoolP("help", "", false, "Help for list")

	err := f.SetAnnotation("workflow", "properties", []string{"optional"})
	if err != nil {
		log.Debugf("Failed to set workflow annotation: %s", err.Error())
	}
	return cmd
}

func (o *listOptions) run(cmd *cobra.Command) error {
	if o.shared_by != "" && o.shared_with != "" {
		return validator.NewUsageError(errors.New(
			"please provide either --shared-by or --shared-with, not both",
		))
	}

	var runType string
	if o.listSessions {
		runType = "interactive"
	} else {
		runType = "batch"
	}

	statusFilters, searchFilter, err := parseListFilters(
		o.filters,
		o.showDeletedRuns,
		o.showAll,
	)
	if err != nil {
		return err
	}

	listParams := operations.NewGetWorkflowsParams()
	listParams.SetType(runType)
	listParams.SetVerbose(&o.verbose)
	listParams.SetPage(&o.page)
	listParams.SetWorkflowIDOrName(&o.workflow)
	listParams.SetStatus(statusFilters)
	listParams.SetSearch(&searchFilter)
	if cmd.Flags().Changed("size") {
		listParams.SetSize(&o.size)
	}
	// Don't set these to false because they override the server's verbose flag
	if cmd.Flags().Changed("include-progress") {
		listParams.SetIncludeProgress(&o.includeProgress)
	}
	if cmd.Flags().Changed("include-workspace-size") {
		listParams.SetIncludeWorkspaceSize(&o.includeWorkspaceSize)
	}
	if cmd.Flags().Changed("shared") {
		listParams.SetShared(&o.shared)
	}
	if cmd.Flags().Changed("shared-by") {
		listParams.SetSharedBy(&o.shared_by)
	}
	if cmd.Flags().Changed("shared-with") {
		listParams.SetSharedWith(&o.shared_with)
	}

	api, err := client.ApiClient(o.token)
	if err != nil {
		return err
	}
	listResp, err := api.Operations.GetWorkflows(listParams, nil)
	if err != nil {
		return err
	}

	header := buildListHeader(
		runType,
		o.verbose,
		o.includeWorkspaceSize,
		o.includeProgress,
		o.includeDuration,
		o.shared,
		o.shared_by,
		o.shared_with,
	)
	parsedFormatFilters := formatter.ParseFormatParameters(
		o.formatFilters,
		true,
	)
	err = displayListPayload(
		cmd,
		listResp.Payload,
		header,
		parsedFormatFilters,
		o.serverURL,
		api,
		o.sortColumn,
		o.jsonOutput,
		o.humanReadable,
	)
	if err != nil {
		return err
	}

	return nil
}

// displayListPayload displays the list payload, according to the given header, filters and output format.
func displayListPayload(
	cmd *cobra.Command,
	p *operations.GetWorkflowsOKBody,
	header []string,
	formatFilters []formatter.FormatFilter,
	serverURL string,
	api *client.AuthenticatedClient,
	sortColumn string,
	jsonOutput, humanReadable bool,
) error {
	// Validate user selections before adding any internal dataframe columns.
	if err := formatter.ValidateFormatColumns(formatFilters, header); err != nil {
		return err
	}
	sortColumn = strings.ToLower(sortColumn)
	publicSortColumn := slices.Contains(header, sortColumn)
	// JSON always uses bytes, irrespective of terminal display options.
	humanReadable = humanReadable && !jsonOutput
	var df dataframe.DataFrame
	readableToRaw := make(map[string]int64)
	for _, col := range header {
		colSeries := buildListSeries(col, humanReadable)
		for _, workflow := range p.Items {
			name, runNumber := workflows.GetNameAndRunNumber(workflow.Name)
			progress := workflow.Progress
			if progress == nil {
				progress = &operations.GetWorkflowsOKBodyItemsItems0Progress{}
			}
			var value any

			switch col {
			case "id":
				value = workflow.ID
			case "user":
				value = workflow.User
			case "size":
				rawSize := knownWorkspaceSize(workflow.Size)
				if rawSize == nil {
					break
				}
				if humanReadable {
					if workflow.Size.HumanReadable == nil {
						break
					}
					value = *workflow.Size.HumanReadable
					readableToRaw[value.(string)] = *rawSize
				} else {
					value = int(*rawSize)
				}
			case "progress":
				var finishedJobs, totalJobs int64
				if progress.Finished != nil {
					finishedJobs = progress.Finished.Total
				}
				if progress.Total != nil {
					totalJobs = progress.Total.Total
				}
				value = getProgressField(
					finishedJobs,
				) + "/" + getProgressField(
					totalJobs,
				)
			case "duration":
				var err error
				value, err = workflows.GetDuration(
					progress.RunStartedAt,
					progress.RunFinishedAt,
					progress.RunStoppedAt,
				)
				if err != nil {
					return err
				}
			case "name":
				value = name
			case "run_number":
				value = runNumber
			case "created":
				value = workflow.Created
			case "started":
				value = getOptionalStringField(progress.RunStartedAt)
			case "ended":
				value = getOptionalStringField(progress.RunFinishedAt)
			case "status":
				value = workflow.Status
			case "session_type":
				value = getOptionalStringField(&workflow.SessionType)
			case "session_uri":
				if workflow.SessionURI != "" {
					sessionSecret, err := api.GetInteractiveSessionSecret(
						cmd.Context(),
						workflow.Name,
					)
					if auth.IsAuthenticationError(err) {
						return err
					}
					if err != nil {
						log.Debugf(
							"could not fetch interactive session secret for %q: %v",
							workflow.Name,
							err,
						)
						value = "(unavailable)"
						break
					}
					value, err = formatter.FormatSessionURI(
						serverURL,
						workflow.SessionURI,
						sessionSecret,
					)
					if err != nil {
						return err
					}
				}
			case "session_status":
				value = getOptionalStringField(&workflow.SessionStatus)
			case "shared_by":
				value = workflow.OwnerEmail
			case "shared_with":
				if len(workflow.SharedWith) > 0 {
					value = strings.Join(workflow.SharedWith, ", ")
				}
			}

			colSeries.Append(value)
		}

		df = df.CBind(dataframe.New(colSeries))
	}

	// Keep source-row identities through sorting and filtering so JSON can
	// restore array values that the scalar dataframe cannot represent.
	const sourceRowColumn = "_reana_source_row"
	restoreRecipients := jsonOutput && df.Col("shared_with").Err == nil
	if restoreRecipients {
		indices := make([]int, len(p.Items))
		for i := range indices {
			indices[i] = i
		}
		df = df.Mutate(series.New(indices, series.Int, sourceRowColumn))
		if len(formatFilters) > 0 {
			filters := append([]formatter.FormatFilter{}, formatFilters...)
			formatFilters = append(
				filters,
				formatter.ParseFormatParameters(
					[]string{sourceRowColumn},
					false,
				)...)
		}
	}

	var err error
	if publicSortColumn {
		df, err = formatter.SortDataFrame(
			df,
			sortColumn,
			true,
			readableToRaw,
			humanReadable,
		)
	} else {
		err = fmt.Errorf("column '%s' does not exist", sortColumn)
	}
	if err != nil {
		displayer.DisplayMessage(
			fmt.Sprintf("sort operation was aborted, %s", err),
			displayer.Warning,
			false,
			cmd,
		)
	}
	df, err = formatter.FormatDataFrame(df, formatFilters)
	if err != nil {
		return err
	}

	if jsonOutput {
		rows := df.Maps()
		if restoreRecipients {
			for _, row := range rows {
				if _, selected := row["shared_with"]; selected {
					index := row[sourceRowColumn].(int)
					row["shared_with"] = append(
						[]string{},
						p.Items[index].SharedWith...)
				}
				delete(row, sourceRowColumn)
			}
		}
		err := displayer.DisplayJsonOutput(rows, cmd.OutOrStdout())
		if err != nil {
			return err
		}
	} else {
		data := formatter.DataFrameToStringData(df)
		displayer.DisplayTable(df.Names(), data, cmd.OutOrStdout())
	}

	return nil
}

// buildListHeader builds the header of the list table, according to the given runType and whether to include
// verbose information, workspace size, progress and duration.
func buildListHeader(
	runType string,
	verbose, includeWorkspaceSize, includeProgress, includeDuration bool,
	shared bool,
	shared_by, shared_with string,
) []string {
	headers := map[string][]string{
		"batch": {
			"name",
			"run_number",
			"created",
			"started",
			"ended",
			"status",
		},
		"interactive": {
			"name",
			"run_number",
			"created",
			"session_type",
			"session_uri",
			"session_status",
		},
	}

	header := headers[runType]
	if verbose {
		header = append(header, "id", "user")
	}
	if verbose || includeWorkspaceSize {
		header = append(header, "size")
	}
	if verbose || includeProgress {
		header = append(header, "progress")
	}
	if verbose || includeDuration {
		header = append(header, "duration")
	}
	if shared {
		header = append(header, "shared_with", "shared_by")
	} else {
		if shared_with != "" {
			header = append(header, "shared_with")
		}
		if shared_by != "" {
			header = append(header, "shared_by")
		}
	}

	return header
}

// parseListFilters takes the filter input and returns status filters as a slice and the remaining filters
// as a JSON string, according to whether it should show deleted status.
func parseListFilters(
	filterInput []string,
	showDeletedRuns, showAll bool,
) ([]string, string, error) {
	filters, err := filterer.NewFilters(
		nil,
		config.ListMultiFilters,
		filterInput,
	)
	if err != nil {
		return nil, "", err
	}

	statusFilters := config.GetRunStatuses(showDeletedRuns || showAll)
	err = filters.ValidateValues("status", config.GetRunStatuses(true))
	if err != nil {
		return nil, "", err
	}
	userStatusFilters, err := filters.GetMulti("status")
	if err != nil {
		return nil, "", err
	}
	if len(userStatusFilters) > 0 {
		statusFilters = userStatusFilters
	}

	jsonFilters := datautils.RemoveFromSlice(config.ListMultiFilters, "status")
	searchFilter, err := filters.GetJson(jsonFilters)
	if err != nil {
		return nil, "", err
	}

	return statusFilters, searchFilter, nil
}

// buildListSeries returns a Series of the right type, according to the column name.
func buildListSeries(col string, humanReadable bool) series.Series {
	if col == "duration" || (col == "size" && !humanReadable) {
		return series.New([]int{}, series.Int, col)
	}
	return series.New([]string{}, series.String, col)
}

// getOptionalStringField returns the given string field, if it is not nil or empty, otherwise nil.
func getOptionalStringField(value *string) any {
	if value == nil || *value == "" {
		return nil
	}
	return *value
}

// getProgressField returns the given int value converted to string, if it is not 0, otherwise "-".
func getProgressField(value int64) string {
	if value == 0 {
		return "-"
	}
	return fmt.Sprintf("%d", value)
}

// knownWorkspaceSize returns the workspace size in bytes, or nil when it is
// not known. Older servers send -1 for unknown sizes, newer ones null.
func knownWorkspaceSize(
	size *operations.GetWorkflowsOKBodyItemsItems0Size,
) *int64 {
	if size == nil || size.Raw == nil || *size.Raw == -1 {
		return nil
	}
	return size.Raw
}
