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

// Command vetconfig generates Go analyzer suites, drift-detection tests,
// and optional multichecker runners from vetconfig.yaml.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"fillmore-labs.com/vetconfig/internal/cli"
)

func main() {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "vetconfig: %v\n", err)
		os.Exit(1)
	}

	if err := cli.Run(os.Args[1:], wd, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "vetconfig: %v\n", err)

		printHelp(os.Stderr, err)

		os.Exit(1)
	}
}

// printHelp prints the advice of all errors in the chain of err that have some.
func printHelp(w io.Writer, err error) {
	type helper interface {
		error
		Help() string
	}

	for {
		h, ok := errors.AsType[helper](err)
		if !ok {
			return
		}

		_, _ = fmt.Fprint(w, h.Help())

		err = errors.Unwrap(h)
	}
}
