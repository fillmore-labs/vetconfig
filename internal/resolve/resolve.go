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

// Package resolve determines how to obtain the configured analyzers from the packages declaring them.
package resolve

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strconv"

	"fillmore-labs.com/vetconfig/internal/codegen"
	"fillmore-labs.com/vetconfig/internal/config"
)

// Resolve determines how to obtain the analyzers in cfg using the loaded packages p.
//
// It returns an [*UnresolvedSymbolError] for symbols that cannot be used as configured, an
// [*UnsupportedSettingError] for settings that cannot be passed to a functional option, and an
// [*config.InvalidConfigError] when flags are set on a shared analyzer variable.
func (p Packages) Resolve(cfg config.Config) (codegen.Plan, error) {
	plan := codegen.Plan{
		Suite:      cfg.Suite,
		Entries:    make([]codegen.Entry, 0, len(cfg.Analyzers)),
		LocalDecls: p.declared(),
	}

	type varEntry struct {
		key      string
		hasFlags bool
	}

	vars := make(map[codegen.Symbol]varEntry, len(cfg.Analyzers))

	for _, key := range slices.Sorted(maps.Keys(cfg.Analyzers)) {
		entry, err := p.resolveEntry(cfg.Analyzers[key])
		if err != nil {
			return codegen.Plan{}, fmt.Errorf("analyzer %q: %w", key, err)
		}

		if entry.Call == nil && !entry.IsSlice {
			hasFlags := len(entry.Flags) > 0
			if prev, ok := vars[entry.Target]; ok && (prev.hasFlags || hasFlags) {
				return codegen.Plan{}, &config.InvalidConfigError{
					Analyzer: key,
					Field:    "flags",
					Err: fmt.Errorf("%s.%s is shared with analyzer %q; flags mutate the variable",
						entry.Target.PkgPath, entry.Target.Name, prev.key),
				}
			}

			vars[entry.Target] = varEntry{key: key, hasFlags: hasFlags}
		}

		entry.Key = key
		plan.Entries = append(plan.Entries, entry)
	}

	return plan, nil
}

func (p Packages) resolveEntry(ac config.AnalyzerConfig) (codegen.Entry, error) {
	if ac.Mode() == config.ModeAuto {
		var err error
		if ac, err = p.detect(ac); err != nil {
			return codegen.Entry{}, err
		}
	}

	pkgPath, name := ac.Target()
	pkgPath = cmp.Or(pkgPath, p.local)

	switch mode := ac.Mode(); mode {
	case config.ModeVar, config.ModeFlags, config.ModeSuite:
		isSlice := mode == config.ModeSuite

		target, err := p.lookupAnalyzer(pkgPath, name, isSlice)
		if err != nil {
			return codegen.Entry{}, err
		}

		return codegen.Entry{Target: target, IsSlice: isSlice, Flags: ac.Flags}, nil

	case config.ModeConstructor, config.ModeConfigOption, config.ModeAdapter:
		ctor, err := p.lookupConstructor(pkgPath, name)
		if err != nil {
			return codegen.Entry{}, err
		}

		args, err := p.resolveArgs(ctor, ac)
		if err != nil {
			return codegen.Entry{}, err
		}

		return codegen.Entry{
			Target:  ctor.Symbol,
			IsSlice: ctor.returnsSlice,
			Call:    &codegen.Call{Args: args, ReturnsErr: ctor.returnsErr},
		}, nil

	default:
		return codegen.Entry{}, fmt.Errorf("unsupported mode %s", mode)
	}
}

