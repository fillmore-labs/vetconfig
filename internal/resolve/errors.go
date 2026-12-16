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
	"strings"
)

// MissingPackagesError reports analyzer packages referenced in vetconfig.yaml
// that are not yet required by go.mod.
type MissingPackagesError struct {
	Packages []string
}

// Error implements the error interface.
func (e *MissingPackagesError) Error() string {
	return "missing modules in go.mod: " + strings.Join(e.Packages, ", ")
}

// Help explains how to add the missing modules.
func (e *MissingPackagesError) Help() string {
	return fmt.Sprintf("Re-run vetconfig with -get, or run:\n\n\tgo get %s\n", strings.Join(e.Packages, " "))
}

// UnresolvedSymbolError reports a configured Go symbol that does not exist or cannot be used as configured.
type UnresolvedSymbolError struct {
	PkgPath string
	Name    string
	Reason  string
	Err     error // first error in the package, which is the likely cause, or nil
}

// Error implements the error interface.
func (e *UnresolvedSymbolError) Error() string {
	msg := fmt.Sprintf("%s.%s %s", e.PkgPath, e.Name, e.Reason)

	if e.Err != nil {
		msg += fmt.Sprintf(" (package has errors: %v)", e.Err)
	}

	return msg
}

// Unwrap returns the underlying error.
func (e *UnresolvedSymbolError) Unwrap() error {
	return e.Err
}

// UnsupportedSettingError reports a setting that cannot be passed to its functional option.
type UnsupportedSettingError struct {
	Key   string
	Value string // formatted value
	Type  string // parameter type of the option
}

// Error implements the error interface.
func (e *UnsupportedSettingError) Error() string {
	return fmt.Sprintf("setting %q: cannot pass %s as %s to a functional option", e.Key, e.Value, e.Type)
}

// Help explains the alternatives.
func (e *UnsupportedSettingError) Help() string {
	return "Functional options support only bool, int, and string. " +
		"Use config-option or adapter to pass other settings as JSON.\n"
}
