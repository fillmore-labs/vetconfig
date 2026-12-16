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

package codegen

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"
)

const (
	// DefaultOutFile is the default generated Go file name.
	DefaultOutFile = "vetconfig_gen.go"

	// defaultSuiteName is the suite that does not need its name in generated function names.
	defaultSuiteName = "Suite"

	analysisPkg     = "golang.org/x/tools/go/analysis"
	multicheckerPkg = "golang.org/x/tools/go/analysis/multichecker"
)

// Options controls code generation. Only MulticheckerPath is optional.
// OutFile is the generated filename in the output directory.
type Options struct {
	PackageName      string
	ImportPath       string
	ConfigPath       string
	OutFile          string
	MulticheckerPath string
	ConfigHash       [sha256.Size]byte
}

// File is a generated file relative to the output directory.
type File struct {
	Path string
	Data []byte
}

// Render generates the analyzer suite file for plan, its drift-detection test, and any optional outputs.
func Render(plan Plan, opts Options) ([]File, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}

	tmpl, err := codeTemplates()
	if err != nil {
		return nil, err
	}

	goBytes, err := executeGoTemplate(tmpl, analyzersTmpl, newAnalyzersModel(plan, opts))
	if err != nil {
		return nil, err
	}

	testBytes, err := renderDriftTest(tmpl, plan.Suite, opts)
	if err != nil {
		return nil, err
	}

	files := []File{
		{Path: opts.OutFile, Data: goBytes},
		{Path: testFileName(opts.OutFile), Data: testBytes},
	}

	if opts.MulticheckerPath != "" {
		mcFile, buildIgnore := resolveMulticheckerTarget(opts.MulticheckerPath)

		mcBytes, err := renderMultichecker(tmpl, plan.Suite, opts, buildIgnore)
		if err != nil {
			return nil, err
		}

		files = append(files, File{Path: mcFile, Data: mcBytes})
	}

	return files, nil
}

func (o Options) validate() error {
	switch {
	case !token.IsIdentifier(o.PackageName):
		return fmt.Errorf("package name %q is not a valid Go identifier", o.PackageName)
	case o.ImportPath == "", o.ConfigPath == "", o.OutFile == "":
		return errors.New("import path, config path, and output file are required")
	default:
		return nil
	}
}

func testFileName(goFile string) string {
	ext := filepath.Ext(goFile)
	base := strings.TrimSuffix(goFile, ext)

	return base + "_test" + ext
}

func resolveMulticheckerTarget(mcPath string) (relFile string, buildIgnore bool) {
	target := filepath.Clean(mcPath)
	if !strings.HasSuffix(target, ".go") {
		target = filepath.Join(target, "main.go")
	}

	return target, filepath.Dir(target) == "."
}

type analyzersModel struct {
	PackageName  string
	ImportPath   string
	ImportGroups importGroups
	Decls        []analyzerDecl
	Suite        suiteDecl
	NeedsFlags   bool
	NeedsJSON    bool
	NeedsErr     bool
}

// analyzerDecl is a generated function returning one configured analyzer or slice of analyzers.
type analyzerDecl struct {
	Name         string // for analyzers reporting an error
	FuncName     string
	ConstJSON    string
	ConfigType   string
	FlagTarget   string
	CallExpr     string
	Flags        map[string]string
	ReturnsErr   bool
	ReturnsSlice bool
}

// RetType returns the analyzer function's Go return type expression.
func (d analyzerDecl) RetType() string {
	if d.ReturnsSlice {
		return "[]*analysis.Analyzer"
	}

	return "*analysis.Analyzer"
}

// ErrorReturn formats the expression returned for the error err.
func (d analyzerDecl) ErrorReturn(errFunc string) string {
	errCall := fmt.Sprintf("%s(%s, err)", errFunc, strconv.Quote(d.Name))
	if d.ReturnsSlice {
		return fmt.Sprintf("[]*analysis.Analyzer{%s}", errCall)
	}

	return errCall
}

type suiteEntry struct {
	Expr    string
	IsSlice bool
}

type suiteDecl struct {
	Name    string
	Entries []suiteEntry
}

// FlagsFunc returns the suite-scoped flag helper function name.
func (s suiteDecl) FlagsFunc() string { return "vetconfig" + s.Name + "Flags" }

// UnmarshalFunc returns the suite-scoped JSON unmarshal helper function name.
func (s suiteDecl) UnmarshalFunc() string { return "vetconfig" + s.Name + "Unmarshal" }

