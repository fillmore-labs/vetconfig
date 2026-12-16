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

package resolve

import (
	"fmt"
	"go/types"

	"golang.org/x/tools/go/packages"

	"fillmore-labs.com/vetconfig/internal/codegen"
)

// Packages holds type information for all packages referenced by a configuration.
type Packages struct {
	byPath map[string]*packages.Package
	local  string // path of the package receiving the generated files
}

// constructor describes a function returning one or more analyzers.
type constructor struct {
	codegen.Symbol
	param        types.Type // required parameter, nil for functions taking only functional options
	returnsSlice bool
	returnsErr   bool
}

// declared returns the identifiers declared in the local package, if it has been loaded.
func (p Packages) declared() []string {
	if pkg := p.byPath[p.local]; pkg != nil && pkg.Types != nil {
		return pkg.Types.Scope().Names()
	}

	return nil
}

// lookupAnalyzer finds a variable of type *analysis.Analyzer, or []*analysis.Analyzer when slice is set.
func (p Packages) lookupAnalyzer(pkgPath, name string, slice bool) (codegen.Symbol, error) {
	obj, err := p.lookup(pkgPath, name)
	if err != nil {
		return codegen.Symbol{}, err
	}

	want := "*analysis.Analyzer"
	if slice {
		want = "[]" + want
	}

	if _, ok := obj.(*types.Var); !ok {
		return codegen.Symbol{}, p.unresolved(pkgPath, name, "is not a variable of type "+want)
	}

	if isSlice, ok := analyzerType(obj.Type()); !ok || isSlice != slice {
		return codegen.Symbol{}, p.unresolved(pkgPath, name, fmt.Sprintf("has type %s, want %s", obj.Type(), want))
	}

	return symbolOf(obj), nil
}

// lookupConstructor finds a function that returns analyzers and has at most one required parameter.
func (p Packages) lookupConstructor(pkgPath, name string) (constructor, error) {
	fn, err := p.lookupFunc(pkgPath, name)
	if err != nil {
		return constructor{}, err
	}

	params, results := fn.Signature().Params(), fn.Signature().Results()

	returnsErr := results.Len() == 2 && isErrorType(results.At(1).Type())
	if results.Len() != 1 && !returnsErr {
		return constructor{}, p.unresolved(pkgPath, name, "must return analyzers and an optional error")
	}

	returnsSlice, ok := analyzerType(results.At(0).Type())
	if !ok {
		return constructor{}, p.unresolved(pkgPath, name, "does not return analyzers")
	}

	ctor := constructor{Symbol: symbolOf(fn), returnsSlice: returnsSlice, returnsErr: returnsErr}

	required := params.Len()
	if fn.Signature().Variadic() {
		required--
	}

	switch required {
	case 0:
	case 1:
		ctor.param = params.At(0).Type()
	default:
		return constructor{}, p.unresolved(pkgPath, name, "has more than one required parameter")
	}

	return ctor, nil
}

// lookupOption finds a functional option and the type of its only parameter.
func (p Packages) lookupOption(pkgPath, name string) (option codegen.Symbol, param types.Type, err error) {
	fn, err := p.lookupFunc(pkgPath, name)
	if err != nil {
		return codegen.Symbol{}, nil, err
	}

	sig := fn.Signature()
	if sig.Params().Len() != 1 || sig.Variadic() {
		return codegen.Symbol{}, nil, p.unresolved(pkgPath, name, "must have exactly one parameter, which is not variadic")
	}

	return symbolOf(fn), sig.Params().At(0).Type(), nil
}

func (p Packages) lookupFunc(pkgPath, name string) (*types.Func, error) {
	obj, err := p.lookup(pkgPath, name)
	if err != nil {
		return nil, err
	}

	fn, ok := obj.(*types.Func)
	if !ok {
		return nil, p.unresolved(pkgPath, name, "is not a function")
	}

	for _, vars := range [...]*types.Tuple{fn.Signature().Params(), fn.Signature().Results()} {
		for v := range vars.Variables() {
			if isInvalid(v.Type()) {
				return nil, p.unresolved(pkgPath, name, "has unresolved types in its signature")
			}
		}
	}

	return fn, nil
}

