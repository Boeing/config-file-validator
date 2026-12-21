# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- Keep a line after an INI value ending in a backslash (ex: a `.gitconfig` alias split across lines) as part of that value when formatting, as git and the INI validator read it. The formatter previously reformatted it as a new key, which changed the value (`--format=%h` became `--format = %h`) or failed with `key-value delimiter not found`.
- Keep anchor and tag tokens from shifting YAML block scalar indentation after a sequence dash.
- Update the website's transitive `css-what` and `websocket-driver` dependencies.
- Indent YAML block scalar content past the key column when the key follows a sequence dash (ex: `- sh: |`). The formatter previously indented it relative to the dash and produced invalid YAML.
- Keep the value of YAML block scalars with an explicit indent indicator (ex: `-   sh: |2`) when the formatter removes extra spaces after a sequence dash. The content previously stayed in place while the key moved, which added leading spaces to the value.
- Include URL query strings in SchemaStore cache keys so schemas fetched from different query parameters no longer collide in the local cache.
- Fix relative references in remote SchemaStore schemas by resolving them against the original URL, reusing cached schema content.
- Correct the command-line test paths in the contributor guide.
- Report a schema reference with an unsupported URL scheme, such as `vscode://schemas/settings/machine`, as a validation failure that names the scheme and the URL and points to `--schema-map`, instead of `no URLLoader registered`.
- Decode Properties Unicode escape sequences using their 16-bit encoding range.
- Accept indented multi-line INI values (`.flake8`, `.coveragerc`, `pytest.ini`, `tox.ini`) and keep them intact when formatting, instead of reporting a syntax error or splitting continuation lines into new keys.
- Fix MegaLinter OSV and Trivy failures by upgrading Go and vulnerable dependencies, enabling compatible Go toolchain selection, and removing obsolete OSV ignores.
- Upgrade `golang.org/x/net` to v0.64.0 to address CVE-2026-97044 and CVE-2026-97047.
- Refresh website dependencies and override vulnerable transitive packages to eliminate critical npm audit findings.
- Streamline CI by running golangci-lint on Linux only and avoiding duplicate MegaLinter runs for pull request branches.
- Check for the latest Go 1.26 patch in CI instead of selecting an older cached toolchain that does not satisfy go.mod.
- Sanitize cache directory host names and support rooted POSIX-style paths in justfile import resolution for cross-platform compatibility (#722).
- Upgrade vulnerable transitive website dependencies `cross-spawn` and `websocket-driver`.

## [3.0.0] - 2026-09-30

### Added

- Subcommands: `cfv check`, `cfv format`, `cfv version`, `cfv help`. Running `cfv .` without a subcommand dispatches to `check`.
- Formatting for JSON, JSONC, YAML, TOML, HCL, XML, INI, Properties, and ENV. `cfv check` detects formatting issues alongside syntax and schema errors. `cfv check --fix` fixes everything. `cfv format --diff` previews changes.
- Two-tier config resolution: `.cfv.toml` as sole authority (Tier 1), or auto-detection of `.prettierrc`, `taplo.toml`, `.yamlfmt`, and `.editorconfig` (Tier 2). Format-ignore files (`.prettierignore`, taplo `exclude`, `.yamlfmtignore`) respected in Tier 2.
- `--watch` flag for `cfv check` — re-validates changed files on save.
- CUE (`.cue`) syntax validation.
- `--merge-sarif` / `--merge-sarif-dir` for combining external SARIF runs into the cfv report.
- Schema validation for Properties via `--schema-map`.

### Changed

- **Breaking:** Binary renamed from `validator` to `cfv`. Update scripts: `validator .` → `cfv check .`.
- **Breaking:** JSON, JSONC, TOML, and TOON no longer resolve schemas from `$schema` in documents. Use `--schema-map`, `--schemastore`, or `.cfv.toml [schema-map]`.
- JSON Schema validation migrated from `gojsonschema` to `santhosh-tekuri/jsonschema/v6`.

### Fixed

- XML DTD validation only runs when a DOCTYPE is present (closes #546).
- Local schema paths encoded as file URLs on Windows (closes #550).

## [2.2.0] - 2026-04-27

### Added

- Justfile syntax validation (`.just`, `justfile`, `Justfile`, `.justfile`) via embedded justfile parser (`pkg/validator/justfile`)
- `--gitignore` flag to skip files and directories matched by `.gitignore` patterns, including nested `.gitignore` files, `.git/info/exclude`, and global git ignore config. Supported via CLI flag, `CFV_GITIGNORE` env var, and `gitignore = true` in `.cfv.toml`.
- Automatic file type detection from GitHub Linguist's `languages.yml` via `go generate`
- ~90 known filenames auto-detected (`.babelrc`, `tsconfig.json`, `Pipfile`, `pom.xml`, `.gitconfig`, etc.)
- SchemaStore now resolves schemas for extensionless known files (`.babelrc`, `.clangd`, etc.)
- JSON and JSONC treated as a family for `--file-types` and `--exclude-file-types`
- `go generate` step in CI pipeline to keep Linguist data fresh
- CI lint check to ensure generated files are committed up to date

### Fixed

- KnownFiles now take priority over extension matching in the finder, so `tsconfig.json` resolves to JSONC (not JSON)
- Extension exclusion cache no longer prevents known files from being found
- Linguist known files that conflict with dedicated validators are automatically excluded (e.g. `.editorconfig` stays with EditorConfig, not INI)
- `--exclude-file-types` now excludes files by resolved file type, including extensionless known files like `.gitconfig` and `justfile`


### Changed

- Refactored package-level globals (`GroupOutput`, `Quiet`, `RequireSchema`, `NoSchema`, `SchemaMap`, `SchemaStore`) in the `cli` package into fields on the `CLI` struct, improving concurrency safety and enabling per-instance configuration
- **BREAKING:** `--schemastore` is now a boolean flag that enables remote schema lookup using an embedded SchemaStore catalog. Use `--schemastore-path` to point to a local clone.

### Fixed

- `--depth=0` with trailing slash on search path no longer recurses into subdirectories

### Added

- Configuration file support (`.cfv.toml`): auto-discovered in current and parent directories, or specified with `--config`
- `.cfv.toml` is validated against an embedded JSON Schema — typos and invalid values are caught immediately
- `--config` flag to specify a config file path explicitly
- `--no-config` flag to disable automatic config file discovery
- Stdin support: use `-` as the search path with `--file-types` to validate piped input (e.g., `echo '{"key": "value"}' | validator --file-types=json -`)
- Exit code granularity: exit code 0 for success, 1 for validation errors, 2 for runtime/configuration errors
- JSONC file type support (`.jsonc` extension) with full syntax validation including comments and trailing commas
- JSONC schema validation (`$schema` property, `--schema-map`, `--schemastore`)
- `.tf` and `.tfvars` extensions now recognized as HCL files
- Pre-commit hook support (`.pre-commit-hooks.yaml`) with `config-file-validator` and `config-file-validator-full` hooks
- Embedded SchemaStore catalog in the binary for zero-setup schema lookup
- Remote schema fetching: `--schemastore` now fetches schemas over HTTPS without requiring a local clone
- Schema caching: fetched schemas are cached in `~/.cache/cfv/schemas/` (or `$XDG_CACHE_HOME/cfv/schemas/`) with a 24-hour TTL
- `--schemastore-path` flag for air-gapped environments using a local SchemaStore clone (implies `--schemastore`)
- `CFV_SCHEMASTORE_PATH` environment variable for `--schemastore-path`
- Release workflow now updates the embedded SchemaStore catalog before building binaries

## [2.1.0] - 2026-04-09

### Added

- SARIF reporter now includes `region` with `startLine`/`startColumn` for inline PR annotations in GitHub Actions
- `ValidationError` type with optional `Line`/`Column` fields for structured error positions
- Multiple validation errors are now separated across all reporters: each error on its own line (standard), array of errors (JSON), individual result entries (SARIF), newline-separated in failure message (JUnit)
- `SchemaErrors` type to carry individual schema validation error messages
- Validation errors are prefixed with `syntax:` or `schema:` to distinguish error types
- `error-type` groupby option to group output by syntax errors, schema errors, and passed files
- GitHub Action section in README and index referencing `Boeing/validate-configs-action@v2.0.0`

### Fixed

- XSD validation errors now show detailed diagnostics instead of generic "xsd: validation failed"
- XSD error format cleaned up from `(string):5: Schemas validity error : ...` to `line 5: ...`

## [2.0.0] - 2026-04-08

### Added

- SARIF syntax and schema validation using the go-sarif library
- `--type-map` flag to map glob patterns to file types for files without recognized extensions (e.g. `--type-map="**/inventory:ini"`)
- Functional tests for CLI options
- Schema validation for JSON, YAML, TOML, and TOON
- XML schema validation: XSD via `xsi:noNamespaceSchemaLocation` and inline DTD via `<!DOCTYPE>`
- `--schema-map` flag to map glob patterns to schema files (JSON Schema for JSON/YAML/TOML/TOON, XSD for XML)
- `--schemastore` flag for automatic schema lookup using a local SchemaStore clone
- `--no-schema` flag to disable all schema validation (syntax-only mode)

### Changed

- Refactored unit tests
- Using go 1.26

### Removed

- Formatting validation


## [1.11.0] - 2026-03-25

### Added

- `--file-types` flag to include only specified config file types for validation (inverse of `--exclude-file-types`)
- `CFV_FILE_TYPES` environment variable equivalent for `--file-types`

### Changed

- Refactored validator CLI flag parsing to use `flag.NewFlagSet` instead of the global flag package, improving testability and satisfying the revive `deep-exit` lint rule

## [1.10.0] - 2026-02-05

### Fixed

- Escape the error messages strings in the JUnit report to prevent invalid XML

### Added

- Support of well known files for configuration discovery

## [1.9.0] - 2025-11-14

### Added

- JSON formatting functionality with `--check-format` flag
  - CLI flag `--check-format` to enable formatting check of valid config files, only JSON is supported
  - Checks JSON format with consistent 2-space indentation
- Added a new interface method `ValidateFormat` for format validation
- CHANGELOG.md file
- Github action to verify that changelog was changed for each PR
- CODEOWNERS file
- Support for TOON validation

### Changed

- Interface method name change
  - `Validate` interface renamed to `ValidateSyntax`
- Test examples for good JSON config files were updated to have consistent 2-space indentation
- Build instructions for MacOS were updated to default to arm64

### Fixed

- Windows build instructions did not have the correct variable declarations
