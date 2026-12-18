/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package cmd

import (
	"sort"
	"strings"

	"github.com/reanahub/reana-client-go/pkg/datautils"

	"github.com/spf13/pflag"
)

// keyValueFlag collects one key=value pair each time the flag is given.
// Unlike pflag's stringToString flags, it does not split values at commas
// or interpret quotes: everything after the first equals sign is the value.
type keyValueFlag struct {
	values *map[string]string
}

// keyValueVarP defines a key=value flag that fills the map p.
func keyValueVarP(
	f *pflag.FlagSet,
	p *map[string]string,
	name, shorthand, usage string,
) {
	*p = map[string]string{}
	f.VarP(&keyValueFlag{values: p}, name, shorthand, usage)
}

func (f *keyValueFlag) Set(s string) error {
	key, value, err := datautils.SplitKeyValue(s)
	if err != nil {
		return err
	}
	(*f.values)[key] = value
	return nil
}

func (f *keyValueFlag) Type() string {
	return "key=value"
}

func (f *keyValueFlag) String() string {
	return strings.Join(f.GetSlice(), " ")
}

// GetSlice returns the sorted pairs. It also tells shell completion that
// the flag can be given more than once.
func (f *keyValueFlag) GetSlice() []string {
	pairs := make([]string, 0, len(*f.values))
	for key, value := range *f.values {
		pairs = append(pairs, key+"="+value)
	}
	sort.Strings(pairs)
	return pairs
}