// detect selects the first export of the package that matches a naming convention.
func (p Packages) detect(ac config.AnalyzerConfig) (config.AnalyzerConfig, error) {
	if len(ac.Settings) == 0 {
		_, err := p.lookupAnalyzer(ac.Pkg, "Analyzer", false)
		if err == nil {
			ac.Var = "Analyzer"

			return ac, nil
		}

		if len(ac.Flags) > 0 {
			return ac, fmt.Errorf("autodetection with flags: %w", err)
		}

		for _, name := range [...]string{"Suite", "Analyzers"} {
			if _, err := p.lookupAnalyzer(ac.Pkg, name, true); err == nil {
				ac.Suite = name

				return ac, nil
			}
		}
	}

	for _, name := range [...]string{"Analyzers", "FromConfig", "NewFromConfig"} {
		if ctor, err := p.lookupConstructor(ac.Pkg, name); err == nil && ctor.param != nil {
			ac.Adapter = name

			return ac, nil
		}
	}

	ctor, err := p.lookupConstructor(ac.Pkg, "New")
	if err != nil {
		return ac, fmt.Errorf("autodetection found no usable export: %w", err)
	}

	ac.Constructor = "New"

	if len(ac.Settings) > 0 && ctor.param == nil {
		if _, param, err := p.lookupOption(ac.Pkg, "WithConfig"); err == nil && isIOReader(param) {
			ac.ConfigOption = "WithConfig"
		}
	}

	return ac, nil
}

// resolveArgs determines how to pass the settings to ctor.
func (p Packages) resolveArgs(ctor constructor, ac config.AnalyzerConfig) (codegen.Args, error) {
	if ctor.param == nil && ac.ConfigOption == "" {
		return p.resolveOptions(ctor.PkgPath, ac.Settings)
	}

	settings, err := settingsJSON(ac.Settings)
	if err != nil {
		return nil, err
	}

	switch {
	case ac.ConfigOption != "":
		if ctor.param != nil {
			return nil, p.unresolved(ctor.PkgPath, ctor.Name, "does not take functional options")
		}

		option, param, err := p.lookupOption(ctor.PkgPath, ac.ConfigOption)
		if err != nil {
			return nil, err
		}

		if !isIOReader(param) {
			return nil, p.unresolved(ctor.PkgPath, ac.ConfigOption, "does not take an io.Reader")
		}

		if settings == "" {
			return codegen.FuncOptions(nil), nil
		}

		return codegen.RawJSON{JSON: settings, Reader: true, Option: &option}, nil

	case isIOReader(ctor.param), isByteSlice(ctor.param):
		return codegen.RawJSON{JSON: cmp.Or(settings, "{}"), Reader: isIOReader(ctor.param)}, nil

	default:
		settingsType, isPointer, ok := p.settingsType(ctor.param)
		if !ok {
			return nil, p.unresolved(ctor.PkgPath, ctor.Name,
				fmt.Sprintf("cannot pass settings as parameter of type %s", ctor.param))
		}

		return codegen.Decoded{JSON: settings, Type: settingsType, Pointer: isPointer}, nil
	}
}

func (p Packages) resolveOptions(pkgPath string, settings map[string]any) (codegen.FuncOptions, error) {
	options := make(codegen.FuncOptions, 0, len(settings))

	for _, key := range slices.Sorted(maps.Keys(settings)) {
		option, param, err := p.lookupOption(pkgPath, "With"+codegen.ToExportedIdent(key))
		if err != nil {
			return nil, err
		}

		literal, ok := formatLiteral(settings[key], param)
		if !ok {
			return nil, &UnsupportedSettingError{Key: key, Value: fmt.Sprint(settings[key]), Type: param.String()}
		}

		options = append(options, codegen.Option{Func: option, Value: literal})
	}

	return options, nil
}

// formatLiteral formats a bool, int, or string as Go source, if it can be passed as the given type.
func formatLiteral(value any, param types.Type) (literal string, ok bool) {
	basic, ok := param.Underlying().(*types.Basic)
	if !ok {
		return "", false
	}

	switch value := value.(type) {
	case bool:
		return strconv.FormatBool(value), basic.Info()&types.IsBoolean != 0
	case int, int64, uint64:
		return fmt.Sprint(value), basic.Info()&types.IsInteger != 0
	case string:
		return strconv.Quote(value), basic.Info()&types.IsString != 0
	default:
		return "", false
	}
}

// settingsJSON encodes settings with sorted keys. It returns an empty string when there are none.
func settingsJSON(settings map[string]any) (string, error) {
	if len(settings) == 0 {
		return "", nil
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(settings); err != nil {
		return "", fmt.Errorf("encode settings: %w", err)
	}

	return string(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})), nil
}
