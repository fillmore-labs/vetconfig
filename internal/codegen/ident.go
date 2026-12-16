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
	"go/token"
	"strings"
	"unicode"
)

// SanitizeIdent converts s into a valid Go identifier, replacing invalid runes with '_'.
// If s starts with a digit, an underscore prefix is added.
func SanitizeIdent(s string) string {
	var b strings.Builder

	for _, r := range s {
		if r == '_' || unicode.IsLetter(r) || (b.Len() > 0 && unicode.IsDigit(r)) {
			b.WriteRune(r)
			continue
		}

		if b.Len() == 0 && unicode.IsDigit(r) {
			b.WriteByte('_')
			b.WriteRune(r)

			continue
		}

		b.WriteByte('_')
	}

	if b.Len() == 0 {
		return "_"
	}

	res := b.String()
	if token.Lookup(res) != token.IDENT {
		return "_" + res
	}

	return res
}

// toUnexportedIdent converts a kebab-case or snake_case name into a valid lowerCamelCase Go identifier.
func toUnexportedIdent(s string) string {
	var b strings.Builder

	upperNext := false

	for _, r := range s {
		if r == '-' || r == '_' || r == '.' || r == '/' {
			if b.Len() > 0 {
				upperNext = true
			}

			continue
		}

		if b.Len() == 0 {
			if unicode.IsDigit(r) {
				b.WriteByte('_')
				b.WriteRune(r)

				continue
			}

			if unicode.IsLetter(r) {
				b.WriteRune(unicode.ToLower(r))
				continue
			}

			b.WriteByte('_')

			continue
		}

		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upperNext = true
			continue
		}

		if upperNext {
			b.WriteRune(unicode.ToUpper(r))
			upperNext = false
		} else {
			b.WriteRune(r)
		}
	}

	if b.Len() == 0 {
		return "_"
	}

	res := b.String()
	if token.Lookup(res) != token.IDENT {
		return res + "_"
	}

	return res
}

// toPackageIdent converts s into a lowercase Go identifier suitable for a package import alias.
func toPackageIdent(s string) string {
	res := strings.ToLower(toUnexportedIdent(s))
	if token.Lookup(res) != token.IDENT {
		return res + "_"
	}

	return res
}

// ToExportedIdent converts a kebab-case or snake_case name into an exported PascalCase Go identifier.
func ToExportedIdent(s string) string {
	var b strings.Builder

	upperNext := true

	for _, r := range s {
		if r == '-' || r == '_' || r == '.' || r == '/' {
			upperNext = true
			continue
		}

		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upperNext = true
			continue
		}

		if b.Len() == 0 && unicode.IsDigit(r) {
			b.WriteByte('X')
		}

		if upperNext {
			b.WriteRune(unicode.ToUpper(r))
			upperNext = false
		} else {
			b.WriteRune(r)
		}
	}

	return b.String()
}
