/*
This file is part of REANA.
Copyright (C) 2022, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/reanahub/reana-client-go/client/operations"
	"github.com/reanahub/reana-client-go/pkg/auth"
	"github.com/reanahub/reana-client-go/pkg/config"
	"github.com/reanahub/reana-client-go/pkg/displayer"
	"github.com/reanahub/reana-client-go/pkg/errorhandler"
	"github.com/reanahub/reana-client-go/pkg/fileutils"
	"github.com/reanahub/reana-client-go/pkg/validator"
	"github.com/reanahub/reana-client-go/pkg/workflows"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

const uploadDesc = `
Upload files and directories to workspace.

The ` + "``upload``" + ` command allows to upload workflow input files and
directories. The SOURCES argument can be repeated and specifies which files
and directories are to be uploaded, see examples below. The default
behaviour is to upload all input files and directories specified in the
reana.yaml file.

Examples:

  $ reana-client upload -w myanalysis.42

  $ reana-client upload -w myanalysis.42 code/mycode.py
`

type uploadOptions struct {
	token    string
	workflow string
}

// newUploadCmd creates a command to upload files and directories to workspace.
func newUploadCmd() *cobra.Command {
	o := &uploadOptions{}

	cmd := &cobra.Command{
		Use:   "upload",
		Short: "Upload files and directories to workspace.",
		Long:  uploadDesc,
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, path := range args {
				if _, err := os.Stat(path); os.IsNotExist(err) {
					return validator.NewUsageError(fmt.Errorf(
						"invalid value for 'PATHS': '%s' does not exist",
						path,
					))
				}
			}
			return o.run(cmd, args)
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

	return cmd
}

// ignoreFiles list the files in the current directory whose patterns exclude
// files found in the input directories, as in the Python client.
var ignoreFiles = []string{".gitignore", ".reanaignore"}

func (o *uploadOptions) run(cmd *cobra.Command, args []string) error {
	var files []string
	var err error

	if len(args) > 0 {
		// upload files and directories specified in arguments.
		files, err = o.collectFiles(cmd, nil, args, nil)
	} else {
		// upload the files declared in the reana.yaml file.
		var spec *operations.GetWorkflowSpecificationOKBody
		spec, err = workflows.GetWorkflowSpecification(o.token, o.workflow)
		if err != nil {
			return err
		}
		files, err = o.defaultFiles(cmd, spec)
	}
	if err != nil {
		return err
	}

	uploadFailed := false
	for _, file := range files {
		_, err := workflows.UploadFile(o.token, o.workflow, file)
		if auth.IsAuthenticationError(err) {
			return err
		}
		if err != nil {
			uploadFailed = true
			displayer.DisplayMessage(
				fmt.Sprintf(
					"Something went wrong while uploading %s:\n%s",
					file,
					errorhandler.HandleApiError(err),
				),
				displayer.Error,
				false,
				cmd,
			)
			continue
		}
		displayer.DisplayMessage(
			fmt.Sprintf("File %s was successfully uploaded.", file),
			displayer.Success,
			false,
			cmd,
		)
	}
	if uploadFailed {
		return config.ErrEmpty
	}
	return nil
}

// defaultFiles returns the test files, the input files, and the files in the
// input directories that the ignore files do not exclude.
func (o *uploadOptions) defaultFiles(
	cmd *cobra.Command,
	spec *operations.GetWorkflowSpecificationOKBody,
) ([]string, error) {
	inputFiles, inputDirs, err := workflowInputs(spec)
	if err != nil {
		return nil, err
	}
	testFiles, err := workflowTestFiles(spec)
	if err != nil {
		return nil, err
	}
	if err := o.validateInputs(inputFiles, inputDirs); err != nil {
		return nil, err
	}

	declaredFiles := append(append([]string{}, testFiles...), inputFiles...)
	files, err := o.collectFiles(
		cmd,
		nil,
		declaredFiles,
		nil,
	)
	if err != nil || len(inputDirs) == 0 {
		return files, err
	}
	ignores, err := readIgnoreFiles(cmd)
	if err != nil {
		return nil, err
	}
	return o.collectFiles(
		cmd,
		files,
		inputDirs,
		func(path string) bool {
			// Each ignore file is applied on its own, so a negated pattern
			// in one of them does not bring back a file that the other one
			// excludes.
			for _, ignore := range ignores {
				if ignore.Match(path) {
					return true
				}
			}
			return false
		},
	)
}

// readIgnoreFiles returns the patterns of each ignore file found.
func readIgnoreFiles(cmd *cobra.Command) ([]*fileutils.IgnorePatterns, error) {
	var ignores []*fileutils.IgnorePatterns
	for _, name := range ignoreFiles {
		content, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ignores = append(
			ignores,
			fileutils.ParseIgnorePatterns(string(content)),
		)
		displayer.DisplayMessage(
			fmt.Sprintf(
				"Detected %s file. Some files might get ignored.",
				name,
			),
			displayer.Info,
			false,
			cmd,
		)
	}
	return ignores, nil
}

// collectFiles adds the regular files below the input paths to files, except
// those for which ignored returns true. A file is added only once, even when
// it is reached through differently written paths.
func (o *uploadOptions) collectFiles(
	cmd *cobra.Command,
	files []string,
	inputPaths []string,
	ignored func(path string) bool,
) ([]string, error) {
	log.Debugf(
		"Traverse all the input paths to collect files which needs to be uploaded",
	)
	log.Debugf("paths: %s", strings.Join(inputPaths, ", "))
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		seen[filepath.Clean(file)] = true
	}
	for _, dir := range inputPaths {
		err := filepath.Walk(
			dir,
			func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				if !info.IsDir() && ignored != nil && ignored(path) {
					return nil
				}
				// Filter out directories and symlinks
				if !info.Mode().IsRegular() {
					if !info.IsDir() {
						displayer.DisplayMessage(
							fmt.Sprintf("Ignoring symlink %s", path),
							displayer.Info,
							false,
							cmd,
						)
					}
					return nil
				}
				if !seen[filepath.Clean(path)] {
					seen[filepath.Clean(path)] = true
					files = append(files, path)
				}
				return nil
			},
		)
		if err != nil {
			return nil, err
		}
	}
	log.Debugf("Collected files:")
	log.Debugf("files: %s", strings.Join(files, ", "))
	return files, nil
}

func (o *uploadOptions) validateInputs(files, dirs []string) error {
	for _, file := range files {
		pathInfo, err := os.Stat(file)
		if err != nil {
			return err
		}
		if pathInfo.IsDir() {
			return fmt.Errorf("found directory in `inputs.files`: %s", file)
		}
	}
	for _, dir := range dirs {
		pathInfo, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if !pathInfo.IsDir() {
			return fmt.Errorf("found file in `inputs.directories`: %s", dir)
		}
	}
	return nil
}
