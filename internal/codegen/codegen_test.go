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

package codegen_test

import (
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/txtar"

	"fillmore-labs.com/vetconfig/internal/codegen"
	"fillmore-labs.com/vetconfig/internal/config"
	"fillmore-labs.com/vetconfig/internal/resolve"
)

// TestSuiteWiring runs generated suites and checks the configuration each analyzer received.
func TestSuiteWiring(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "variables_and_flags",
			yaml: `
  a: {var: example.com/app/flagged.Analyzer, flags: {tags: "x,y", strict: true}}
  b: {suite: example.com/app/suite.Suite}
  c: {var: example.com/app/flagged.Other}
`,
			want: `
flagged strict=true;tags=x,y;
suite1 
suite2 
other strict=false;tags=;
`,
		},
		{
			name: "functional_options",
			yaml: `
  a: {constructor: example.com/app/options.New, settings: {max-depth: 4, strict: true, level: "a\"b"}}
  b: {constructor: example.com/app/options.NewSlice, settings: {max-depth: 5}}
`,
			want: `
options level=a"b;max-depth=4;strict=true;
options max-depth=5;
`,
		},
		{
			name: "settings_types",
			yaml: `
  a: {constructor: example.com/app/settings.New, settings: {strict: true}}
  b: {constructor: example.com/app/settings.New}
  c: {constructor: example.com/app/foreign.New, settings: {strict: true}}
  d: {constructor: example.com/app/foreign.NewExported, settings: {strict: true}}
`,
			want: `
settings {Strict:true}
settings {Strict:false}
foreign {Strict:true}
exported {Strict:true}
`,
		},
		{
			name: "raw_json",
			yaml: `
  a: {constructor: example.com/app/reader/analyzer.New, config-option: WithConfig, settings: {k: 1}}
  b: {adapter: example.com/app/adapter.Analyzers, settings: {k: 2}}
  c: {adapter: example.com/app/adapter.FromReader, settings: {k: 3}}
`,
			want: `
reader {"k":1}
adapter1 {"k":2}
adapter2 
adapter {"k":3}
`,
		},
		{
			name: "auto_detection",
			yaml: `
  a: {pkg: example.com/app/flagged}
  b: {pkg: example.com/app/suite}
  c: {pkg: example.com/app/adapter, settings: {k: 1}}
  d: {pkg: example.com/app/reader/analyzer, settings: {k: 2}}
  e: {pkg: example.com/app/options, settings: {max-depth: 3}}
  f: {pkg: example.com/app/options}
`,
			want: `
flagged strict=false;tags=;
suite1 
suite2 
adapter1 {"k":1}
adapter2 
reader {"k":2}
options max-depth=3;
options 
`,
		},
		{
			name: "local_package_with_type_errors",
			yaml: `
  a: {var: local}
  b: {adapter: Build, settings: {k: 1}}
  c: {pkg: example.com/app/vet, constructor: Build}
  clash: {adapter: clashAnalyzer, settings: {k: 2}}
`,
			want: `
local 
build {"k":1}
build {}
clash {"k":2}
`,
		},
		{
			name: "name_collisions",
			yaml: `
  a: {var: example.com/app/one/checks.A}
  b: {var: example.com/app/one/checks.B}
  c: {var: example.com/app/two/checks.A}
  d: {var: example.com/app/two/checks.B}
  err: {constructor: example.com/app/settings.New, settings: {strict: true}}
  fmt: {pkg: example.com/app/reader/analyzer, settings: {k: 1}}
  foo-bar: {adapter: example.com/app/adapter.FromReader, settings: {k: 2}}
  foo_bar: {adapter: example.com/app/adapter.FromReader, settings: {k: 3}}
  string: {pkg: example.com/app/flagged, flags: {strict: true}}
`,
			want: `
oneA 
oneB 
twoA 
twoB 
settings {Strict:true}
reader {"k":1}
adapter {"k":2}
adapter {"k":3}
flagged strict=true;tags=;
`,
		},
		{
			name: "invalid_configuration_fails_when_run",
			yaml: `
  a: {var: example.com/app/flagged.Analyzer, flags: {unknown: x}}
  b: {constructor: example.com/app/settings.New, settings: {unknown: x}}
`,
			want: `
flagged failed
b failed
`,
		},
		{
			name: "long_settings_with_backticks",
			yaml: `
  a:
    adapter: example.com/app/adapter.FromReader
    settings: {rules: ["` + "`quoted`" + `", "` + strings.Repeat("long ", 30) + `", "` + strings.Repeat("ü", 150) + `"]}
`,
			want: `
adapter {"rules":["` + "`quoted`" + `","` + strings.Repeat("long ", 30) + `","` + strings.Repeat("ü", 150) + `"]}
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := newModule(t)

			if err := generate(dir, "Suite", tt.yaml, codegen.Options{MulticheckerPath: "vettool"}); err != nil {
				t.Fatalf("generate: %v", err)
			}

			out, err := runGo(t, dir, "run", "./vet/vettool")
			if err != nil {
				t.Fatalf("running the suite: %v\n%s", err, out)
			}

			if diff := cmp.Diff(strings.TrimPrefix(tt.want, "\n"), out); diff != "" {
				t.Errorf("suite mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestUnresolvedSymbols checks that symbols that cannot be used as configured are reported.
func TestUnresolvedSymbols(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		yaml  string
		local string // additional source in the local package
		want  string
	}{
		{
			name: "undeclared_constructor",
			yaml: "{constructor: example.com/app/options.Nwe}",
			want: "example.com/app/options.Nwe",
		},
		{
			name: "undeclared_option",
			yaml: "{constructor: example.com/app/options.New, settings: {max-dept: 1}}",
			want: "example.com/app/options.WithMaxDept",
		},
		{
			name: "variadic_option",
			yaml: "{constructor: example.com/app/options.New, settings: {exclude: x}}",
			want: "example.com/app/options.WithExclude",
		},
		{
			name: "config_option_without_reader",
			yaml: "{constructor: example.com/app/options.New, config-option: WithStrict}",
			want: "example.com/app/options.WithStrict",
		},
		{
			name: "suite_used_as_variable",
			yaml: "{var: example.com/app/suite.Suite}",
			want: "example.com/app/suite.Suite",
		},
		{
			name: "unsupported_parameters",
			yaml: "{constructor: example.com/app/options.NewTwo}",
			want: "example.com/app/options.NewTwo",
		},
		{
			name:  "unsupported_settings_type",
			yaml:  "{adapter: wrong, settings: {k: 1}}",
			local: "package vet\n\nimport \"golang.org/x/tools/go/analysis\"\n\nfunc wrong(int) *analysis.Analyzer { return nil }\n",
			want:  "example.com/app/vet.wrong",
		},
		{
			name: "not_returning_analyzers",
			yaml: "{constructor: example.com/app/options.WithStrict}",
			want: "example.com/app/options.WithStrict",
		},
		{
			name: "undeclared_local_adapter",
			yaml: "{adapter: missing}",
			want: "example.com/app/vet.missing",
		},
		{
			name:  "local_adapter_with_unresolved_signature",
			yaml:  "{adapter: upgraded}",
			local: "package vet\n\nfunc upgraded(*undefined) {}\n",
			want:  "example.com/app/vet.upgraded",
		},
		{
			name: "nothing_to_auto_detect",
			yaml: "{pkg: example.com/app/empty}",
			want: "example.com/app/empty.New",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := newModule(t)

			if tt.local != "" {
				writeFile(t, filepath.Join(dir, "vet", "extra.go"), tt.local)
			}

			err := generate(dir, "Suite", "\n  a: "+tt.yaml, codegen.Options{})

			e, ok := errors.AsType[*resolve.UnresolvedSymbolError](err)
			if !ok {
				t.Fatalf("generate for %s got error %v, want %T", tt.yaml, err, e)
			}

			if got := e.PkgPath + "." + e.Name; got != tt.want {
				t.Errorf("generate for %s got unresolved symbol %s, want %s", tt.yaml, got, tt.want)
			}
		})
	}
}

func TestUnsupportedSettings(t *testing.T) {
	t.Parallel()

	dir := newModule(t)

	for _, setting := range []string{"strict: 1", "include: [x]"} {
		err := generate(dir, "Suite", "\n  a: {constructor: example.com/app/options.New, settings: {"+setting+"}}", codegen.Options{})

		e, ok := errors.AsType[*resolve.UnsupportedSettingError](err)
		if !ok {
			t.Errorf("generate with setting %s got error %v, want %T", setting, err, e)

			continue
		}

		if want, _, _ := strings.Cut(setting, ":"); e.Key != want {
			t.Errorf("generate with setting %s got unsupported setting %q, want %q", setting, e.Key, want)
		}
	}
}

// TestLoadErrors checks that packages other than the local one have to be available and valid.
func TestLoadErrors(t *testing.T) {
	t.Parallel()

	dir := newModule(t)

	err := generate(dir, "Suite", "\n  a: {var: example.com/app/broken.Analyzer}", codegen.Options{})
	if _, ok := errors.AsType[packages.Error](err); !ok {
		t.Errorf("generate for a package with type errors got error %v, want packages.Error", err)
	}

	err = generate(dir, "Suite", "\n  a: {var: example.com/missing.Analyzer}", codegen.Options{})
	if _, ok := errors.AsType[*resolve.MissingPackagesError](err); !ok {
		t.Errorf("generate for a missing module got error %v, want *resolve.MissingPackagesError", err)
	}
}

// TestSharedFlaggedVariable checks that setting flags on a shared analyzer variable is rejected.
func TestSharedFlaggedVariable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		yaml  string
		local string
	}{
		{
			name:  "local_and_qualified",
			yaml:  "\n  a: {var: Exported, flags: {x: 1}}\n  b: {var: example.com/app/vet.Exported, flags: {x: 2}}\n",
			local: "package vet\n\nimport \"golang.org/x/tools/go/analysis\"\n\nvar Exported = &analysis.Analyzer{Name: \"exported\"}\n",
		},
		{
			name: "flagged_and_unflagged",
			yaml: "\n  a: {var: example.com/app/flagged.Analyzer, flags: {strict: true}}\n  b: {var: example.com/app/flagged.Analyzer}\n",
		},
		{
			name: "unflagged_and_flagged",
			yaml: "\n  a: {var: example.com/app/flagged.Analyzer}\n  b: {pkg: example.com/app/flagged, flags: {strict: true}}\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := newModule(t)

			if tt.local != "" {
				writeFile(t, filepath.Join(dir, "vet", "extra.go"), tt.local)
			}

			err := generate(dir, "Suite", tt.yaml, codegen.Options{})

			e, ok := errors.AsType[*config.InvalidConfigError](err)
			if !ok {
				t.Fatalf("generate got error %v, want %T", err, e)
			}

			if e.Field != "flags" {
				t.Errorf("generate got field %q, want %q", e.Field, "flags")
			}
		})
	}
}

// TestSuitesShareAPackage generates two suites with the same analyzer key into one package.
func TestSuitesShareAPackage(t *testing.T) {
	t.Parallel()

	dir := newModule(t)

	if err := generate(dir, "Suite", `
  shared: {constructor: example.com/app/settings.New, settings: {strict: true}}
`, codegen.Options{MulticheckerPath: "vettool"}); err != nil {
		t.Fatalf("generate Suite: %v", err)
	}

	// The multichecker is in the same directory, so it must not become part of the package.
	if err := generate(dir, "Extra", `
  shared: {adapter: Build, settings: {k: 1}}
`, codegen.Options{ConfigPath: "extra.yaml", OutFile: "extra_gen.go", MulticheckerPath: "extra_main.go"}); err != nil {
		t.Fatalf("generate Extra: %v", err)
	}

	for target, want := range map[string]string{
		"./vet/vettool":       "settings {Strict:true}\n",
		"./vet/extra_main.go": "build {\"k\":1}\n",
	} {
		if out, err := runGo(t, dir, "run", target); err != nil || out != want {
			t.Errorf("go run %s got %q, %v, want %q", target, out, err, want)
		}
	}
}

func TestDriftTest(t *testing.T) {
	t.Parallel()

	dir := newModule(t)
	if err := generate(dir, "Suite", "\n  a: {pkg: example.com/app/suite}\n", codegen.Options{}); err != nil {
		t.Fatalf("generate: %v", err)
	}

	configPath := filepath.Join(dir, "vet", config.DefaultConfigFile)

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}

	// Git might check out the file with different line endings.
	writeFile(t, configPath, strings.ReplaceAll(string(data), "\n", "\r\n"))

	if out, err := runGo(t, dir, "test", "./vet"); err != nil {
		t.Errorf("drift test failed for CRLF line endings: %v\n%s", err, out)
	}

	writeFile(t, configPath, string(data)+"# modified\n")

	if out, err := runGo(t, dir, "test", "./vet"); err == nil {
		t.Errorf("drift test passed for a modified configuration:\n%s", out)
	}
}

// generate writes a configuration with the given analyzers into the local package of the test module
// and generates the suite for it.
func generate(dir, suite, analyzers string, opts codegen.Options) error {
	raw := []byte("version: 1\nsuite: " + suite + "\nanalyzers:" + analyzers)

	opts.PackageName = "vet"
	opts.ImportPath = "example.com/app/vet"
	opts.ConfigHash = sha256.Sum256(raw)

	if opts.ConfigPath == "" {
		opts.ConfigPath = config.DefaultConfigFile
	}

	if opts.OutFile == "" {
		opts.OutFile = codegen.DefaultOutFile
	}

	vetDir := filepath.Join(dir, "vet")

	var cfg config.Config
	if err := cfg.Decode(strings.NewReader(string(raw))); err != nil {
		return err
	}

	pkgs, err := resolve.Load(cfg, resolve.LocalPackage{
		Dir:         vetDir,
		PackageName: opts.PackageName,
		ImportPath:  opts.ImportPath,
		OutFile:     opts.OutFile,
	})
	if err != nil {
		return err
	}

	plan, err := pkgs.Resolve(cfg)
	if err != nil {
		return err
	}

	rendered, err := codegen.Render(plan, opts)
	if err != nil {
		return err
	}

	files := map[string][]byte{opts.ConfigPath: raw}
	for _, f := range rendered {
		files[f.Path] = f.Data
	}

	for name, data := range files {
		path := filepath.Join(vetDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}

		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
	}

	return nil
}

// newModule extracts the test module into a temporary directory.
func newModule(t *testing.T) string {
	t.Helper()

	archive, err := txtar.ParseFile(filepath.Join("testdata", "module.txtar"))
	if err != nil {
		t.Fatal(err)
	}

	fsys, err := txtar.FS(archive)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.CopyFS(dir, fsys); err != nil {
		t.Fatal(err)
	}

	return dir
}

func runGo(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "go", args...) // #nosec:G204 - fixed arguments from tests
	cmd.Dir = dir

	out, err := cmd.CombinedOutput()

	return string(out), err
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
