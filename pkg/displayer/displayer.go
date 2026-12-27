/*
This file is part of REANA.
Copyright (C) 2022, 2025, 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

// Package displayer gives utility functions to display messages, tables, amongst others.
package displayer

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/reanahub/reana-client-go/pkg/config"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"golang.org/x/term"
)

// MessageType represents a type of message to be displayed (e.g. success and error).
type MessageType int

const (
	Success MessageType = iota
	Warning
	Error
	Info
)

// String returns the label of the MessageType, such as "Warning".
func (m MessageType) String() string {
	return []string{"Success", "Warning", "Error", "Info"}[m]
}

// Color returns the colour of the label or arrow of the MessageType.
func (m MessageType) Color() text.Color {
	return []text.Color{text.Reset, text.FgYellow, text.FgRed, text.FgBlue}[m]
}

// IsTerminal reports whether out is a terminal. Tests can replace it.
var IsTerminal = func(out io.Writer) bool {
	file, ok := out.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

// ColourDisabled reports whether NO_COLOR asks for output without colour,
// whatever its value.
func ColourDisabled() bool {
	return os.Getenv("NO_COLOR") != ""
}

// Style returns str with the given colours when out is a terminal, unless
// NO_COLOR is set.
func Style(out io.Writer, str string, colorOptions ...text.Color) string {
	if ColourDisabled() || !IsTerminal(out) {
		return str
	}
	return text.Colors(colorOptions).Sprint(str)
}

// JobStatusToColor Maps the different job status to a matching color. Can be used with PrintColorable.
var JobStatusToColor = map[string]text.Color{
	"failed":   text.FgRed,
	"finished": text.FgGreen,
	"running":  text.FgCyan,
}

// ResourceHealthToColor Maps a resource health to a matching color. Can be used with PrintColorable.
var ResourceHealthToColor = map[string]text.Color{
	"healthy":  text.FgGreen,
	"warning":  text.FgYellow,
	"critical": text.FgRed,
}

// DisplayTable takes a header and the respective rows, and formats them in a table.
// Instead of writing to stdout, it uses the provided io.Writer.
func DisplayTable[T any](header []string, rows [][]T, out io.Writer) {
	// Convert to table.Row type
	rowList := make([]table.Row, len(rows))
	for i, row := range rows {
		tableRow := make(table.Row, len(row))
		for j, cell := range row {
			tableRow[j] = cell
		}
		rowList[i] = tableRow
	}

	headerRow := make(table.Row, len(header))
	for i, h := range header {
		headerRow[i] = h
	}

	t := table.NewWriter()
	t.SetOutputMirror(out)
	t.AppendHeader(headerRow)
	t.AppendRows(rowList)

	t.Style().Options.DrawBorder = false
	t.Style().Options.SeparateHeader = false
	t.Style().Box.PaddingLeft = ""
	t.Style().Box.PaddingRight = ""
	t.Style().Box.MiddleVertical = "   "
	var columnConfig []table.ColumnConfig
	for i := range header {
		columnConfig = append(columnConfig, table.ColumnConfig{
			Number:      i + 1,
			Align:       text.AlignLeft,
			AlignHeader: text.AlignLeft,
		})
	}
	t.SetColumnConfigs(columnConfig)
	t.Render()
}

// DisplayJsonOutput displays the given output in a JSON format. The output should be compatible with json.Marshal.
// Instead of writing to stdout, it uses the provided io.Writer.
// The JSON is indented by two spaces, and characters such as "&" and "<" are
// kept as they are. Map keys are sorted alphabetically by encoding/json.
func DisplayJsonOutput(output any, out io.Writer) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		return fmt.Errorf("failed to display json output:\n%w", err)
	}
	return nil
}

// Streams are the standard output and standard error of a command, such as
// a *cobra.Command, so that tests can capture each of them separately.
type Streams interface {
	OutOrStdout() io.Writer
	ErrOrStderr() io.Writer
}

// DisplayMessage displays a message according to its type. Notes (Info)
// are "==>" headings that say what is happening; only their first line is
// bold. Success messages are regular lines with the results, indented under
// the heading above them if asked. Warnings and errors start with "Warning:"
// and "Error:".
//
// Success messages go to standard output. Errors, warnings and notes go to
// standard error, so that they do not mix with the results that programs
// read.
func DisplayMessage(
	message string,
	messageType MessageType,
	indented bool,
	streams Streams,
) {
	out := streams.ErrOrStderr()
	if messageType == Success {
		out = streams.OutOrStdout()
	}
	WriteMessage(message, messageType, indented, out)
}

// WriteMessage writes a message like DisplayMessage, but to the given writer
// whatever its type. Use it only for messages that are part of the results
// of a command, such as the notes of a log report.
func WriteMessage(
	message string,
	messageType MessageType,
	indented bool,
	out io.Writer,
) {
	switch messageType {
	case Info:
		title, body, hasBody := strings.Cut(message, "\n")
		line := Style(out, config.LeadingMark, text.Bold, messageType.Color()) +
			" " + Style(out, title, text.Bold)
		if hasBody {
			line += "\n" + body
		}
		fmt.Fprintln(out, line)
	case Warning, Error:
		label := Style(
			out,
			messageType.String()+":",
			text.Bold,
			messageType.Color(),
		)
		fmt.Fprintln(out, label, message)
	default:
		if indented {
			message = "  " + message
		}
		fmt.Fprintln(out, message)
	}
}

// WriteDetail writes a labelled detail of the results of a command, such as
// "==> Status: finished": a blue arrow, a bold label and a regular value,
// coloured with valueColors if given. An empty value writes the label alone.
// Details start with the arrow, so that grep '^==>' lists them together with
// the headings of a report.
func WriteDetail(
	out io.Writer,
	label, value string,
	valueColors ...text.Color,
) {
	line := Style(out, config.LeadingMark, text.Bold, Info.Color()) +
		" " + Style(out, label+":", text.Bold)
	if value != "" {
		if len(valueColors) > 0 {
			value = Style(out, value, valueColors...)
		}
		line += " " + value
	}
	fmt.Fprintln(out, line)
}

// PrintColorable prints a colorable string, according to the colorOptions provided.
// Colours appear only on a terminal, as in Style.
func PrintColorable(str string, out io.Writer, colorOptions ...text.Color) {
	fmt.Fprint(out, Style(out, str, colorOptions...))
}