func (p Packages) lookup(pkgPath, name string) (types.Object, error) {
	if pkg := p.byPath[pkgPath]; pkg != nil && pkg.Types != nil {
		if obj := pkg.Types.Scope().Lookup(name); obj != nil {
			return obj, nil
		}
	}

	return nil, p.unresolved(pkgPath, name, "is not declared")
}

// unresolved returns an [UnresolvedSymbolError], adding the first error in a broken package as the likely cause.
func (p Packages) unresolved(pkgPath, name, reason string) error {
	e := &UnresolvedSymbolError{PkgPath: pkgPath, Name: name, Reason: reason}

	if pkg := p.byPath[pkgPath]; pkg != nil && len(pkg.Errors) > 0 {
		e.Err = pkg.Errors[0]
	}

	return e
}

// settingsType returns the struct or string-keyed map that t is or points to,
// if the generated file can refer to it.
func (p Packages) settingsType(t types.Type) (settings codegen.Symbol, isPointer, ok bool) {
	if ptr, isPtr := types.Unalias(t).(*types.Pointer); isPtr {
		isPointer = true
		t = ptr.Elem()
	}

	// Keep aliases, since they can export a type declared in an internal package.
	named, isNamed := t.(interface {
		Obj() *types.TypeName
		TypeArgs() *types.TypeList
	})
	if !isNamed || named.TypeArgs().Len() > 0 || !isJSONConfigUnderlying(t.Underlying()) {
		return codegen.Symbol{}, false, false
	}

	obj := named.Obj()
	if obj.Pkg() == nil || !obj.Exported() && obj.Pkg().Path() != p.local {
		return codegen.Symbol{}, false, false
	}

	return symbolOf(obj), isPointer, true
}

func symbolOf(obj types.Object) codegen.Symbol {
	return codegen.Symbol{PkgPath: obj.Pkg().Path(), PkgName: obj.Pkg().Name(), Name: obj.Name()}
}

func isIOReader(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}

	obj := named.Obj()

	return obj.Pkg() != nil && obj.Pkg().Path() == "io" && obj.Name() == "Reader"
}

func isByteSlice(t types.Type) bool {
	slice, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}

	basic, ok := slice.Elem().(*types.Basic)

	return ok && basic.Kind() == types.Byte
}

// analyzerType reports whether t is *analysis.Analyzer or a slice of it.
func analyzerType(t types.Type) (isSlice, ok bool) {
	u := types.Unalias(t)
	if slice, isSl := u.(*types.Slice); isSl {
		return true, isAnalyzerPtr(slice.Elem())
	}

	return false, isAnalyzerPtr(u)
}

func isAnalyzerPtr(t types.Type) bool {
	ptr, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}

	named, ok := types.Unalias(ptr.Elem()).(*types.Named)
	if !ok {
		return false
	}

	obj := named.Obj()
	if obj.Pkg() == nil || obj.Name() != "Analyzer" {
		return false
	}

	pkgPath := obj.Pkg().Path()

	return pkgPath == "go/analysis" || pkgPath == "golang.org/x/tools/go/analysis"
}

func isErrorType(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

// isInvalid reports whether t, or the type it points to or is a slice of, could not be resolved.
func isInvalid(t types.Type) bool {
	for {
		switch u := types.Unalias(t).(type) {
		case *types.Pointer:
			t = u.Elem()
		case *types.Slice:
			t = u.Elem()
		default:
			return u == types.Typ[types.Invalid]
		}
	}
}

func isJSONConfigUnderlying(t types.Type) bool {
	switch u := t.(type) {
	case *types.Struct:
		return true
	case *types.Map:
		basic, ok := u.Key().Underlying().(*types.Basic)
		return ok && basic.Kind() == types.String
	default:
		return false
	}
}
