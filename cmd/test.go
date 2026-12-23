/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/reanahub/reana-client-go/client"
	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/tester"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

const testDesc = `
Test workflow execution, based on a given Gherkin file.

Gherkin files can be specified in the reana specification file (reana.yaml),
or by using the ` + "``-n``" + ` option.

The ` + "``test``" + ` command allows for testing of a workflow execution by
assessing whether it meets properties specified in the selected Gherkin files.

Examples:

  $ reana-client test -w myanalysis -n test_analysis.feature

  $ reana-client test -w myanalysis

  $ reana-client test -w myanalysis -n test1.feature -n test2.feature
`

type testOptions struct {
	token     string
	workflow  string
	testFiles []string
}

// newTestCmd creates a command to test a completed workflow run.
func newTestCmd() *cobra.Command {
	o := &testOptions{}
	cmd := &cobra.Command{
		Use:   "test",
		Short: "Test workflow execution.",
		Long:  testDesc,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.run(cmd)
		},
	}

	f := cmd.Flags()
	f.StringArrayVarP(
		&o.testFiles,
		"test-files",
		"n",
		nil,
		"Gherkin file for testing properties of a workflow execution. Overrides files in reana.yaml if provided.",
	)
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
	return cmd
}

// describeTestFileError says why a test file could not be run, or returns
// false for errors that do not concern the test file.
func describeTestFileError(testFile string, err error) (string, bool) {
	var featureFileError *tester.FeatureFileError
	var stepDefinitionNotFound *tester.StepDefinitionNotFound
	var pathError *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("Test file %s not found.", testFile), true
	case errors.As(err, &pathError):
		return fmt.Sprintf("Test file %s cannot be read.", testFile), true
	case errors.As(err, &featureFileError),
		errors.As(err, &stepDefinitionNotFound):
		return fmt.Sprintf(
			"Error parsing feature file %s: %v",
			testFile,
			err,
		), true
	}
	return "", false
}

// isWorkflowNotFound reports whether the server does not know the workflow,
// also when a proxy answers instead. Other errors keep the server's
// explanation, such as a missing role.
func isWorkflowNotFound(err error) bool {
	var notFound *operations.GetWorkflowStatusNotFound
	var serverError *client.ServerError
	return errors.As(err, &notFound) ||
		errors.As(err, &serverError) &&
			serverError.Status == http.StatusNotFound
}

// displayTestError displays a complete sentence as an error and returns the
// error that exits without displaying anything more.
func displayTestError(cmd *cobra.Command, message string) error {
	displayer.DisplayMessage(message, displayer.Error, false, cmd)
	return config.ErrEmpty
}

func (o *testOptions) run(cmd *cobra.Command) error {
	api, err := client.ApiClient(o.token)
	if err != nil {
		return err
	}
	dataFetcher := tester.NewAPIFetcher(api)
	status, err := dataFetcher.Status(o.workflow)
	if err != nil {
		if !isWorkflowNotFound(err) {
			return err
		}
		log.Debug(err)
		return displayTestError(
			cmd,
			fmt.Sprintf("Could not find workflow ``%s``.", o.workflow),
		)
	}
	if status.Status != "finished" {
		return displayTestError(cmd, fmt.Sprintf(
			"``%s`` is %s. It must be finished to run tests.",
			o.workflow,
			status.Status,
		))
	}

	testFiles := o.testFiles
	if len(testFiles) == 0 {
		specification, err := dataFetcher.Specification(o.workflow)
		if err != nil {
			return err
		}
		// An empty list of test files is valid and gives "0 passed".
		testFiles = specification.TestFiles
		if testFiles == nil {
			return displayTestError(
				cmd,
				"No test files specified in reana.yaml and no -n option provided.",
			)
		}
	}

	type failedScenario struct{ testFile, scenario string }
	passed := 0
	skipped := 0
	var failed []failedScenario
	// Name each failed scenario in an error, also before an early exit.
	reportFailedScenarios := func() {
		for _, f := range failed {
			displayer.DisplayMessage(
				fmt.Sprintf(
					"Scenario \"%s\" in %s failed.",
					f.scenario,
					f.testFile,
				),
				displayer.Error,
				false,
				cmd,
			)
		}
	}
	out := cmd.OutOrStdout()
	for _, testFile := range testFiles {
		displayer.DisplayMessage(
			fmt.Sprintf("Testing file %s", testFile),
			displayer.Info,
			false,
			cmd,
		)
		_, results, err := tester.ParseAndRun(
			testFile,
			status.Name,
			dataFetcher,
		)
		if err != nil {
			reportFailedScenarios()
			message, ok := describeTestFileError(testFile, err)
			if !ok {
				return err
			}
			return displayTestError(cmd, message)
		}
		// Failed scenarios are results too, so keep them on stdout.
		for _, result := range results {
			switch result.Status {
			case tester.Failed:
				fmt.Fprintf(out, "Scenario \"%s\" failed.\n", result.Scenario)
				fmt.Fprintf(out, "  Step: %s\n", result.FailedTestcase)
				fmt.Fprintf(out, "  Reason: %s\n", result.ErrorLog)
				failed = append(
					failed,
					failedScenario{testFile, result.Scenario},
				)
			case tester.Skipped:
				fmt.Fprintf(out, "Scenario \"%s\" skipped.\n", result.Scenario)
				skipped++
			default:
				fmt.Fprintf(out, "Scenario \"%s\" passed.\n", result.Scenario)
				passed++
			}
		}
	}

	displayer.DisplayMessage("Test results", displayer.Info, false, cmd)
	// Like pytest, show only the outcomes that occurred.
	var outcomes []string
	for _, outcome := range []struct {
		count int
		name  string
	}{{passed, "passed"}, {len(failed), "failed"}, {skipped, "skipped"}} {
		if outcome.count > 0 {
			outcomes = append(
				outcomes,
				fmt.Sprintf("%d %s", outcome.count, outcome.name),
			)
		}
	}
	if len(outcomes) == 0 {
		outcomes = []string{"0 passed"}
	}
	fmt.Fprintln(out, strings.Join(outcomes, ", "))
	reportFailedScenarios()
	if len(failed) > 0 {
		return config.ErrEmpty
	}
	return nil
}