// ErrorFunc returns the suite-scoped error analyzer helper function name.
func (s suiteDecl) ErrorFunc() string { return "vetconfig" + s.Name + "Error" }

// helperName returns the preferred name of the function returning the analyzer configured as key.
func (s suiteDecl) helperName(key string) string {
	if s.Name == defaultSuiteName {
		return toUnexportedIdent(key) + "Analyzer"
	}

	return toUnexportedIdent(s.Name) + ToExportedIdent(key) + "Analyzer"
}

// SingleSlice reports whether the suite is a single slice entry that can be assigned directly.
func (s suiteDecl) SingleSlice() bool {
	return len(s.Entries) == 1 && s.Entries[0].IsSlice
}

// UseConcat reports whether the suite mixes slices and/or multiple slices requiring slices.Concat.
func (s suiteDecl) UseConcat() bool {
	return !s.SingleSlice() && slices.ContainsFunc(s.Entries, func(e suiteEntry) bool { return e.IsSlice })
}

// ConcatArgs groups consecutive single-analyzer entries into slice literals alongside slice entries for slices.Concat.
func (s suiteDecl) ConcatArgs() []string {
	var (
		args   []string
		single []string
	)

	flushSingle := func() {
		if len(single) == 0 {
			return
		}

		args = append(args, fmt.Sprintf("[]*analysis.Analyzer{%s}", strings.Join(single, ", ")))
		single = nil
	}

	for _, e := range s.Entries {
		if e.IsSlice {
			flushSingle()

			args = append(args, e.Expr)

			continue
		}

		single = append(single, e.Expr)
	}

	flushSingle()

	return args
}

// newAnalyzersModel assigns all names in the generated file and converts plan to Go expressions.
func newAnalyzersModel(plan Plan, opts Options) analyzersModel {
	model := analyzersModel{
		PackageName: opts.PackageName,
		ImportPath:  opts.ImportPath,
		Suite:       suiteDecl{Name: plan.Suite},
	}

	scope := newNameScope(opts.ImportPath)
	scope.reserve("analysis", "fmt", "json", "slices", "strings") // used in the template
	scope.reserve("cfg", "configJSON", "err")                     // local variables in the template
	scope.reserve(plan.Suite, model.Suite.FlagsFunc(), model.Suite.UnmarshalFunc(), model.Suite.ErrorFunc())
	scope.reserve(plan.LocalDecls...)

	// Functions are declared in the package, so imports have to avoid their names.
	funcNames := make([]string, len(plan.Entries))
	pkgRefs := make(map[string]int, len(plan.Entries))

	for i, e := range plan.Entries {
		pkgRefs[e.Target.PkgPath]++

		if e.Call != nil || len(e.Flags) > 0 {
			funcNames[i] = scope.unique(model.Suite.helperName(e.Key))
		}
	}

	// Import analyzer packages first, so they can be named after their only analyzer.
	targets := make([]string, len(plan.Entries))

	for i, e := range plan.Entries {
		if pkgRefs[e.Target.PkgPath] == 1 {
			targets[i] = scope.ref(e.Target, toPackageIdent(e.Key))
		} else {
			targets[i] = scope.ref(e.Target)
		}
	}

	for i, e := range plan.Entries {
		if funcNames[i] == "" {
			model.Suite.Entries = append(model.Suite.Entries, suiteEntry{Expr: targets[i], IsSlice: e.IsSlice})

			continue
		}

		decl := newAnalyzerDecl(e, funcNames[i], targets[i], scope)

		model.Decls = append(model.Decls, decl)
		model.Suite.Entries = append(model.Suite.Entries, suiteEntry{Expr: decl.FuncName + "()", IsSlice: e.IsSlice})
		model.NeedsFlags = model.NeedsFlags || decl.FlagTarget != ""
		model.NeedsJSON = model.NeedsJSON || decl.ConfigType != ""
		model.NeedsErr = model.NeedsErr || decl.FlagTarget != "" || decl.ConfigType != "" || decl.ReturnsErr
	}

	if model.NeedsJSON {
		scope.addReserved("encoding/json")
		scope.addReserved("strings")
	}

	if model.NeedsErr {
		scope.addReserved("fmt")
	}

	if model.Suite.UseConcat() {
		scope.addReserved("slices")
	}

	// A single slice is assigned directly, without mentioning its type.
	if len(model.Decls) > 0 || !model.Suite.SingleSlice() {
		scope.addReserved(analysisPkg)
	}

	model.ImportGroups = scope.groups()

	return model
}

