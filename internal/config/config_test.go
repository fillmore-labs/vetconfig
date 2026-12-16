// Copyright 2026 Oliver Eikemeier. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// SPDX-License-Identifier: Apache-2.0

package config_test

import (
	"errors"
	"strings"
	"testing"

	"fillmore-labs.com/vetconfig/internal/config"
)

// TestDecodeExtensionFields checks that x- fields are allowed, since they can hold shared YAML anchors.
func TestDecodeExtensionFields(t *testing.T) {
	t.Parallel()

	const yaml = "{version: 1, x-shared: {strict: true}, analyzers: {a: {pkg: example.com/a}}}"

	var cfg config.Config
	if err := cfg.Decode(strings.NewReader(yaml)); err != nil {
		t.Errorf("Decode(%s) got error %v", yaml, err)
	}
}

func TestDecodeErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		yaml         string
		wantAnalyzer string
		wantField    string
	}{
		{
			name: "empty_document",
			yaml: "",
		},
		{
			name: "unknown_field",
			yaml: "{version: 1, bogus: true, analyzers: {a: {pkg: example.com/a}}}",
		},
		{
			name:      "unsupported_version",
			yaml:      "{version: 2, analyzers: {a: {pkg: example.com/a}}}",
			wantField: "version",
		},
		{
			name:      "unexported_suite",
			yaml:      "{version: 1, suite: private, analyzers: {a: {pkg: example.com/a}}}",
			wantField: "suite",
		},
		{
			name:      "no_analyzers",
			yaml:      "{version: 1, analyzers: {}}",
			wantField: "analyzers",
		},
		{
			name:      "blank_analyzer_key",
			yaml:      "{version: 1, analyzers: {' ': {pkg: example.com/a}}}",
			wantField: "analyzers",
		},
		{
			name:         "no_target",
			yaml:         "{version: 1, analyzers: {a: {}}}",
			wantAnalyzer: "a",
		},
		{
			name:         "ambiguous_target",
			yaml:         "{version: 1, analyzers: {a: {pkg: example.com/a, var: Analyzer, constructor: New}}}",
			wantAnalyzer: "a",
		},
		{
			name:         "invalid_pkg",
			yaml:         "{version: 1, analyzers: {a: {pkg: not valid/a}}}",
			wantAnalyzer: "a",
			wantField:    "pkg",
		},
		{
			name:         "pkg_with_qualified_target",
			yaml:         "{version: 1, analyzers: {a: {pkg: example.com/a, var: example.com/a.Analyzer}}}",
			wantAnalyzer: "a",
			wantField:    "pkg",
		},
		{
			name:         "invalid_import_path_in_target",
			yaml:         "{version: 1, analyzers: {a: {var: not valid/a.Analyzer}}}",
			wantAnalyzer: "a",
			wantField:    "var",
		},
		{
			name:         "unexported_target",
			yaml:         "{version: 1, analyzers: {a: {var: example.com/a.analyzer}}}",
			wantAnalyzer: "a",
			wantField:    "var",
		},
		{
			name:         "invalid_local_target",
			yaml:         "{version: 1, analyzers: {a: {var: 123bad}}}",
			wantAnalyzer: "a",
			wantField:    "var",
		},
		{
			name:         "unexported_config_option",
			yaml:         "{version: 1, analyzers: {a: {constructor: example.com/a.New, config-option: withConfig}}}",
			wantAnalyzer: "a",
			wantField:    "config-option",
		},
		{
			name:         "config_option_without_constructor",
			yaml:         "{version: 1, analyzers: {a: {var: example.com/a.Analyzer, config-option: WithConfig}}}",
			wantAnalyzer: "a",
			wantField:    "config-option",
		},
		{
			name:         "settings_for_variable",
			yaml:         "{version: 1, analyzers: {a: {var: example.com/a.Analyzer, settings: {strict: true}}}}",
			wantAnalyzer: "a",
			wantField:    "settings",
		},
		{
			name:         "settings_for_suite",
			yaml:         "{version: 1, analyzers: {a: {suite: example.com/a.Suite, settings: {strict: true}}}}",
			wantAnalyzer: "a",
			wantField:    "settings",
		},
		{
			name:         "flags_for_constructor",
			yaml:         "{version: 1, analyzers: {a: {constructor: example.com/a.New, flags: {strict: true}}}}",
			wantAnalyzer: "a",
			wantField:    "flags",
		},
		{
			name:         "flags_with_settings",
			yaml:         "{version: 1, analyzers: {a: {pkg: example.com/a, flags: {strict: true}, settings: {strict: true}}}}",
			wantAnalyzer: "a",
			wantField:    "flags",
		},
		{
			name:         "empty_flag_name",
			yaml:         "{version: 1, analyzers: {a: {pkg: example.com/a, flags: {'': true}}}}",
			wantAnalyzer: "a",
			wantField:    "flags",
		},
		{
			name:         "flag_name_with_dash",
			yaml:         "{version: 1, analyzers: {a: {pkg: example.com/a, flags: {-strict: true}}}}",
			wantAnalyzer: "a",
			wantField:    "flags",
		},
		{
			name:         "flag_name_with_space",
			yaml:         "{version: 1, analyzers: {a: {pkg: example.com/a, flags: {my flag: true}}}}",
			wantAnalyzer: "a",
			wantField:    "flags",
		},
		{
			name: "flags_set_twice", // on the same variable, once auto-detected
			yaml: "{version: 1, analyzers: {" +
				"a: {var: example.com/a.Analyzer, flags: {strict: true}}, " +
				"b: {pkg: example.com/a, flags: {strict: false}}}}",
			wantAnalyzer: "b",
			wantField:    "flags",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var cfg config.Config

			err := cfg.Decode(strings.NewReader(tt.yaml))

			got, ok := errors.AsType[*config.InvalidConfigError](err)
			if !ok {
				t.Fatalf("Decode(%s) got error %v, want %T", tt.yaml, err, got)
			}

			if got.Analyzer != tt.wantAnalyzer || got.Field != tt.wantField {
				t.Errorf("Decode(%s) got error for analyzer %q, field %q (%v), want analyzer %q, field %q",
					tt.yaml, got.Analyzer, got.Field, got, tt.wantAnalyzer, tt.wantField)
			}
		})
	}
}

func TestTarget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ac      config.AnalyzerConfig
		wantPkg string
		wantSym string
	}{
		{
			name:    "qualified",
			ac:      config.AnalyzerConfig{Var: "example.com/pkg.Analyzer"},
			wantPkg: "example.com/pkg",
			wantSym: "Analyzer",
		},
		{
			name:    "with_pkg",
			ac:      config.AnalyzerConfig{Pkg: "example.com/pkg", Var: "Analyzer"},
			wantPkg: "example.com/pkg",
			wantSym: "Analyzer",
		},
		{
			name:    "import_path_without_symbol",
			ac:      config.AnalyzerConfig{Var: "example.com/pkg"},
			wantPkg: "example.com/pkg",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotPkg, gotSym := tt.ac.Target()
			if gotPkg != tt.wantPkg || gotSym != tt.wantSym {
				t.Errorf("Target() = (%q, %q), want (%q, %q)", gotPkg, gotSym, tt.wantPkg, tt.wantSym)
			}
		})
	}
}
