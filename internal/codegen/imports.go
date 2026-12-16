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
	"cmp"
	"fmt"
	"go/types"
	"path"
	"slices"
	"strings"
)

type importSpec struct {
	Alias   string
	PkgName string
	Path    string
}

// Line formats the import entry for a Go import block.
func (i importSpec) Line() string {
	if i.Alias == i.PkgName {
		return fmt.Sprintf("%q", i.Path)
	}

	return fmt.Sprintf("%s %q", i.Alias, i.Path)
}

type importGroups struct {
	Std []importSpec
	Ext []importSpec
}

// Empty reports whether both standard and external import groups are empty.
func (g importGroups) Empty() bool {
	return len(g.Std) == 0 && len(g.Ext) == 0
}

// nameScope assigns unique names to the imports and generated declarations of a file.
type nameScope struct {
	byPath map[string]importSpec
	used   map[string]bool
	local  string // path of the package containing the file, which is not imported
}

func newNameScope(local string) *nameScope {
	return &nameScope{
		byPath: make(map[string]importSpec),
		used:   make(map[string]bool),
		local:  local,
	}
}

// reserve excludes names from being assigned.
func (s *nameScope) reserve(names ...string) {
	for _, name := range names {
		s.used[name] = true
	}
}

// unique assigns the first available candidate, or a numbered variant of the last one.
func (s *nameScope) unique(candidates ...string) string {
	available := func(name string) bool {
		return !s.used[name] && types.Universe.Lookup(name) == nil
	}

	name := candidates[len(candidates)-1]

	if i := slices.IndexFunc(candidates, available); i >= 0 {
		name = candidates[i]
	} else {
		base := name
		for n := 2; !available(name); n++ {
			name = fmt.Sprintf("%s%d", base, n)
		}
	}

	s.used[name] = true

	return name
}

// addReserved imports a package under the last element of its path. The name must have been reserved.
func (s *nameScope) addReserved(importPath string) {
	name := path.Base(importPath)
	s.byPath[importPath] = importSpec{Alias: name, PkgName: name, Path: importPath}
}

// ref returns the expression for sym, importing its package unless it is the local one.
// A new import is named by the first available of the preferred names and the package name.
func (s *nameScope) ref(sym Symbol, preferred ...string) string {
	if sym.PkgPath == s.local {
		return sym.Name
	}

	spec, ok := s.byPath[sym.PkgPath]
	if !ok {
		spec = importSpec{
			Alias:   s.unique(append(preferred, sym.PkgName)...),
			PkgName: sym.PkgName,
			Path:    sym.PkgPath,
		}
		s.byPath[sym.PkgPath] = spec
	}

	return spec.Alias + "." + sym.Name
}

func (s *nameScope) groups() importGroups {
	var groups importGroups

	for _, spec := range s.byPath {
		if isStdImport(spec.Path) {
			groups.Std = append(groups.Std, spec)
		} else {
			groups.Ext = append(groups.Ext, spec)
		}
	}

	cmpPath := func(a, b importSpec) int {
		return cmp.Compare(a.Path, b.Path)
	}

	slices.SortFunc(groups.Std, cmpPath)
	slices.SortFunc(groups.Ext, cmpPath)

	return groups
}

func isStdImport(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")

	return !strings.ContainsRune(first, '.')
}
