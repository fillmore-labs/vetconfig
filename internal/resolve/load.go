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
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"fillmore-labs.com/vetconfig/internal/config"
)

// LocalPackage describes the local package, which receives the generated files.
type LocalPackage struct {
	Dir         string // absolute path
	PackageName string
	ImportPath  string
	OutFile     string // name of the generated file in Dir
}

// Load type-checks all packages referenced by cfg. It is the only step that runs the go command.
//
// The local package is loaded only when cfg refers to it, and may contain type errors: regenerating could be what
// fixes them. Its generated file is ignored.
//
// Load returns a [*MissingPackagesError] when packages are not provided by any module in go.mod.
func Load(cfg config.Config, local LocalPackage) (Packages, error) {
	pkgPaths := make(map[string]struct{}, len(cfg.Analyzers))

	for _, ac := range cfg.Analyzers {
		pkgPath, _ := ac.Target()
		pkgPaths[cmp.Or(pkgPath, local.ImportPath)] = struct{}{}
	}

	loadCfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes,
		Dir:  local.Dir,
	}

	// Replace a stale generated file, which could declare conflicting symbols or have a different package name.
	// This is not free: with an overlay go/packages type-checks everything from source instead of using export data.
	if _, ok := pkgPaths[local.ImportPath]; ok {
		loadCfg.Overlay = map[string][]byte{
			filepath.Join(local.Dir, local.OutFile): []byte("package " + local.PackageName + "\n"),
		}
	}

	loaded, err := packages.Load(loadCfg, slices.Sorted(maps.Keys(pkgPaths))...)
	if err != nil {
		return Packages{}, fmt.Errorf("load packages: %w", err)
	}

	var (
		byPath  = make(map[string]*packages.Package, len(loaded))
		missing []string
		errs    []error
	)

	for _, pkg := range loaded {
		switch {
		case len(pkg.Errors) == 0, pkg.PkgPath == local.ImportPath:
			byPath[pkg.PkgPath] = pkg

		case isMissingPackageError(pkg.Errors):
			missing = append(missing, pkg.PkgPath)

		default:
			errs = append(errs, fmt.Errorf("load package %s: %w", pkg.PkgPath, pkg.Errors[0]))
		}
	}

	if len(missing) > 0 {
		slices.Sort(missing)

		return Packages{}, &MissingPackagesError{Packages: missing}
	}

	if len(errs) > 0 {
		return Packages{}, errors.Join(errs...)
	}

	return Packages{byPath: byPath, local: local.ImportPath}, nil
}

// isMissingPackageError checks for [cmd/go/internal/modload.ImportMissingError]
// and [cmd/go/internal/modload.ImportMissingSumError].
//
// See also issue [#43653].
//
// [#43653]: https://go.dev/issues/43653
func isMissingPackageError(errs []packages.Error) bool {
	for _, err := range errs {
		if err.Kind != packages.ListError {
			continue
		}

		if strings.Contains(err.Msg, "no required module provides package") ||
			strings.Contains(err.Msg, "is replaced but not required") ||
			strings.Contains(err.Msg, "missing go.sum entry") {
			return true
		}
	}

	return false
}
