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

// Package codegen generates Go source for a resolved analyzer suite.
package codegen

// Plan is the resolved wiring of a suite: everything [Render] needs to know about the configured analyzers.
// It identifies Go symbols by package and name, independent of how the generated file imports them.
type Plan struct {
	Suite      string   // name of the generated variable
	Entries    []Entry  // analyzers in suite order
	LocalDecls []string // identifiers already declared in the local package receiving the generated file
}

// Symbol identifies a package-level Go symbol.
type Symbol struct {
	PkgPath string
	PkgName string
	Name    string
}

// Entry describes how to obtain one configured analyzer or slice of analyzers.
//
// Target is a function when Call is set, and a variable otherwise.
type Entry struct {
	Key     string // key in the configuration
	Target  Symbol
	IsSlice bool              // whether Target provides []*analysis.Analyzer
	Flags   map[string]string // flags to set on the Target variable
	Call    *Call
}

// Call describes the call of a constructor or adapter.
type Call struct {
	Args       Args
	ReturnsErr bool
}

// Args describes how a [Call] passes the settings.
type Args interface {
	// render converts the arguments to Go source.
	render(scope *nameScope) renderedArgs
}

// FuncOptions passes each setting as a functional option.
type FuncOptions []Option

// Option is a call of a functional option.
type Option struct {
	Func  Symbol
	Value string // Go literal
}

// RawJSON passes the settings as JSON, in a []byte or an [io.Reader].
type RawJSON struct {
	JSON   string
	Reader bool
	Option *Symbol // functional option receiving the JSON instead of the target
}

// Decoded passes the settings decoded from JSON, or the zero value when JSON is empty.
type Decoded struct {
	JSON    string
	Type    Symbol
	Pointer bool
}
