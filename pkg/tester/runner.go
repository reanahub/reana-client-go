/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package tester

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reanahub/reana-client-go/pkg/auth"

	gherkin "github.com/cucumber/gherkin/go/v42"
	messages "github.com/cucumber/messages/go/v34"
)

// FeatureFileError identifies malformed Gherkin input.
type FeatureFileError struct {
	Path string
	Err  error
}

func (e *FeatureFileError) Error() string {
	return fmt.Sprintf(
		"unexpected error during parsing or compiling of the test file %q: %v",
		e.Path,
		e.Err,
	)
}

func (e *FeatureFileError) Unwrap() error {
	return e.Err
}

// lineScanner gives the parser the lines of a feature file, like the
// scanner of gherkin.ParseGherkinDocument, but without its 64 KiB limit on
// the length of a line.
type lineScanner struct {
	scanner *bufio.Scanner
	line    int
}

func (s *lineScanner) Scan() (*gherkin.Line, bool, error) {
	if !s.scanner.Scan() {
		if err := s.scanner.Err(); err != nil {
			return nil, false, err
		}
		s.line++
		return &gherkin.Line{LineNumber: s.line, AtEof: true}, true, nil
	}
	s.line++
	text := s.scanner.Text()
	return &gherkin.Line{
		LineText:        text,
		LineNumber:      s.line,
		TrimmedLineText: strings.TrimLeft(text, " \t"),
	}, false, nil
}

// parseGherkinDocument parses a feature file like
// gherkin.ParseGherkinDocument, but accepts lines of any length.
func parseGherkinDocument(
	content []byte,
	newID func() string,
) (*messages.GherkinDocument, error) {
	scanner := bufio.NewScanner(bytes.NewReader(content))
	// A line can be as long as the whole file.
	scanner.Buffer(nil, len(content)+1)
	builder := gherkin.NewAstBuilder(newID)
	parser := gherkin.NewParser(builder)
	parser.StopAtFirstError(false)
	matcher := gherkin.NewLanguageMatcher(
		gherkin.DialectsBuiltin(),
		gherkin.DefaultDialect,
	)
	err := parser.Parse(&lineScanner{scanner: scanner}, matcher)
	return builder.GetGherkinDocument(), err
}

// StepDefinitionNotFound identifies an unsupported Gherkin step.
type StepDefinitionNotFound struct {
	Step string
}

func (e *StepDefinitionNotFound) Error() string {
	return fmt.Sprintf("no step definition found for step: %s", e.Step)
}

type stepSkipped struct {
	reason string
}

func (e *stepSkipped) Error() string {
	return e.reason
}

// assertionFailed carries the complete sentence that explains a failed step.
type assertionFailed struct {
	reason string
}

func (e *assertionFailed) Error() string {
	return e.reason
}

func failf(format string, arguments ...any) error {
	return &assertionFailed{reason: fmt.Sprintf(format, arguments...)}
}

type stepHandler func(workflow string, arguments map[string]string) error

type stepDefinition struct {
	stepType messages.PickleStepType
	pattern  *regexp.Regexp
	handler  stepHandler
}

type matchedStep struct {
	definition stepDefinition
	arguments  map[string]string
}

var placeholderPattern = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func newStepDefinition(
	stepType messages.PickleStepType,
	pattern string,
	handler stepHandler,
) stepDefinition {
	var expression strings.Builder
	expression.WriteString("^")
	last := 0
	for _, location := range placeholderPattern.FindAllStringSubmatchIndex(
		pattern,
		-1,
	) {
		expression.WriteString(regexp.QuoteMeta(pattern[last:location[0]]))
		expression.WriteString("(?P<")
		expression.WriteString(pattern[location[2]:location[3]])
		expression.WriteString(">(?s:.+?))")
		last = location[1]
	}
	expression.WriteString(regexp.QuoteMeta(pattern[last:]))
	expression.WriteString("$")
	return stepDefinition{
		stepType: stepType,
		pattern:  regexp.MustCompile(expression.String()),
		handler:  handler,
	}
}

func stepText(step *messages.PickleStep) string {
	text := step.Text
	if step.Argument != nil && step.Argument.DocString != nil {
		text += ` "` + step.Argument.DocString.Content + `"`
	}
	return text
}

func matchStep(
	step *messages.PickleStep,
	definitions []stepDefinition,
) (matchedStep, error) {
	text := stepText(step)
	for _, definition := range definitions {
		if definition.stepType != step.Type {
			continue
		}
		matches := definition.pattern.FindStringSubmatch(text)
		if matches == nil {
			continue
		}
		arguments := make(map[string]string)
		for index, name := range definition.pattern.SubexpNames() {
			if index > 0 && name != "" {
				arguments[name] = matches[index]
			}
		}
		return matchedStep{
			definition: definition,
			arguments:  arguments,
		}, nil
	}
	return matchedStep{}, &StepDefinitionNotFound{Step: text}
}

// ParseAndRun parses a Gherkin file and evaluates each scenario in order.
func ParseAndRun(
	featureFilePath,
	workflow string,
	dataFetcher DataFetcher,
) (string, []Result, error) {
	// Read the whole file first: the parser does not handle read errors.
	content, err := os.ReadFile(featureFilePath)
	if err != nil {
		return "", nil, err
	}
	if !utf8.Valid(content) {
		return "", nil, &fs.PathError{
			Op:   "read",
			Path: featureFilePath,
			Err:  errors.New("invalid UTF-8"),
		}
	}

	idGenerator := &messages.Incrementing{}
	document, err := parseGherkinDocument(content, idGenerator.NewId)
	if err != nil {
		return "", nil, &FeatureFileError{Path: featureFilePath, Err: err}
	}
	if document.Feature == nil {
		return "", nil, &FeatureFileError{
			Path: featureFilePath,
			Err:  errors.New("feature is missing"),
		}
	}

	pickles := gherkin.Pickles(
		*document,
		featureFilePath,
		idGenerator.NewId,
	)
	definitions := stepDefinitions(dataFetcher)
	matches := make(map[*messages.PickleStep]matchedStep)
	for _, pickle := range pickles {
		for _, step := range pickle.Steps {
			matched, err := matchStep(step, definitions)
			if err != nil {
				return "", nil, err
			}
			matches[step] = matched
		}
	}

	featureName := document.Feature.Name
	results := make([]Result, 0, len(pickles))
	for _, pickle := range pickles {
		result := Result{
			Scenario:  pickle.Name,
			Status:    Passed,
			Feature:   featureName,
			CheckedAt: time.Now().UTC(),
		}
		for _, step := range pickle.Steps {
			matched := matches[step]
			err := matched.definition.handler(workflow, matched.arguments)
			if err == nil {
				continue
			}
			if auth.IsAuthenticationError(err) {
				return "", nil, err
			}
			var skipped *stepSkipped
			if errors.As(err, &skipped) {
				result.Status = Skipped
				result.ErrorLog = skipped.Error()
				break
			}
			result.Status = Failed
			result.FailedTestcase = stepText(step)
			result.ErrorLog = err.Error()
			break
		}
		results = append(results, result)
	}
	return featureName, results, nil
}
