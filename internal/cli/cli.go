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

// Package cli implements the vetconfig command.
package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"fillmore-labs.com/vetconfig/internal/codegen"
	"fillmore-labs.com/vetconfig/internal/config"
	"fillmore-labs.com/vetconfig/internal/resolve"
)

type cliFlags struct {
	configPath       string
	outFile          string
	multicheckerPath string
	autoGet          bool
}

func (f *cliFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.configPath, "config", config.DefaultConfigFile, "path to YAML configuration file")
	fs.StringVar(&f.outFile, "out", codegen.DefaultOutFile, "output path for generated Go file")
	fs.BoolVar(&f.autoGet, "get", false, "run 'go get' for analyzer packages missing from go.mod")
	fs.StringVar(&f.multicheckerPath, "multichecker", "",
		"output directory or .go file for multichecker main (subpackage for go tool, or same-dir //go:build ignore)")
}

// Run generates the files configured by the command line args, with relative paths based on workDir.
//
// An error can have a method Help() string, returning advice for the user.
func Run(args []string, workDir string, stderr io.Writer) error {
	var f cliFlags

	fs := flag.NewFlagSet("vetconfig", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are returned, and must not be printed here too
	f.register(fs)

	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		fs.SetOutput(stderr)
		fs.Usage()

		return nil
	} else if err != nil {
		return err
	}

	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	p, err := resolvePaths(workDir, f)
	if err != nil {
		return err
	}

	rawCfg, err := os.ReadFile(p.config)
	if err != nil {
		return fmt.Errorf("read %s: %w", p.config, err)
	}

	rawCfg = bytes.ReplaceAll(rawCfg, []byte("\r\n"), []byte("\n"))

	var cfg config.Config
	if err := cfg.Decode(bytes.NewReader(rawCfg)); err != nil {
		return fmt.Errorf("load %s: %w", p.config, err)
	}

	// Load runs the go command in this directory.
	if err := createDir(p.local.Dir); err != nil {
		return err
	}

	pkgs, err := resolve.Load(cfg, p.local)
	if missing, ok := errors.AsType[*resolve.MissingPackagesError](err); ok && f.autoGet {
		if err := runGoGet(p.local.Dir, missing.Packages, stderr); err != nil {
			return err
		}

		pkgs, err = resolve.Load(cfg, p.local)
	}

	if err != nil {
		return err
	}

	plan, err := pkgs.Resolve(cfg)
	if err != nil {
		return err
	}

	files, err := codegen.Render(plan, codegen.Options{
		PackageName:      p.local.PackageName,
		ImportPath:       p.local.ImportPath,
		ConfigPath:       filepath.ToSlash(p.relConfig),
		ConfigHash:       sha256.Sum256(rawCfg),
		OutFile:          p.local.OutFile,
		MulticheckerPath: p.multichecker,
	})
	if err != nil {
		return err
	}

	return writeOutputFiles(p.local.Dir, files)
}

func runGoGet(dir string, pkgs []string, stderr io.Writer) error {
	args := append([]string{"get"}, pkgs...)

	// #nosec:G204 - package paths come from validated vetconfig.yaml entries.
	cmd := exec.CommandContext(context.Background(), "go", args...)
	cmd.Dir = dir
	cmd.Stdout = stderr
	cmd.Stderr = stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go get %s: %w", strings.Join(pkgs, " "), err)
	}

	return nil
}

// detectPackageName returns the name declared by the Go files in dir, or one derived from its path if there are none.
func detectPackageName(dir string) string {
	if pkg := packageFromDir(dir); pkg != "" {
		return pkg
	}

	return codegen.SanitizeIdent(filepath.Base(dir))
}

func packageFromDir(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	fset := token.NewFileSet()

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}

		// Skip files excluded from the package, like a multichecker in the same directory.
		if match, err := build.Default.MatchFile(dir, name); err != nil || !match {
			continue
		}

		// Skip generated files, which can be stale after renaming the package.
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.PackageClauseOnly|parser.ParseComments)
		if err != nil || ast.IsGenerated(f) {
			continue
		}

		return f.Name.Name
	}

	return ""
}

func writeOutputFiles(outDir string, files []codegen.File) error {
	for _, f := range files {
		path := filepath.Join(outDir, f.Path)
		if err := createDir(filepath.Dir(path)); err != nil {
			return err
		}

		// #nosec:G306 - generated files are source code, readable like any other.
		if err := os.WriteFile(path, f.Data, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}

	return nil
}

// createDir creates a source directory and its parents, if they do not exist.
func createDir(dir string) error {
	// #nosec:G301 - contains source code, readable like any other.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	return nil
}
