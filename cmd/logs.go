/*
This file is part of REANA.
Copyright (C) 2022, 2024, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"bytes"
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

// logsFollowFinalStatuses are the statuses after which a workflow or a job
// produces no more logs, so that following them stops.
var logsFollowFinalStatuses = append(
	slices.Clone(config.WorkflowCompletedStatuses),
	"deleted",
)

// logsReply struct that contains the reply of the server with the logs of a
// workflow.
type logsReply struct {
	WorkflowID      string `json:"workflow_id"`
	LiveLogsEnabled bool   `json:"live_logs_enabled"`
	Logs            logs   `json:"logs"`
}

// logs struct that contains the logs of a workflow. Null values decode as
// empty strings, which the output treats as missing.
type logs struct {
	WorkflowLogs   string                      `json:"workflow_logs"`
	JobLogs        []jobLogItem                `json:"job_logs"`
	ServiceLogs    map[string][]serviceLogItem `json:"service_logs"`
	EngineSpecific json.RawMessage             `json:"engine_specific"`
}

// serviceLogItem struct that contains a single component's log within a service.
type serviceLogItem struct {
	Component string `json:"component"`
	Content   string `json:"content"`
}

// jobLogItem struct that contains the log information of a job.
type jobLogItem struct {
	ID             string `json:"id"`
	JobName        string `json:"job_name"`
	ComputeBackend string `json:"compute_backend"`
	BackendJobID   string `json:"backend_job_id"`
	DockerImg      string `json:"docker_img"`
	Cmd            string `json:"cmd"`
	Status         string `json:"status"`
	Logs           string `json:"logs"`
	StartedAt      string `json:"started_at"`
	FinishedAt     string `json:"finished_at"`
}

// detail returns the job detail that a logs filter key names.
func (job jobLogItem) detail(key string) string {
	switch key {
	case "compute_backend":
		return job.ComputeBackend
	case "docker_img":
		return job.DockerImg
	case "status":
		return job.Status
	}
	return ""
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
			// Following shows the latest logs, which no page may hold.
			for _, flag := range []string{"page", "size"} {
				if o.follow && cmd.Flags().Changed(flag) {
					return validator.NewUsageError(fmt.Errorf(
						"--follow and --%s cannot be used together",
						flag,
					))
				}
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

// errLiveLogsDisabled reports that the server does not record live logs.
var errLiveLogsDisabled = errors.New("live logs are not enabled")

// stepWithoutJobError reports a followed step that has no job.
type stepWithoutJobError struct {
	step string
}

func (e stepWithoutJobError) Error() string {
	return "no job was found for step " + e.step
}

// followLogsErrorMessage returns the message that explains why the logs
// cannot be followed, or "" for other errors.
func followLogsErrorMessage(err error) string {
	var stepWithoutJob stepWithoutJobError
	switch {
	case errors.Is(err, errLiveLogsDisabled):
		return "Live logs are not enabled. " +
			"Please rerun the command without the --follow flag."
	case errors.As(err, &stepWithoutJob):
		return fmt.Sprintf(
			"No job was found for step %s. Check the step name, "+
				"or try again once the step has started.",
			stepWithoutJob.step,
		)
	}
	return ""
}

// followLogs follows the logs of a running workflow or job.
func (r *logsCommandRunner) followLogs(
	logsParams *operations.GetWorkflowLogsParams,
	cmd *cobra.Command,
	steps []string,
) error {
	stepLength := len(steps)
	var step, previousLogs, previousJobID string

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
		newLogs, jobID, status, err := r.getLogsWithStatus(
			step,
			logsParams,
			workflowStatusParams,
		)
		if message := followLogsErrorMessage(err); message != "" {
			displayer.DisplayMessage(message, displayer.Error, false, cmd)
			return config.ErrEmpty
		}
		if err != nil {
			return err
		}

		// A new job of the step, such as a retry, starts its own logs.
		if jobID != previousJobID {
			previousLogs = ""
			previousJobID = jobID
		}
		fmt.Fprint(cmd.OutOrStdout(), strings.TrimPrefix(newLogs, previousLogs))

		if slices.Contains(logsFollowFinalStatuses, status) {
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

// getLogsWithStatus retrieves the logs and status of a workflow, or of the
// latest job of a step, together with the UUID of that job.
func (r *logsCommandRunner) getLogsWithStatus(
	step string,
	logsParams *operations.GetWorkflowLogsParams,
	workflowStatusParams *operations.GetWorkflowStatusParams,
) (string, string, string, error) {
	workflowLogs, err := r.getLogs(logsParams)
	if err != nil {
		return "", "", "", err
	}

	if step != "" {
		job := findJobByStep(workflowLogs.JobLogs, step)
		if job == nil {
			return "", "", "", stepWithoutJobError{step: step}
		}
		return job.Logs, job.ID, job.Status, nil
	}

	statusResponse, err := r.api.Operations.GetWorkflowStatus(
		workflowStatusParams,
		nil,
	)
	if err != nil {
		return "", "", "", err
	}

	return workflowLogs.WorkflowLogs, "", statusResponse.GetPayload().Status, nil
}

// getLogsReplyBody retrieves the reply of the server with the logs of a
// workflow, as the server sent it, whatever its size.
func (r *logsCommandRunner) getLogsReplyBody(
	logsParams *operations.GetWorkflowLogsParams,
) ([]byte, error) {
	var body []byte
	_, err := r.api.Operations.GetWorkflowLogs(
		logsParams,
		nil,
		client.KeepLogsReplyBody(&body),
	)
	return body, err
}

// decodeLogsReply decodes the reply of the server with the logs of a
// workflow.
func decodeLogsReply(body []byte) (logsReply, error) {
	var reply logsReply
	err := json.Unmarshal(body, &reply)
	return reply, err
}

// getLogs retrieves the logs of a workflow.
func (r *logsCommandRunner) getLogs(
	logsParams *operations.GetWorkflowLogsParams,
) (logs, error) {
	body, err := r.getLogsReplyBody(logsParams)
	if err != nil {
		return logs{}, err
	}
	reply, err := decodeLogsReply(body)
	if err != nil {
		return logs{}, err
	}
	if r.options.follow && !reply.LiveLogsEnabled {
		return logs{}, errLiveLogsDisabled
	}
	return reply.Logs, nil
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
	body, err := r.getLogsReplyBody(logsParams)
	if err != nil {
		return err
	}

	if r.options.jsonOutput {
		// Filter the reply as the server sent it, so that JSON output keeps
		// all its values, including those that the client does not know yet.
		reply, err := datautils.DecodeJSONObject(body)
		if err != nil {
			return err
		}
		if err := filterJobLogs(reply, filters); err != nil {
			return err
		}
		return displayer.DisplayJsonOutput(reply, cmd.OutOrStdout())
	}

	reply, err := decodeLogsReply(body)
	if err != nil {
		return err
	}
	reply.Logs.JobLogs = filterJobLogItems(reply.Logs.JobLogs, filters)
	displayHumanFriendlyLogs(cmd, reply, steps)
	return nil
}

// findJobByStep returns the most recently created job of a step, or nil if
// the step has no job. Several jobs share a step name when a step is
// retried, scattered or fanned out; the server lists jobs in creation order,
// so the latest one is the last.
func findJobByStep(jobs []jobLogItem, step string) *jobLogItem {
	for i := len(jobs) - 1; i >= 0; i-- {
		if jobs[i].JobName == step {
			return &jobs[i]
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

	err = filters.ValidateValuesIgnoringCase(
		"compute_backend",
		config.ReanaComputeBackendKeys,
	)
	if err != nil {
		return filters, err
	}

	return filters, nil
}

// jobLogMatches reports whether a job matches the filters that the client
// applies, given a function that returns the job detail of a filter key. The
// server applies the step filter itself.
func jobLogMatches(
	filters filterer.Filters,
	detail func(key string) string,
) bool {
	for _, filterKey := range filters.SingleFilterKeys {
		filterValue, _ := filters.GetSingle(filterKey)
		if filterValue == "" {
			continue
		}
		if filterKey == "compute_backend" {
			filterValue = config.ReanaComputeBackends[strings.ToLower(filterValue)]
		}
		if detail(filterKey) != filterValue {
			return false
		}
	}
	return true
}

// filterJobLogs removes the jobs that do not match the filters from the
// logs reply of the server, keeping all values of the other jobs.
func filterJobLogs(reply map[string]any, filters filterer.Filters) error {
	workflowLogs, ok := reply["logs"].(map[string]any)
	if !ok {
		return errors.New("logs reply has no logs object")
	}
	jobLogs, ok := workflowLogs["job_logs"].([]any)
	if !ok {
		return errors.New("logs reply has no list of job logs")
	}
	kept := make([]any, 0, len(jobLogs))
	for _, jobLogValue := range jobLogs {
		jobLog, _ := jobLogValue.(map[string]any)
		if jobLogMatches(filters, func(key string) string {
			value, _ := jobLog[key].(string)
			return value
		}) {
			kept = append(kept, jobLogValue)
		}
	}
	workflowLogs["job_logs"] = kept
	return nil
}

// filterJobLogItems returns the jobs that match the filters.
func filterJobLogItems(
	jobs []jobLogItem,
	filters filterer.Filters,
) []jobLogItem {
	kept := make([]jobLogItem, 0, len(jobs))
	for _, job := range jobs {
		if jobLogMatches(filters, job.detail) {
			kept = append(kept, job)
		}
	}
	return kept
}

// indentJSON indents a JSON value by two spaces, keeping the order of its
// fields and its values as the server sent them, with strings unescaped as
// the Python client prints them.
func indentJSON(value json.RawMessage) string {
	var indented bytes.Buffer
	if err := json.Indent(&indented, value, "", "  "); err != nil {
		return string(value)
	}
	return string(datautils.UnescapeJSONStrings(indented.Bytes()))
}

// displayHumanFriendlyLogs displays the logs in a human friendly way.
func displayHumanFriendlyLogs(
	cmd *cobra.Command,
	reply logsReply,
	steps []string,
) {
	logs := reply.Logs
	if logs.WorkflowLogs != "" {
		displayLogHeader(cmd, "Workflow engine logs")
		cmd.Println(logs.WorkflowLogs)
	}

	if !datautils.IsEmptyJSON(logs.EngineSpecific) {
		displayLogHeader(cmd, "Engine internal logs")
		cmd.Println(indentJSON(logs.EngineSpecific))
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
			displayer.WriteMessage(
				"Service: "+serviceName,
				displayer.Info,
				false,
				cmd.OutOrStdout(),
			)
			for _, entry := range logs.ServiceLogs[serviceName] {
				component := entry.Component
				if component == "" {
					component = "unknown"
				}
				displayer.WriteDetail(
					cmd.OutOrStdout(),
					"Component",
					component,
				)
				if entry.Content != "" {
					displayer.WriteDetail(cmd.OutOrStdout(), "Logs", "")
					cmd.Println(entry.Content)
				} else {
					msg := fmt.Sprintf(
						"Component %s emitted no logs.",
						component,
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
		for _, jobItem := range logs.JobLogs {
			jobNameOrId := jobItem.ID
			if jobItem.JobName != "" {
				jobNameOrId = jobItem.JobName
			}
			displayer.WriteMessage(
				"Step: "+jobNameOrId,
				displayer.Info,
				false,
				cmd.OutOrStdout(),
			)

			displayLogItem(cmd, reply.WorkflowID, "Workflow ID")
			displayLogItem(cmd, jobItem.ComputeBackend, "Compute backend")
			displayLogItem(cmd, jobItem.BackendJobID, "Job ID")
			displayLogItem(cmd, jobItem.DockerImg, "Docker image")
			displayLogItem(cmd, jobItem.Cmd, "Command")
			if statusColor, ok := displayer.JobStatusToColor[jobItem.Status]; ok {
				displayLogItem(cmd, jobItem.Status, "Status", statusColor)
			} else {
				displayLogItem(cmd, jobItem.Status, "Status")
			}
			displayLogItem(cmd, jobItem.StartedAt, "Started")
			displayLogItem(cmd, jobItem.FinishedAt, "Finished")

			if jobItem.Logs != "" {
				displayer.WriteDetail(cmd.OutOrStdout(), "Logs", "")
				cmd.Println(jobItem.Logs)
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

// displayLogItem displays an optional detail of a job if it is not empty,
// with its value coloured with valueColors if given.
func displayLogItem(
	cmd *cobra.Command,
	item string,
	title string,
	valueColors ...text.Color,
) {
	if item == "" {
		return
	}
	displayer.WriteDetail(cmd.OutOrStdout(), title, item, valueColors...)
}

// displayLogHeader displays a header for a group of logs represented by title.
func displayLogHeader(cmd *cobra.Command, title string) {
	cmd.Println()
	displayer.WriteMessage(title, displayer.Info, false, cmd.OutOrStdout())
}
