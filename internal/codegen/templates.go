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
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

const (
	analyzersTmpl    = "analyzers.go.tmpl"
	driftTestTmpl    = "drift_test.go.tmpl"
	multiCheckerTmpl = "multichecker.go.tmpl"
)

func codeTemplates() (*template.Template, error) {
	return template.New("").
		Option("missingkey=error").
		Funcs(template.FuncMap{
			"quote":    strconv.Quote,
			"goString": formatGoString,
		}).
		ParseFS(templateFS, "templates/*.tmpl")
}

func executeGoTemplate(tmpl *template.Template, name string, data any) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		return nil, fmt.Errorf("execute template %s: %w", name, err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format %s: %w\n%s", name, err, buf.String())
	}

	return formatted, nil
}

const (
	jsonTargetLineWidth = 100
	jsonMaxLineWidth    = 120
	jsonFirstLinePrefix = 4 + len("const configJSON = ")
	jsonContLinePrefix  = 8
	jsonWrapOverhead    = 4
)

func formatGoString(s string) string {
	useRaw := !strings.ContainsRune(s, '`') && !strings.ContainsAny(s, "\r\n")

	if single := formatSingleGoString(s, useRaw); jsonFirstLinePrefix+len(single) <= jsonMaxLineWidth {
		return single
	}

	var chunks []string

	rest := s
	for prefix := jsonFirstLinePrefix; rest != ""; prefix = jsonContLinePrefix {
		if rem := formatSingleGoString(rest, useRaw); prefix+len(rem) <= jsonMaxLineWidth {
			chunks = append(chunks, rem)
			break
		}

		budget := jsonTargetLineWidth - prefix - jsonWrapOverhead
		n := splitJSONChunk(rest, budget, useRaw)
		chunks = append(chunks, formatSingleGoString(rest[:n], useRaw))
		rest = rest[n:]
	}

	return strings.Join(chunks, " +\n\t\t")
}

func formatSingleGoString(s string, useRaw bool) string {
	if useRaw {
		return "`" + s + "`"
	}

	return strconv.Quote(s)
}

func splitJSONChunk(s string, budget int, useRaw bool) int {
	var width, lastValid, lastDelim int

	for i, r := range s {
		rw := runeDisplayWidth(r, useRaw)
		if lastValid > 0 && width+rw > budget {
			break
		}

		width += rw
		next := i + utf8.RuneLen(r)
		lastValid = next

		if isJSONDelimiter(r) {
			lastDelim = next
		}
	}

	if lastDelim > 0 && lastDelim >= lastValid/2 {
		return lastDelim
	}

	return lastValid
}

func runeDisplayWidth(r rune, useRaw bool) int {
	if useRaw {
		return 1
	}

	return len(strconv.Quote(string(r))) - 2
}

func isJSONDelimiter(r rune) bool {
	switch r {
	case ',', ':', '{', '[', '}', ']':
		return true
	default:
		return false
	}
}
