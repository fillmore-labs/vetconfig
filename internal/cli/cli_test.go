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

package cli_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"

	"fillmore-labs.com/vetconfig/internal/cli"
	"fillmore-labs.com/vetconfig/internal/resolve"
)

func TestMain(m *testing.M) {
	// The test module is self-contained, so nothing has to be downloaded.
	if err := os.Setenv("GOPROXY", "off"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	m.Run()
}

// TestRunDetectsPackage checks that the generated package and the multichecker importing it agree on names and paths.
func TestRunDetectsPackage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		dir  string
	}{
		{name: "existing_go_file", dir: "reader/analyzer"},
		{name: "stale_and_ignored_files", dir: "renamed"},
		{name: "directory_name", dir: "go-lint"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := filepath.Join(newModule(t), tt.dir)
			writeConfig(t, dir, "example.com/app/suite")

			if err := cli.Run([]string{"-multichecker=./vettool"}, dir, io.Discard); err != nil {
				t.Fatalf("Run in %s: %v", tt.dir, err)
			}

			goBuild(t, dir)
		})
	}
}

// TestRunNewOutputDirectory checks that a missing output directory is created.
func TestRunNewOutputDirectory(t *testing.T) {
	t.Parallel()

	root := newModule(t)
	writeConfig(t, root, "example.com/app/suite")

	out := filepath.Join("new", "vet", "vetconfig_gen.go")
	if err := cli.Run([]string{"-out", out}, root, io.Discard); err != nil {
		t.Fatalf("Run with -out %s: %v", out, err)
	}

	goBuild(t, filepath.Dir(filepath.Join(root, out)))
}

func TestRunFlags(t *testing.T) {
	t.Parallel()

	var stderr strings.Builder

	// The caller prints the error.
	if err := cli.Run([]string{"-unknown"}, t.TempDir(), &stderr); err == nil || stderr.Len() > 0 {
		t.Errorf("Run with an unknown flag got error %v and output %q, want an error and no output", err, stderr.String())
	}

	if err := cli.Run([]string{"-h"}, t.TempDir(), &stderr); err != nil || stderr.Len() == 0 {
		t.Errorf("Run with -h got error %v and output %q, want no error and the usage", err, stderr.String())
	}
}

func TestRunMissingModule(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(newModule(t), "vet")
	writeConfig(t, dir, "example.com/late")

	err := cli.Run(nil, dir, io.Discard)
	if _, ok := errors.AsType[*resolve.MissingPackagesError](err); !ok {
		t.Fatalf("Run without -get got error %v, want *resolve.MissingPackagesError", err)
	}

	if err := cli.Run([]string{"-get"}, dir, io.Discard); err != nil {
		t.Fatalf("Run with -get: %v", err)
	}

	goBuild(t, dir)
}

// writeConfig writes a configuration using the analyzers in pkg to dir.
func writeConfig(t *testing.T, dir, pkg string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}

	data := "version: 1\nanalyzers: {a: {pkg: " + pkg + "}}\n"
	if err := os.WriteFile(filepath.Join(dir, "vetconfig.yaml"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// goBuild fails the test when the packages in dir do not compile.
func goBuild(t *testing.T, dir string) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "go", "build", "./...")
	cmd.Dir = dir

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("go build ./... in %s: %v\n%s", dir, err, out)
	}
}

// newModule extracts the test module into a temporary directory.
func newModule(t *testing.T) string {
	t.Helper()

	archive, err := txtar.ParseFile(filepath.Join("..", "codegen", "testdata", "module.txtar"))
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
