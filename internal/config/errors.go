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

package config

import "fmt"

// InvalidConfigError reports an invalid configuration.
type InvalidConfigError struct {
	Analyzer string // key of the invalid entry, empty for top-level errors
	Field    string // name of the invalid field, empty when the error is not specific to one
	Err      error
}

// Error implements the error interface.
func (e *InvalidConfigError) Error() string {
	msg := e.Err.Error()

	if e.Field != "" {
		msg = e.Field + ": " + msg
	}

	if e.Analyzer != "" {
		msg = fmt.Sprintf("analyzer %q: %s", e.Analyzer, msg)
	}

	return msg
}

// Unwrap returns the underlying error.
func (e *InvalidConfigError) Unwrap() error {
	return e.Err
}
