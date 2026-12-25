/*
This file is part of REANA.
Copyright (C) 2022, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/datautils"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/filterer"
	"github.com/reanahub/reana-client-go/pkg/validator"

	"github.com/jedib0t/go-pretty/v6/text"

	"github.com/spf13/cobra"
	"golang.org/x/exp/slices"
)

const logsDesc = `
Get workflow logs.

The ` + "``logs``" + ` command allows to retrieve logs of a running workflow.

Examples:

$ reana-client logs -w myanalysis.42

$ reana-client logs -w myanalysis.42 --json

$ reana-client logs -w myanalysis.42 --filter status=running

$ reana-client logs -w myanalysis.42 --filter step=myfit --follow
`

const logsFilterFlagDesc = `Filter job logs to include only those steps that
match certain filtering criteria. Use --filter
name=value pairs. Available filters are
compute_backend, docker_img, status and step.`

// logsFollowMinInterval is the minimum interval between log polling.
const logsFollowMinInterval = 1

// logsFollowDefautlInterval is the default interval between log polling.
const logsFollowDefautlInterval = 10

// logs struct that contains the logs of a workflow.
// Pointers used for nullable values
type logs struct {
	WorkflowLogs   *string                     `json:"workflow_logs"`
	JobLogs        map[string]jobLogItem       `json:"job_logs"`
	ServiceLogs    map[string][]serviceLogItem `json:"service_logs"`
	EngineSpecific *string                     `json:"engine_specific"`
}

// serviceLogItem struct that contains a single component's log within a service.
type serviceLogItem struct {
	Component string `json:"component"`
	Content   string `json:"content"`
}

// jobLogItem struct that contains the log information of a job.
type jobLogItem struct {
	WorkflowUuid   string  `json:"workflow_uuid"`
	JobName        string  `json:"job_name"`
	ComputeBackend string  `json:"compute_backend"`
	BackendJobId   string  `json:"backend_job_id"`
	DockerImg      string  `json:"docker_img"`
	Cmd            string  `json:"cmd"`
	Status         string  `json:"status"`
	Logs           string  `json:"logs"`
	StartedAt      *string `json:"started_at"`
	FinishedAt     *string `json:"finished_at"`
}

// logsOptions struct that contains the options of the logs command.
type logsOptions struct {
	token      string
	workflow   string
	jsonOutput bool
	filters    []string
	page       int64
	size       int64
	follow     bool
	interval   int64
}

// logsCommandRunner struct that executes logs command.
type logsCommandRunner struct {
	api     *client.API
	options *logsOptions
}

// newLogsCmd creates a command to get workflow logs.
func newLogsCmd() *cobra.Command {
	o := &logsOptions{}

	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Get workflow logs.",
		Long:  logsDesc,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if o.jsonOutput && o.follow {
				return validator.NewUsageError(errors.New(
					"--json and --follow cannot be used together",
				))
			}
			api, err := client.ApiClient(o.token)
			if err != nil {
				return err
			}
			runner := newLogsCommandRunner(api.API, o)
			return runner.run(cmd)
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
	f.BoolVar(&o.jsonOutput, "json", false, "Get output in JSON format.")
	f.StringSliceVar(&o.filters, "filter", []string{}, logsFilterFlagDesc)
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
		"Size of results per page (to be used with --page).",
	)
	f.BoolVar(
		&o.follow,
		"follow",
		false,
		"Follow the logs of a running workflow or job (similar to tail -f).",
	)
	f.Int64VarP(
		&o.interval,
		"interval",
		"i",
		logsFollowDefautlInterval,
		fmt.Sprintf(
			"Sleep time in seconds between log polling if log following is enabled. [default=%d]",
			logsFollowDefautlInterval,
		),
	)

	return cmd
}

// newLogsCommandRunner creates a new logs command runner.
func newLogsCommandRunner(
	api *client.API,
	options *logsOptions,
) *logsCommandRunner {
	return &logsCommandRunner{api: api, options: options}
}

// run executes the logs command.
func (r *logsCommandRunner) run(cmd *cobra.Command) error {
	r.validateOptions(cmd)

	filters, err := parseLogsFilters(r.options.filters)
	if err != nil {
		return err
	}
	steps, err := filters.GetMulti("step")
	if err != nil {
		return err
	}

	logsParams := operations.NewGetWorkflowLogsParams()
	logsParams.SetWorkflowIDOrName(r.options.workflow)
	logsParams.SetPage(&r.options.page)
	logsParams.SetSteps(steps)
	if cmd.Flags().Changed("size") {
		logsParams.SetSize(&r.options.size)
	}

	if r.options.follow {
		return r.followLogs(logsParams, cmd, steps)
	}

	return r.retrieveLogs(filters, logsParams, cmd, steps)
}

// followLogs follows the logs of a running workflow or job.
func (r *logsCommandRunner) followLogs(
	logsParams *operations.GetWorkflowLogsParams,
	cmd *cobra.Command,
	steps []string,
) error {
	stepLength := len(steps)
	var step, previousLogs string

	if stepLength > 0 {
		step = steps[0]
	}

	if stepLength > 1 {
		displayer.DisplayMessage(
			"Only one step can be followed at a time, ignoring additional steps.",
			displayer.Warning,
			false,
			cmd,
		)
		logsParams.SetSteps([]string{step})
	}

	workflowStatusParams := operations.NewGetWorkflowStatusParams()
	workflowStatusParams.SetWorkflowIDOrName(r.options.workflow)

	for {
		newLogs, status, err := r.getLogsWithStatus(
			step,
			logsParams,
			workflowStatusParams,
		)
		if err != nil {
			return err
		}

		fmt.Fprint(cmd.OutOrStdout(), strings.TrimPrefix(newLogs, previousLogs))

		if slices.Contains(config.WorkflowCompletedStatuses, status) {
			subject := "Workflow"
			if stepLength > 0 {
				subject = "Job"
			}
			displayer.DisplayMessage(
				fmt.Sprintf(
					"%s has completed, you might want to rerun the command without the --follow flag.",
					subject,
				),
				displayer.Info,
				false,
				cmd,
			)
			return nil
		}

		time.Sleep(time.Duration(r.options.interval) * time.Second)
		previousLogs = newLogs
	}
}

// getData retrieves logs and status of a workflow or a job.
func (r *logsCommandRunner) getLogsWithStatus(
	step string,
	logsParams *operations.GetWorkflowLogsParams,
	workflowStatusParams *operations.GetWorkflowStatusParams,
) (string, string, error) {
	workflowLogs, err := r.getLogs(logsParams)
	if err != nil {
		return "", "", err
	}

	if step != "" {
		job := findJobByStep(workflowLogs.JobLogs, step)
		if job == nil {
			return "", "", fmt.Errorf("step %s not found", step)
		}
		return job.Logs, job.Status, nil
	}

	statusResponse, err := r.api.Operations.GetWorkflowStatus(
		workflowStatusParams,
		nil,
	)
	if err != nil {
		return "", "", err
	}

	return *workflowLogs.WorkflowLogs, statusResponse.GetPayload().Status, nil
}

// getLogsDocument retrieves the logs document of a workflow, as the server
// sent it.
func (r *logsCommandRunner) getLogsDocument(
	logsParams *operations.GetWorkflowLogsParams,
) (string, error) {
	logsResp, err := r.api.Operations.GetWorkflowLogs(logsParams, nil)
	if err != nil {
		return "", err
	}
	if r.options.follow && !logsResp.GetPayload().LiveLogsEnabled {
		return "", fmt.Errorf(
			"live logs are not enabled, please rerun the command without the --follow flag",
		)
	}
	return logsResp.GetPayload().Logs, nil
}

// getLogs retrieves logs of a workflow and unmarshals data into logs structure.
func (r *logsCommandRunner) getLogs(
	logsParams *operations.GetWorkflowLogsParams,
) (logs, error) {
	var workflowLogs logs
	document, err := r.getLogsDocument(logsParams)
	if err != nil {
		return workflowLogs, err
	}
	err = json.Unmarshal([]byte(document), &workflowLogs)
	return workflowLogs, err
}

// validateOptions validates the options of the logs command.
func (r *logsCommandRunner) validateOptions(streams displayer.Streams) {
	if r.options.interval < logsFollowMinInterval {
		displayer.DisplayMessage(
			fmt.Sprintf(
				"Interval must be greater than or equal to %d, using default interval (%d s).",
				logsFollowMinInterval,
				logsFollowDefautlInterval,
			),
			displayer.Warning,
			false,
			streams,
		)
		r.options.interval = logsFollowDefautlInterval
	}
}

// retrieveLogs retrieves and prints logs of a workflow.
func (r *logsCommandRunner) retrieveLogs(
	filters filterer.Filters,
	logsParams *operations.GetWorkflowLogsParams,
	cmd *cobra.Command,
	steps []string,
) error {
	if !r.options.jsonOutput && !hasJobLogFilters(filters) {
		workflowLogs, err := r.getLogs(logsParams)
		if err != nil {
			return err
		}
		displayHumanFriendlyLogs(cmd, workflowLogs, steps)
		return nil
	}

	document, err := r.getLogsDocument(logsParams)
	if err != nil {
		return err
	}
	// Filter the document as the server sent it, so that JSON output keeps
	// all its values, including those that the client does not know yet.
	logsDocument, err := datautils.DecodeJSONObject([]byte(document))
	if err != nil {
		return err
	}
	filterJobLogs(logsDocument, filters)

	if r.options.jsonOutput {
		return displayer.DisplayJsonOutput(logsDocument, cmd.OutOrStdout())
	}

	filteredDocument, err := json.Marshal(logsDocument)
	if err != nil {
		return err
	}
	var workflowLogs logs
	if err := json.Unmarshal(filteredDocument, &workflowLogs); err != nil {
		return err
	}
	displayHumanFriendlyLogs(cmd, workflowLogs, steps)
	return nil
}

// findJobByStep returns the job whose JobName matches step, or nil
// if no entry matches. When several jobs share the same step name
// (scatter and parallel steps in yadage/cwl, snakemake fan-outs,
// retried jobs all produce many Job rows under one job_name), the
// one with the lowest map key is returned so the choice is stable
// across calls; ranging over a Go map directly would yield a
// non-deterministic entry.
func findJobByStep(items map[string]jobLogItem, step string) *jobLogItem {
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if items[k].JobName == step {
			item := items[k]
			return &item
		}
	}
	return nil
}

// parseLogsFilters parses a list of filters in the format 'filter=value', for the 'logs' command.
// Returns an error if any of the given filters are not valid.
func parseLogsFilters(filterInput []string) (filterer.Filters, error) {
	filters, err := filterer.NewFilters(
		config.LogsSingleFilters,
		config.LogsMultiFilters,
		filterInput,
	)
	if err != nil {
		return filters, err
	}

	err = filters.ValidateValues("status", config.GetRunStatuses(true))
	if err != nil {
		return filters, err
	}

	// Compute backend names are case-insensitive, as in the Python client,
	// so that the names shown in the logs (e.g. "Kubernetes") are accepted.
	computeBackend, err := filters.GetSingle("compute_backend")
	if err != nil {
		return filters, err
	}
	if computeBackend != "" {
		err = filters.AddFilter("compute_backend=" + strings.ToLower(computeBackend))
		if err != nil {
			return filters, err
		}
	}

	err = filters.ValidateValues(
		"compute_backend",
		config.ReanaComputeBackendKeys,
	)
	if err != nil {
		return filters, err
	}

	return filters, nil
}

// hasJobLogFilters reports whether the client filters the job logs; the
// server applies the step filter itself.
func hasJobLogFilters(filters filterer.Filters) bool {
	for _, filterKey := range filters.SingleFilterKeys {
		if filterValue, _ := filters.GetSingle(filterKey); filterValue != "" {
			return true
		}
	}
	return false
}

// filterJobLogs removes the job logs of a logs document that do not match
// the given filters.
func filterJobLogs(logsDocument map[string]any, filters filterer.Filters) {
	jobLogs, _ := logsDocument["job_logs"].(map[string]any)
	for jobLogKey, jobLogValue := range jobLogs {
		jobLog, _ := jobLogValue.(map[string]any)
		for _, filterKey := range filters.SingleFilterKeys {
			filterValue, _ := filters.GetSingle(filterKey)
			if filterKey == "compute_backend" {
				filterValue = config.ReanaComputeBackends[strings.ToLower(filterValue)]
			}
			if value, _ := jobLog[filterKey].(string); filterValue != "" &&
				value != filterValue {
				delete(jobLogs, jobLogKey)
				break
			}
		}
	}
}

// displayHumanFriendlyLogs displays the logs in a human friendly way.
func displayHumanFriendlyLogs(cmd *cobra.Command, logs logs, steps []string) {
	if logs.WorkflowLogs != nil && *logs.WorkflowLogs != "" {
		displayLogHeader(cmd, "Workflow engine logs")
		cmd.Println(*logs.WorkflowLogs)
	}

	if logs.EngineSpecific != nil && *logs.EngineSpecific != "" {
		displayLogHeader(cmd, "Engine internal logs")
		cmd.Println(*logs.EngineSpecific)
	}

	serviceNames := make([]string, 0, len(logs.ServiceLogs))
	for serviceName, entries := range logs.ServiceLogs {
		if len(entries) > 0 {
			serviceNames = append(serviceNames, serviceName)
		}
	}
	sort.Strings(serviceNames)
	if len(serviceNames) > 0 {
		displayLogHeader(cmd, "Service logs")
		for _, serviceName := range serviceNames {
			displayer.PrintColorable(
				fmt.Sprintf(
					"%s Service: %s\n",
					config.LeadingMark,
					serviceName,
				),
				cmd.OutOrStdout(),
				text.Bold,
				text.FgYellow,
			)
			for _, entry := range logs.ServiceLogs[serviceName] {
				displayer.PrintColorable(
					fmt.Sprintf(
						"%s Component: %s\n",
						config.LeadingMark,
						entry.Component,
					),
					cmd.OutOrStdout(),
					text.FgYellow,
				)
				if entry.Content != "" {
					displayer.PrintColorable(
						fmt.Sprintf("%s Logs:\n", config.LeadingMark),
						cmd.OutOrStdout(),
						text.FgYellow,
					)
					cmd.Println(entry.Content)
				} else {
					msg := fmt.Sprintf(
						"Component %s emitted no logs.",
						entry.Component,
					)
					// Part of the log report, so keep it on stdout.
					displayer.WriteMessage(
						msg,
						displayer.Info,
						false,
						cmd.OutOrStdout(),
					)
				}
			}
		}
	}

	if len(steps) > 0 {
		var returnedStepNames, missingStepNames []string
		for _, jobItem := range logs.JobLogs {
			returnedStepNames = append(returnedStepNames, jobItem.JobName)
		}

		for _, step := range steps {
			if !slices.Contains(returnedStepNames, step) {
				missingStepNames = append(missingStepNames, step)
			}
		}

		if len(missingStepNames) > 0 {
			errMsg := fmt.Sprintf(
				"The logs of step(s) %s were not found, check for spelling mistakes in the step names",
				strings.Join(missingStepNames, ","),
			)
			displayer.DisplayMessage(
				errMsg,
				displayer.Error,
				false,
				cmd,
			)
		}
	}

	if len(logs.JobLogs) > 0 {
		displayLogHeader(cmd, "Job logs")
		for jobId, jobItem := range logs.JobLogs {
			jobNameOrId := jobId
			if jobItem.JobName != "" {
				jobNameOrId = jobItem.JobName
			}
			displayer.PrintColorable(
				fmt.Sprintf("%s Step: %s\n", config.LeadingMark, jobNameOrId),
				cmd.OutOrStdout(),
				text.Bold,
				displayer.JobStatusToColor[jobItem.Status],
			)

			displayLogItem(
				cmd,
				&jobItem.WorkflowUuid,
				"Workflow ID",
				jobItem.Status,
			)
			displayLogItem(cmd, &jobItem.ComputeBackend,
				"Compute backend", jobItem.Status)
			displayLogItem(cmd, &jobItem.BackendJobId, "Job ID", jobItem.Status)
			displayLogItem(
				cmd,
				&jobItem.DockerImg,
				"Docker image",
				jobItem.Status,
			)
			displayLogItem(cmd, &jobItem.Cmd, "Command", jobItem.Status)
			displayLogItem(cmd, &jobItem.Status, "Status", jobItem.Status)
			displayLogItem(cmd, jobItem.StartedAt, "Started", jobItem.Status)
			displayLogItem(cmd, jobItem.FinishedAt, "Finished", jobItem.Status)

			if jobItem.Logs != "" {
				logsItem := "\n" + jobItem.Logs // break line after title
				displayLogItem(cmd, &logsItem, "Logs", jobItem.Status)
			} else {
				msg := fmt.Sprintf("Step %s emitted no logs.", jobNameOrId)
				// Part of the log report, so keep it on stdout.
				displayer.WriteMessage(
					msg,
					displayer.Info,
					false,
					cmd.OutOrStdout(),
				)
			}
		}
	}
}

// displayLogItem displays an optional log item if it is not nil or an empty string.
// The title is displayed according to the color associated with the job's status.
func displayLogItem(cmd *cobra.Command, item *string, title, status string) {
	if item == nil || *item == "" {
		return
	}
	displayer.PrintColorable(
		fmt.Sprintf("%s %s: ", config.LeadingMark, title),
		cmd.OutOrStdout(),
		displayer.JobStatusToColor[status],
	)
	cmd.Println(*item)
}

// displayLogHeader displays a header for a group of logs represented by title.
func displayLogHeader(cmd *cobra.Command, title string) {
	displayer.PrintColorable(
		fmt.Sprintf("\n%s %s\n", config.LeadingMark, title),
		cmd.OutOrStdout(),
		text.Bold,
		text.FgYellow,
	)
}
