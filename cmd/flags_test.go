/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"maps"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestKeyValueOptionsKeepValuesUnchanged(t *testing.T) {
	commands := map[string]func() *cobra.Command{
		"start":   newStartCmd,
		"run":     newRunCmd,
		"restart": newRestartCmd,
	}
	tests := map[string]struct {
		args []string
		want map[string]string
	}{
		"comma": {
			args: []string{"a=1,b=2"},
			want: map[string]string{"a": "1,b=2"},
		},
		"equals sign": {
			args: []string{"expr=x=1,y"},
			want: map[string]string{"expr": "x=1,y"},
		},
		"quotes": {
			args: []string{`name="x"`, `other='y z'`},
			want: map[string]string{"name": `"x"`, "other": "'y z'"},
		},
		"empty value": {
			args: []string{"a="},
			want: map[string]string{"a": ""},
		},
		"last value wins": {
			args: []string{"a=1", "b=2", "a=3"},
			want: map[string]string{"a": "3", "b": "2"},
		},
	}

	for command, newCmd := range commands {
		for _, flag := range []string{"parameter", "option"} {
			for name, test := range tests {
				t.Run(command+"/"+flag+"/"+name, func(t *testing.T) {
					cmd := newCmd()
					var args []string
					for _, arg := range test.args {
						args = append(args, "--"+flag, arg)
					}
					if err := cmd.ParseFlags(args); err != nil {
						t.Fatalf("Unexpected error: %v", err)
					}
					value := cmd.Flags().Lookup(flag).Value.(*keyValueFlag)
					if got := *value.values; !maps.Equal(got, test.want) {
						t.Errorf("Got %v, want %v", got, test.want)
					}
				})
			}
		}
	}
}

func TestKeyValueOptionsRequireEqualsSign(t *testing.T) {
	err := newStartCmd().ParseFlags([]string{"-p", "novalue"})
	if err == nil {
		t.Fatal("Expected an error for a parameter without a value")
	}
}

func TestKeyValueFlagString(t *testing.T) {
	values := map[string]string{}
	flag := &keyValueFlag{values: &values}
	if got := flag.String(); got != "" {
		t.Errorf("Empty flag shows %q, want an empty string", got)
	}
	values["b"] = "2"
	values["a"] = "1"
	if got := flag.String(); got != "a=1 b=2" {
		t.Errorf("Got %q, want %q", got, "a=1 b=2")
	}
}

func TestKeyValueOptionsCompleteWhenRepeated(t *testing.T) {
	for _, command := range []string{"start", "run", "restart"} {
		for _, flag := range []string{"parameter", "option"} {
			output, err := ExecuteCommand(
				NewRootCmd(),
				"__complete", command, "--"+flag, "a=1", "--"+flag[:3],
			)
			if err != nil {
				t.Fatalf("%s --%s: unexpected error: %v", command, flag, err)
			}
			if !strings.Contains(output, "--"+flag) {
				t.Errorf(
					"%s: --%s is not suggested again: %q",
					command, flag, output,
				)
			}
		}
	}
}
