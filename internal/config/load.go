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

import (
	"cmp"
	"errors"
	"fmt"
	"go/token"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"golang.org/x/mod/module"
)

// Decode reads YAML from r into c, applies defaults, and validates the configuration.
//
// It returns an [*InvalidConfigError] when the configuration is invalid.
func (c *Config) Decode(r io.Reader) error {
	var cfg Config

	dec := yaml.NewDecoder(r, yaml.DisallowUnknownField(), yaml.AllowFieldPrefixes("x-"))
	if err := dec.Decode(&cfg); err != nil {
		if errors.Is(err, io.EOF) {
			err = errors.New("empty config")
		}

		return &InvalidConfigError{Err: err}
	}

	if cfg.Suite == "" {
		cfg.Suite = DefaultSuiteName
	}

	if err := cfg.validate(); err != nil {
		return err
	}

	*c = cfg

	return nil
}

func (c *Config) validate() error {
	if c.Version != CurrentVersion {
		return &InvalidConfigError{Field: "version", Err: fmt.Errorf("got %d, want %d", c.Version, CurrentVersion)}
	}

	if !isExportedIdent(c.Suite) {
		return &InvalidConfigError{Field: "suite", Err: fmt.Errorf("%q must be an exported Go identifier", c.Suite)}
	}

	if len(c.Analyzers) == 0 {
		return &InvalidConfigError{Field: "analyzers", Err: errors.New("no analyzers configured")}
	}

	type variable struct{ pkgPath, name string }

	flagged := make(map[variable]string)

	for _, name := range slices.Sorted(maps.Keys(c.Analyzers)) {
		if strings.TrimSpace(name) == "" {
			return &InvalidConfigError{Field: "analyzers", Err: errors.New("key must not be empty")}
		}

		ac := c.Analyzers[name]

		if field, err := ac.validate(); err != nil {
			return &InvalidConfigError{Analyzer: name, Field: field, Err: err}
		}

		if len(ac.Flags) == 0 {
			continue
		}

		// Flags are set on the analyzer variable itself, so a second entry would overwrite them.
		pkgPath, symbol := ac.Target()
		v := variable{pkgPath, cmp.Or(symbol, "Analyzer")}

		if prev, ok := flagged[v]; ok {
			return &InvalidConfigError{
				Analyzer: name,
				Field:    "flags",
				Err:      fmt.Errorf("%s.%s already has flags set by analyzer %q", v.pkgPath, v.name, prev),
			}
		}

		flagged[v] = name
	}

	return nil
}

// validate returns the first problem and the field having it, if it is specific to one.
func (ac AnalyzerConfig) validate() (field string, err error) {
	mode := ac.Mode()
	if mode == ModeInvalid {
		return "", errors.New("needs pkg or a single var, suite, constructor, or adapter")
	}

	if field, err := ac.validateTarget(); err != nil {
		return field, err
	}

	if ac.ConfigOption != "" && mode != ModeConfigOption {
		return "config-option", errors.New("requires constructor")
	}

	if len(ac.Flags) > 0 {
		if mode != ModeFlags && mode != ModeAuto {
			return "flags", errors.New("only supported with var or pkg autodetection")
		}

		if len(ac.Settings) > 0 {
			return "flags", errors.New("cannot be combined with settings")
		}
	}

	for _, name := range slices.Sorted(maps.Keys(ac.Flags)) {
		if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, " \t\r\n") {
			return "flags", fmt.Errorf("invalid flag name %q", name)
		}
	}

	if len(ac.Settings) > 0 && (mode == ModeVar || mode == ModeSuite) {
		return "settings", errors.New("require constructor, adapter, or pkg autodetection")
	}

	return "", nil
}

// validateTarget checks the package and Go identifiers ac refers to.
func (ac AnalyzerConfig) validateTarget() (field string, err error) {
	field, value := ac.targetField()
	qualified := strings.ContainsAny(value, "./")

	if ac.Pkg != "" {
		if qualified {
			return "pkg", fmt.Errorf("cannot be combined with the qualified %s %q", field, value)
		}

		if err := module.CheckImportPath(ac.Pkg); err != nil {
			return "pkg", err
		}
	}

	if field == "" { // autodetection
		return "", nil
	}

	pkgPath, symbol := ac.Target()

	// Only symbols in the local package can be unexported.
	validIdent, want := isExportedIdent, "an exported"
	if pkgPath == "" {
		validIdent, want = token.IsIdentifier, "a valid"
	}

	if qualified {
		if err := module.CheckImportPath(pkgPath); err != nil {
			return field, err
		}

		if symbol == "" {
			return field, fmt.Errorf("%q has no symbol name, want import/path.Symbol", value)
		}
	}

	if !validIdent(symbol) {
		return field, fmt.Errorf("%q must be %s Go identifier", symbol, want)
	}

	if ac.ConfigOption != "" && !validIdent(ac.ConfigOption) {
		return "config-option", fmt.Errorf("%q must be %s Go identifier", ac.ConfigOption, want)
	}

	return "", nil
}

func isExportedIdent(s string) bool {
	return token.IsIdentifier(s) && token.IsExported(s)
}
