# vetconfig

[![Go Reference](https://pkg.go.dev/badge/fillmore-labs.com/vetconfig.svg)](https://pkg.go.dev/fillmore-labs.com/vetconfig)
[![GitHub](https://github.com/fillmore-labs/vetconfig/actions/workflows/test.yaml/badge.svg?branch=main)](https://github.com/fillmore-labs/vetconfig/actions/workflows/test.yaml?query=branch%3Amain)
[![License](https://img.shields.io/badge/license-Apache--2.0-green)](https://www.apache.org/licenses/LICENSE-2.0)

`vetconfig` is a [`//go:generate`](https://go.dev/blog/generate) code generator for Go 1.28's
[`GOEXPERIMENT=vetfiles`](https://go.dev/issue/82464) analysis driver (`go test`) and Go 1.26+
[`multichecker`](https://pkg.go.dev/golang.org/x/tools/go/analysis/multichecker) /
[`go tool`](https://go.dev/ref/mod#go-mod-file-tool) workflows.

From a single `vetconfig.yaml` file declaring linters by Go import path, `vetconfig` writes:

1. `vetconfig_gen.go`: an exported analyzer `Suite` with generated, hermetic configuration.
2. `vetconfig_gen_test.go`: a `TestVetConfigSuiteUpToDate` test that fails `go test` whenever `vetconfig.yaml` changes
   without re-running `go generate`.
3. Optionally, a `multichecker` `main` package (`-multichecker=./vettool`) usable with `go tool` on Go 1.26+.

## Installation

Add `vetconfig` as a Go tool in your module:

```sh
go get -tool fillmore-labs.com/vetconfig
```

## Quick start

1. Create a dedicated package (for example `internal/vet/vet.go`):

   ```go
   package vet

   //go:generate go tool vetconfig -get -multichecker=./vettool
   ```

2. Add `internal/vet/vetconfig.yaml`:

   ```yaml
   ---
   version: 1
   suite: Suite

   analyzers:
     errortype:
       pkg: fillmore-labs.com/errortype/analyzer
       settings:
         recommended: true
         check-unused: true
         unchecked-assert: true
     staticcheck:
       pkg: fillmore-labs.com/vetconfig/adapters/staticcheck
       settings:
         checks:
           - all
           - -ST1000
           - -ST1012
     shadow:
       pkg: golang.org/x/tools/go/analysis/passes/shadow
       flags:
         strict: true
   ```

3. Fetch the configured analyzer modules, generate the suite, and tidy dependencies:

   ```sh
   go generate ./...
   go mod tidy
   ```

   If you don't want missing dependencies added to `go.mod` automatically, omit `-get` from the `go:generate` directive
   and fetch the analyzer packages manually before generating:

   ```sh
   go get \
     fillmore-labs.com/errortype/analyzer \
     fillmore-labs.com/vetconfig/adapters/staticcheck \
     golang.org/x/tools/go/analysis/passes/shadow
   ```

4. Run on Go 1.26 / 1.27:

   ```sh
   go run ./internal/vet/vettool ./...
   ```

   Or with `go tool`:

   ```sh
   go get -tool example.com/myrepo/internal/vet/vettool
   go tool vettool ./...
   ```

5. Run on Go 1.28+ with `GOEXPERIMENT=vetfiles`:

   Add a `go.vet` file at your module root:

   ```text
   enable ./... example.com/myrepo/internal/vet.Suite[*]
   ```

   Then run:

   ```sh
   GOEXPERIMENT=vetfiles go test ./...
   ```

   Inspect the active analyzer tree using `-debug-vetconfig`:

   ```sh
   GOEXPERIMENT=vetfiles go test -debug-vetconfig
   ```

## CLI Flags

```sh
go tool vetconfig [flags]
```

- `-config`: path to YAML configuration file (default `vetconfig.yaml`).
- `-out`: output path for generated Go file (default `vetconfig_gen.go`). Derives `<stem>_test.go`.
- `-get`: run `go get` automatically for analyzer packages missing from `go.mod`.
- `-multichecker`: output directory or `.go` file for a `multichecker` `main` package:
  - Passing a subpackage directory (e.g., `-multichecker=./vettool`) generates `vettool/main.go` with no build tag so it
    can be registered as a `go.mod` `tool`.
  - Passing a `.go` file in the same directory as `-out` (e.g., `-multichecker=vetconfig_main.go`) adds
    `//go:build ignore`, runnable via `go run ./internal/vet/vetconfig_main.go ./...`.

Package name (existing `.go` files, or directory basename) and import path (`go.mod`) are auto-detected.

## Configuration

Every entry under `analyzers:` names one analyzer and tells `vetconfig` how to obtain it. All Go symbols are given as
qualified `import/path.Symbol`, or as `pkg:` plus a bare `Symbol`. Local symbols in the package that holds the generated
file may omit `pkg:`.

### Choosing a mode

| The linter you want to use has                        | Try                               | Section                                                                   |
| ----------------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------- |
| An exported `*analysis.Analyzer` variable             | `var:` (or `pkg:` + `flags:`)     | [Analyzer variable](#analyzer-variable)                                   |
| An exported `[]*analysis.Analyzer`                    | `suite:`                          | [Analyzer suite](#analyzer-suite)                                         |
| `New(opts ...Option)` with `With<Name>` options       | `constructor:` + `settings:`      | [Constructor with options](#constructor-with-options)                     |
| A constructor taking a settings struct or map         | `constructor:` + `settings:`      | [Constructor with a settings struct](#constructor-with-a-settings-struct) |
| A constructor taking an option that reads a config    | `constructor:` + `config-option:` | [Constructor with a config reader](#constructor-with-a-config-reader)     |
| Something else, or settings that need custom decoding | `adapter:`                        | [Adapters](#adapters)                                                     |
| Something `vetconfig` can figure out                  | only `pkg:`                       | [Auto-detection](#auto-detection)                                         |

`settings:` is converted to JSON at `go generate` time and compiled into the generated file. Unknown fields are
rejected, so typos in your configuration fail early.

### Analyzer variable

For a plain analyzer such as
[`golang.org/x/tools/go/analysis/passes/shadow`](https://pkg.go.dev/golang.org/x/tools/go/analysis#Analyzer), reference
the variable with `var:`. If the analyzer has flags, set them with `flags:`:

```yaml
analyzers:
  shadow:
    var: golang.org/x/tools/go/analysis/passes/shadow.Analyzer
    flags:
      strict: true
```

Flags are applied in sorted key order through [`Flags.Set`](https://pkg.go.dev/flag#FlagSet.Set). An invalid flag does
not panic; the analyzer reports the error when it runs. `flags:` values must be scalars. If flag order matters, use an
[adapter](#adapters).

### Analyzer suite

Use `suite:` for a package exporting a `[]*analysis.Analyzer`. All its analyzers are added to your suite:

```yaml
analyzers:
  xvet:
    suite: golang.org/x/tools/go/analysis/suite/vet.Suite
```

Individual members can still be disabled per directory in `go.vet` with `disable ./... <your suite>[name]`.

### Constructor with options

If the constructor takes functional options, each key in `settings:` is mapped to `With<Key>` (keys are sorted and
converted to exported names). Options must take a single `bool`, integer, or `string`. Pass anything else as JSON, with
a [config reader](#constructor-with-a-config-reader) or an [adapter](#adapters):

```yaml
analyzers:
  scopeguard:
    constructor: fillmore-labs.com/scopeguard/analyzer.New
    settings:
      scope: true
      shadow: true
      nested-assign: true
```

generates

```go
scopeguard.New(
	scopeguard.WithNestedAssign(true),
	scopeguard.WithScope(true),
	scopeguard.WithShadow(true),
)
```

### Constructor with a settings struct

If the constructor takes a single struct or string-keyed map (value or pointer), `settings:` is unmarshaled into that
type with `encoding/json` and `DisallowUnknownFields`:

```yaml
analyzers:
  depguard:
    constructor: github.com/OpenPeeDeeP/depguard/v2.NewAnalyzer
    settings:
      main:
        deny:
          math/rand$: use math/rand/v2
```

Settings types that use `mapstructure`-only tags or need defaults are better served by an [adapter](#adapters).

### Constructor with a config reader

If the constructor accepts an option that reads a JSON configuration, name that option with `config-option:`. The
`settings:` are passed as a reader:

```yaml
analyzers:
  errortype:
    constructor: fillmore-labs.com/errortype/analyzer.New
    config-option: WithConfig
    settings:
      recommended: true
```

generates

```go
errortype.New(errortype.WithConfig(strings.NewReader(`{"recommended":true}`)))
```

### Adapters

An adapter is a function that takes your settings and returns an analyzer. It may take a struct or map, an `io.Reader`,
or a `[]byte` (the settings as JSON), and returns `*analysis.Analyzer` or `[]*analysis.Analyzer`, with an optional
`error`.

Use adapters when a linter needs custom decoding, defaults, or no process-wide state at analysis time. Write one in your
`vet` package:

```go
package vet

import (
	"encoding/json/v2"
	"fmt"
	"io"

	"github.com/OpenPeeDeeP/depguard/v2"
	"golang.org/x/tools/go/analysis"
)

func buildDepguard(r io.Reader) (*analysis.Analyzer, error) {
	var settings depguard.LinterSettings
	if err := json.UnmarshalRead(r, &settings, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("decode depguard settings: %w", err)
	}

	return depguard.NewAnalyzer(&settings)
}
```

and wire it without `pkg:`:

```yaml
analyzers:
  depguard:
    adapter: buildDepguard
    settings:
      main:
        deny:
          math/rand$: use math/rand/v2
```

For `depguard` you don't need this: `NewAnalyzer`'s settings type has JSON tags, so the `constructor:` form above writes
the adapter for you.

#### `vetconfig` Adapters

Some popular linters read configuration files or rely on global state, which hermetic `vetfiles` runs don't allow
because it would break caching. These adapters (separate modules, so you only depend on what you use) compile the
configuration in instead. Check [the adapters repository](https://github.com/fillmore-labs/vetconfig-adapters) for a
list.

### Auto-detection

When only `pkg:` is given, `vetconfig` inspects the package with
[`golang.org/x/tools/go/packages`](https://pkg.go.dev/golang.org/x/tools/go/packages) and picks the first match:

| `flags:` | `settings:` | Looked up, in order                                                                                                                              |
| -------- | ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| yes      | -           | `Analyzer` variable (flags are set on it)                                                                                                        |
| no       | no          | `Analyzer`; `Suite` / `Analyzers`; adapter `Analyzers` / `FromConfig` / `NewFromConfig`; `New()`                                                 |
| no       | yes         | adapter `Analyzers` / `FromConfig` / `NewFromConfig`; `New` + `WithConfig(io.Reader)`; `New` with a settings parameter or `With<Option>` options |

Every configured symbol must exist when `vetconfig` runs, so write a local adapter before referring to it. Type errors
elsewhere in the package holding the generated file are fine.

The examples above for `shadow`, `scopeguard`, and `staticcheck` rely on this. If detection picks the wrong thing, state
the mode explicitly as shown in the previous sections.

## Hermeticity

The Go 1.28 `vetfiles` driver runs analyzers
[hermetically](https://go.googlesource.com/proposal/+/refs/changes/01/859301/6/design/82464-go-test-analyzers.md#well-behaved-analyzers):
they must not read configuration files, arbitrary environment variables, or files other than their inputs. `vetconfig`
therefore compiles all settings into Go code. `go test` checks this by default (`-debug-vethermetic` defaults to `true`)
and fails analyzers that break the rule, so a plain run tells you whether a suite complies:

```sh
GOEXPERIMENT=vetfiles go test ./...
```

Not every linter can comply. Known limitations of the shipped adapters are documented in their READMEs (for example,
`revive` rules that type-check packages themselves are not available, and Staticcheck check `SA9007` may read
environment variables through [`os.UserCacheDir`](https://pkg.go.dev/os#UserCacheDir); exclude it with `-SA9007` if
triggered).

## Links

- [Introductory blog post](https://blog.fillmore-labs.com/posts/static-analysis-1/)
- [Release notes](https://go.dev/doc/go1.28#vetfiles)
- [Proposed design](https://go.googlesource.com/proposal/+/refs/changes/01/859301/6/design/82464-go-test-analyzers.md)

## License

Licensed under the Apache License 2.0. See [LICENSE](LICENSE) for details.
