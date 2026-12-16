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

package cli

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"golang.org/x/mod/modfile"

	"fillmore-labs.com/vetconfig/internal/resolve"
)

// paths holds the locations derived from the command line flags.
type paths struct {
	config       string // absolute path of the configuration file
	relConfig    string // configuration file relative to local.Dir
	multichecker string // multichecker output relative to local.Dir, or empty
	local        resolve.LocalPackage
}

func resolvePaths(workDir string, f cliFlags) (paths, error) {
	config := resolvePath(workDir, f.configPath)
	out := resolvePath(workDir, f.outFile)
	outDir := filepath.Dir(out)

	relConfig, err := filepath.Rel(outDir, config)
	if err != nil {
		return paths{}, fmt.Errorf("resolve config path relative to %s: %w", outDir, err)
	}

	var multichecker string
	if f.multicheckerPath != "" {
		if multichecker, err = filepath.Rel(outDir, resolvePath(workDir, f.multicheckerPath)); err != nil {
			return paths{}, fmt.Errorf("resolve multichecker path relative to %s: %w", outDir, err)
		}
	}

	importPath, err := detectImportPath(outDir)
	if err != nil {
		return paths{}, fmt.Errorf("detect import path for %s: %w", outDir, err)
	}

	return paths{
		config:       config,
		relConfig:    relConfig,
		multichecker: multichecker,
		local: resolve.LocalPackage{
			Dir:         outDir,
			PackageName: detectPackageName(outDir),
			ImportPath:  importPath,
			OutFile:     filepath.Base(out),
		},
	}, nil
}

func resolvePath(baseDir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}

	return filepath.Join(baseDir, p)
}

func detectImportPath(dir string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}

	for cur := absDir; ; {
		goModPath := filepath.Join(cur, "go.mod")

		data, err := os.ReadFile(goModPath)
		if err == nil {
			modPath := modfile.ModulePath(data)
			if modPath == "" {
				return "", fmt.Errorf("missing module directive in %s", goModPath)
			}

			rel, err := filepath.Rel(cur, absDir)
			if err != nil {
				return "", err
			}

			if rel == "." {
				return modPath, nil
			}

			return path.Join(modPath, filepath.ToSlash(rel)), nil
		}

		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("no go.mod found above %s", absDir)
		}

		cur = parent
	}
}
