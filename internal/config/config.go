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

package config

import "strings"

const (
	// CurrentVersion is the supported configuration schema version.
	CurrentVersion = 1

	// DefaultSuiteName is the default exported analyzer slice variable name.
	DefaultSuiteName = "Suite"

	// DefaultConfigFile is the default YAML configuration filename.
	DefaultConfigFile = "vetconfig.yaml"
)

// Mode identifies how an analyzer entry wires into the generated suite.
//
//go:generate go tool stringer -type Mode -linecomment
type Mode uint8

const (
	// ModeInvalid indicates an unrecognized or ambiguous wiring configuration.
	ModeInvalid Mode = iota // invalid
	// ModeVar references an exported *analysis.Analyzer variable without settings.
	ModeVar // var
	// ModeSuite references an exported []*analysis.Analyzer slice variable without settings.
	ModeSuite // suite
	// ModeFlags configures an exported *analysis.Analyzer variable via Analyzer.Flags.Set.
	ModeFlags // flags
	// ModeConstructor invokes a constructor with settings or functional options.
	ModeConstructor // constructor
	// ModeConfigOption invokes a constructor with a config option receiving canonical JSON.
	ModeConfigOption // config-option
	// ModeAdapter invokes an adapter function receiving canonical JSON.
	ModeAdapter // adapter
	// ModeAuto infers wiring from package exports by convention.
	ModeAuto // auto
)

// Config represents the top-level vetconfig.yaml schema.
type Config struct {
	Analyzers map[string]AnalyzerConfig `yaml:"analyzers"`
	Suite     string                    `yaml:"suite,omitzero"`
	Version   int                       `yaml:"version"`
}

// AnalyzerConfig configures a single analyzer, suite, or adapter entry.
type AnalyzerConfig struct {
	Flags        map[string]string `yaml:"flags,omitzero"`
	Settings     map[string]any    `yaml:"settings,omitzero"`
	Pkg          string            `yaml:"pkg,omitzero"`
	Var          string            `yaml:"var,omitzero"`
	Suite        string            `yaml:"suite,omitzero"`
	Constructor  string            `yaml:"constructor,omitzero"`
	ConfigOption string            `yaml:"config-option,omitzero"`
	Adapter      string            `yaml:"adapter,omitzero"`
}

// Mode returns the effective wiring mode for ac, or ModeInvalid if ambiguous.
func (ac AnalyzerConfig) Mode() Mode {
	mode := ModeInvalid
	for _, s := range [...]struct {
		field string
		mode  Mode
	}{
		{ac.Var, ModeVar},
		{ac.Suite, ModeSuite},
		{ac.Constructor, ModeConstructor},
		{ac.Adapter, ModeAdapter},
	} {
		if s.field == "" {
			continue
		}

		if mode != ModeInvalid {
			return ModeInvalid
		}

		mode = s.mode
	}

	switch mode {
	case ModeInvalid:
		if ac.Pkg != "" {
			return ModeAuto
		}

	case ModeVar:
		if len(ac.Flags) > 0 {
			return ModeFlags
		}

	case ModeConstructor:
		if ac.ConfigOption != "" {
			return ModeConfigOption
		}
	}

	return mode
}

// targetField returns the name and value of the field selecting the Go symbol. Both are empty for [ModeAuto].
func (ac AnalyzerConfig) targetField() (field, value string) {
	switch ac.Mode() {
	case ModeVar, ModeFlags:
		return "var", ac.Var
	case ModeSuite:
		return "suite", ac.Suite
	case ModeConstructor, ModeConfigOption:
		return "constructor", ac.Constructor
	case ModeAdapter:
		return "adapter", ac.Adapter
	default:
		return "", ""
	}
}

// Target resolves the package path and symbol name for ac.
//
// A qualified target field (for example "example.com/pkg.Symbol") is split into both, and
// a bare symbol name is paired with ac.Pkg. The symbol is empty for an import path without
// one (for example "example.com/pkg"), which is valid only for [ModeAuto].
func (ac AnalyzerConfig) Target() (pkgPath, symbol string) {
	_, target := ac.targetField()

	// A dot followed by a slash is part of the import path.
	switch i := strings.LastIndexAny(target, "./"); {
	case i < 0:
		return ac.Pkg, target
	case target[i] == '.':
		return target[:i], target[i+1:]
	default:
		return target, ""
	}
}