// newAnalyzerDecl returns the function for an entry with flags or a call. Target is the expression for e.Target.
func newAnalyzerDecl(e Entry, funcName, target string, scope *nameScope) analyzerDecl {
	decl := analyzerDecl{
		Name:         SanitizeIdent(e.Key),
		FuncName:     funcName,
		ReturnsSlice: e.IsSlice,
	}

	if e.Call == nil {
		decl.FlagTarget = target
		decl.Flags = e.Flags

		return decl
	}

	decl.ReturnsErr = e.Call.ReturnsErr

	args := e.Call.Args.render(scope)
	decl.ConstJSON = args.constJSON
	decl.ConfigType = args.configType
	decl.CallExpr = formatCall(target, args.exprs...)

	return decl
}

// renderedArgs is the Go source for the arguments of a call.
type renderedArgs struct {
	exprs      []string
	constJSON  string // value of the constant configJSON, if needed
	configType string // type of the variable cfg decoded from configJSON, if needed
}

func (o FuncOptions) render(scope *nameScope) renderedArgs {
	exprs := make([]string, 0, len(o))
	for _, option := range o {
		exprs = append(exprs, fmt.Sprintf("%s(%s)", scope.ref(option.Func), option.Value))
	}

	return renderedArgs{exprs: exprs}
}

func (j RawJSON) render(scope *nameScope) renderedArgs {
	expr := "[]byte(configJSON)"

	if j.Reader {
		scope.addReserved("strings")

		expr = "strings.NewReader(configJSON)"
	}

	if j.Option != nil {
		expr = formatCall(scope.ref(*j.Option), expr)
	}

	return renderedArgs{exprs: []string{expr}, constJSON: j.JSON}
}

func (d Decoded) render(scope *nameScope) renderedArgs {
	configType := scope.ref(d.Type)

	var prefix string
	if d.Pointer {
		prefix = "&"
	}

	if d.JSON == "" {
		return renderedArgs{exprs: []string{prefix + configType + "{}"}}
	}

	return renderedArgs{exprs: []string{prefix + "cfg"}, constJSON: d.JSON, configType: configType}
}

// formatCall formats a call of target, with multiple args on separate lines.
func formatCall(target string, args ...string) string {
	if len(args) == 0 {
		return target + "()"
	}

	if len(args) == 1 {
		return fmt.Sprintf("%s(%s)", target, args[0])
	}

	var b strings.Builder
	b.WriteString(target)
	b.WriteString("(\n")

	for _, arg := range args {
		fmt.Fprintf(&b, "\t%s,\n", arg)
	}

	b.WriteByte(')')

	return b.String()
}

type driftTestModel struct {
	PackageName string
	ImportPath  string
	SuiteName   string
	OutFile     string
	ConfigPath  string
	Hash        [sha256.Size]byte
}

// HashRows splits Hash into two 16-byte rows for multi-line array formatting.
func (m driftTestModel) HashRows() [2][]byte {
	return [2][]byte{m.Hash[0:16], m.Hash[16:32]}
}

func renderDriftTest(tmpl *template.Template, suiteName string, opts Options) ([]byte, error) {
	model := driftTestModel{
		PackageName: opts.PackageName,
		ImportPath:  opts.ImportPath,
		SuiteName:   suiteName,
		OutFile:     opts.OutFile,
		ConfigPath:  filepath.ToSlash(opts.ConfigPath),
		Hash:        opts.ConfigHash,
	}

	return executeGoTemplate(tmpl, driftTestTmpl, model)
}

type multicheckerModel struct {
	SuiteExpr    string
	ImportGroups importGroups
	BuildIgnore  bool
}

func renderMultichecker(tmpl *template.Template, suiteName string, opts Options, buildIgnore bool) ([]byte, error) {
	scope := newNameScope("")
	scope.reserve("multichecker")
	scope.addReserved(multicheckerPkg)

	model := multicheckerModel{
		SuiteExpr:    scope.ref(Symbol{PkgPath: opts.ImportPath, PkgName: opts.PackageName, Name: suiteName}),
		ImportGroups: scope.groups(),
		BuildIgnore:  buildIgnore,
	}

	return executeGoTemplate(tmpl, multiCheckerTmpl, model)
}
