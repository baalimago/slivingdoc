# Phase 4 — Command integration and documentation

**Parent:** documentation · **Class:** composition · [README](README.md)

## Goal

Publish the command matrix, help text, architecture, and release tests for normalized JSON queries.

## Interface

Written to `architecture/cli.md`, `architecture/errors.md`, `architecture/tui.md`, `architecture/login.md`, `README.md`, the `Usage` and command help strings of `internal/cli` and `cmd/`, and release/integration tests.

```go
type JSONQueryDocumentation interface {
    // DocumentJSONContract publishes the stable public query-output rules.
    DocumentJSONContract() error
}

// Public CLI contract documented by this phase:
JSON query commands: space [list], status, log, version
JSON operation commands: pull, commit
JSON-rejected commands: serve, login, logout, encrypt
Flag: -json | --json | -json=<bool>
Space flags: --page N, --page-size N
```

Documentation states JSONL framing, stdout/stderr routing, schemas, exit behavior, the error-record message rule (which failures keep their authored refusal and which collapse to the placeholder), pagination, command coverage, and the fact that `serve` remains MCP JSON-RPC. `architecture/cli.md` and `architecture/errors.md` gain the message rule next to the existing refusal surface, and state that text mode is unchanged. Release tests assert the public command surface and that text mode stays unchanged.

Consumes: Phases 1–3; README J1–J8.

Clauses:

- `DocumentJSONContract.1` documents every supported and rejected command, flag spelling, stream rule, schema version, pagination rule, and the error-record message rule (J1–J5, J8).
- `DocumentJSONContract.2` documents that text mode remains the compatibility path and that `serve` remains MCP JSON-RPC (J3, J7).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | Help documents the complete JSON command matrix | J3, J4 | `TestHelpTextNamesJSONContract` |
| 2 | Architecture documents JSONL and pagination semantics | J1, J5 | documentation review and release tests |
| 3 | Full query scenarios pass with no mixed output | J1, J2 | `TestJSONQueryScenarios` |
| 4 | The documented error-record message rule matches the records the binary writes | J8 | `TestJSONQueryScenarios` |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestHelpTextNamesJSONContract` | command | DocumentJSONContract.1 | command help and root usage | supported/rejected commands and flags are named | advertise unsupported behavior |
| `TestJSONQueryScenarios` | integration scenario | DocumentJSONContract.2 | status, log, version, space, errors (declared refusal, flag refusal, cause-carrying failure), warnings | every record parses and schemas match, and each error's `message` is the authored line the docs name or the placeholder | emit ANSI, prompts, human text, or a cause |
| `TestReleaseBinaryCommandSurface` | command | DocumentJSONContract.1 | built binary help | public flags and commands match docs | require live storage |

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| documented command is accidentally interactive in JSON mode | gate failure naming command | `TestJSONQueryScenarios` |
| docs omit a supported or rejected command | release test failure | `TestHelpTextNamesJSONContract` |

## Golden diff

| Golden | Change |
| --- | --- |
| command help snapshots | add JSON and pagination clauses; preserve existing text sections |

## Removes

None.

## Local facts

The repository's native gate is `make qa`; release tests already assert command help and binary behavior. The npm launcher reads the text version line, so JSON mode must remain opt-in and text mode must remain byte-compatible.

## Human required

None.

## Implementation notes

| Run   | Commit      | Command  | Result |
| ----- | ----------- | -------- | ------ |
| start | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.6%, npm 35 pass / 0 fail |
| end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.6%, npm 35 pass / 0 fail |
| end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.6%, npm 35 pass / 0 fail |
| fix-start | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.6%, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.6%, npm 35 pass / 0 fail |
| fix-start | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; npm 35 pass / 0 fail (review 9 fix) |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |

Andon: none.

Surprises:

- The `Usage` text carries the JSON command matrix as three fixed phrases
  (`The queries that take -json are status, log, version and a space
  listing`, `pull and commit write one pull or commit record` and `serve,
  login, logout and encrypt refuse -json`), so
  `TestHelpTextNamesJSONContract` proves the matrix without parsing prose. A
  refused command's help must never name the flag, which the same test
  checks command by command.
- There are no command-help snapshot files in the repository, so the
  `Golden diff` row is met by `TestHelpTextNamesJSONContract` and the
  extended `TestReleaseBinaryCommandSurface` instead of a golden: both
  assert the added JSON and pagination clauses and leave the existing text
  sections untouched, and every other test of the suite passes unchanged.
- The JSON help record is compact JSON, so `-json=<bool>` in the usage
  arrives as `-json=\u003cbool\u003e`; the release test therefore asserts
  `--json` and `--page-size` rather than the escaped spelling, and reading
  the record itself is left to `TestJSONQueryScenarios`.
- The degraded-listing scenario degrades a stored login (`sitetest.Revoke`)
  instead of a recorded S3 target at a closed endpoint. A planted target
  needs a configuration directory the scenario names itself, because
  `CliRoots` writes the settings file into the test process's directory and
  the spawned process reads its own; and listing the refused endpoint costs
  the SDK's retries, about five seconds of the package's 30 s budget, where
  the revoked login degrades in under a second and produces the same one
  `LISTING_INCOMPLETE` warning beside the `space.list` record.
- The Interface block cited `components/slivingdoc/...` paths, the same
  plan-owned defect phases 1 to 3 corrected in their own blocks; it now
  names the real paths, and it also gained `architecture/errors.md` and
  `architecture/login.md`, which the phase-3 note assigned to this phase.
- The first two gate runs failed on `gofumpt` and then on `go fix`
  (`strings.SplitSeq`) in files this phase wrote; both were fixed before
  the two passing runs, so neither is an andon.

## Review findings

### Review 7, 2026-12-01

- `R7-01` (minor, fix) `architecture/errors.md:110,124` — phase 4 documents
  "a failure in `-json` mode is one `error` record on stderr" with "stdout
  stays empty / stdout empty", but the missing-command path of
  `router.run` (`internal/cli/route.go`, the `idx < 0` branch) writes a
  `help` record on stdout: `slivingdoc -json` (no argument at all) exits 1
  with one `help` record on stdout and an empty stderr, and
  `slivingdoc -json --log-level=debug` exits 1 with the `help` record on
  stdout beside the `INVALID_ARGUMENT` record on stderr. Text mode keeps
  its home screen or usage on stdout for the same inputs, so the code is
  right and the doc overstates. Unmet clause: `DocumentJSONContract.1`
  (the stream rule).
  - [x] fix: say in `architecture/errors.md` that the
    flags-without-a-command path keeps text mode's usage on stdout as a
    `help` record (and writes no record at all when no argument was
    given), so "stdout empty" holds for command, flag-value and routing
    failures only.
- `R7-02` (minor, fix) `architecture/cli.md:27` — the
  `internal/app/command.go` row cites `WriteJSONLine`, which
  `internal/app/statuslog.go` defines (the row for that file names the
  JSON presenters but not the writer), so a reader who opens
  `command.go` for the record writer finds the refusal members
  `Refusal`, `Refuse`, `Refuser`, `RefusalMessage` and not the writer. Unmet clause:
  `DocumentJSONContract.1` (a doc cites the file that owns the symbol,
  AGENTS.md "Cite files and symbols, never line numbers").
  - [x] fix: move `WriteJSONLine` and `JSONOutput` to the
    `internal/app/statuslog.go` row of `architecture/cli.md`.

Notes:

- note — `-json space --page abc` reports `page must be at least 1`: a
  value the flag cannot parse declares the flag's bound rule through
  `pageFlag.Refusal`, so the record names the rule J8 names for the flag
  and text mode keeps the parser's own line
  (`TestJSONSpacePageRuleIsTheRecordMessage`).
- note — the command matrix was checked against a binary built from the
  tree: `-json version`, `-json -h`, `-json help space`, `-json
  frobnicate` (`UNKNOWN_COMMAND`), `-json --json=false version` (text),
  `-json s` and `-json space new x` / `-json space notes`
  (`UNSUPPORTED_OUTPUT`, empty stdout), `-json space --storage hosted`
  (the authored line), `-json log --limit 0` (the authored line),
  `-json status` without a store (the placeholder), `-json space --page
  abc` / `--page 0` / `--page-size 0` (`INVALID_ARGUMENT` with the
  flag's rule), `LOG_LEVEL=bogus -json version` (one `INVALID_LOG_LEVEL`
  warning on stderr beside the record) and the unchanged text forms of
  the same commands.
- note — `TestHelpTextNamesJSONContract`, `TestJSONQueryScenarios`,
  `TestReleaseBinaryCommandSurface` and the five rows of `Test
  cases` map one-to-one to the phase's `Acceptance criteria`, and the
  refused commands' help never names `-json`.
- note — text mode is untouched by the phase: the only writer added to
  the text path is `pageLine`, reached solely when `--page` or
  `--page-size` is present, and the unpaged listing, the picker and the
  `status`/`log`/`version` reports keep their bytes (the JSON path
  returns before every text presenter).
- note — both gate runs of the review are green and identical: `make qa`
  from the repository root, twice, each run gofumpt/`go vet`/
  staticcheck/`go fix` clean, every Go package ok, coverage 87.6 %, npm
  35 pass / 0 fail.

### Review 8, 2026-12-01

- `R7-01` verified closed: `architecture/errors.md` (the "JSON error records"
  paragraph and the exit/output table) now says stdout is empty only for a
  command, flag-value or routing failure, and that the missing-command path
  writes text mode's usage on stdout as a `help` record (only that record when
  no argument was given, beside the `INVALID_ARGUMENT` record otherwise).
  Checked against a binary built from the tree: `slivingdoc -json` exits 1
  with one `help` record on stdout and an empty stderr, and `slivingdoc -json
  --log-level=debug` exits 1 with the `help` record on stdout and the
  `INVALID_ARGUMENT` record on stderr, exactly as documented
  (`internal/cli/route.go`, the `idx < 0` branch).
- `R7-02` verified closed: `architecture/cli.md` cites `JSONOutput` and
  `WriteJSONLine` under `internal/app/statuslog.go`, where both are defined,
  and the `internal/app/command.go` row no longer names the record writer.
- No regression in the phase-4 surface: `-json serve`, `-json space notes` and
  `-json frobnicate` each write one `error` record on stderr with an empty
  stdout, and `-json --json=false version` still writes the text version line
  and exits 0 (J3, J7). `TestHelpTextNamesJSONContract`,
  `TestJSONQueryScenarios` and `TestReleaseBinaryCommandSurface` pass
  unchanged, so the matrix, the records and the refusals still match the docs.
- note — both gate runs of the review are green and identical: `make qa` from
  the repository root, twice, each run gofumpt / `go vet` / staticcheck /
  `go fix` clean, every Go package ok, coverage 87.6 %, npm 35 pass / 0 fail.

### Review 9, 2026-12-01 — root sweep

- **R9-03 · minor · Open · `architecture/errors.md:110` · DocumentJSONContract.1.** The updated paragraph says a command, flag-value or routing failure writes "only its one `error` record on stderr". Reproduction: `LOG_LEVEL=not-a-level .build/slivingdoc -json status --not-a-flag` exits 1 with empty stdout and two stderr JSONL objects: INVALID_LOG_LEVEL warning, then INVALID_ARGUMENT error. The behavior is normalized and already intentional in `TestJSONRouterRecords`; the documentation's exclusivity promise is wrong.
  - [x] Document exactly one error record while allowing normalized warning records alongside it; retain the missing-command help exception and stdout guarantees. Cross-check the paragraph against the existing malformed-logging/flag-error scenario. Fixed: `architecture/errors.md` now says a command, flag-value or routing failure writes its one `error` record and nothing else but a `warning` record the router wrote earlier for the same invocation (`LOG_LEVEL=not-a-level slivingdoc -json status --not-a-flag` is the named example), the exit/output row says a warning may precede the error, and the message rule in `architecture/errors.md` and `architecture/cli.md` states that the authored line belongs to a `*notebook.Error` that is the failure itself with no cause.

Verified prior R7-01/R7-02 closed: missing-command JSON help/stream behavior matches the revised documentation, and JSONOutput/WriteJSONLine are correctly indexed under statuslog.go. Checked root and every command's help, the README JSON examples, architecture index, CLI/errors/logging/login/TUI documents, and unchanged MCP/dependency/credentials/widget scope. No human checks are required. Phase remains Complete because this new finding is minor; root cannot close while findings remain open.

### Review 12, 2026-12-01 — R9-03 re-check

- `R9-03` verified closed: `architecture/errors.md` (JSON error records paragraph and
  the exit/output row) now says a command, flag-value or routing failure writes its
  one `error` record and nothing else **except** a `warning` record the router wrote
  earlier for the same invocation, with `LOG_LEVEL=not-a-level slivingdoc -json status
  --not-a-flag` as the named example. Reproduced against the gate-built binary:
  the warning record precedes the `INVALID_ARGUMENT` error on stderr, exit 1. The
  authored-line rule in `architecture/errors.md` and `architecture/cli.md` is scoped
  to a `*notebook.Error` that is the failure itself and carries no cause, matching
  `app.RefusalMessage` (`internal/app/command.go`), which type-asserts the error
  directly and rejects a non-nil `Cause`; every wrapper, cause-carrying domain error,
  unclassified failure and control-laden line keeps the placeholder. The `version`
  success exception is scoped correctly (`router.versionQuerySucceeds`,
  `internal/cli/route.go`; `internal/cli/cli.go`).
- No regression in the phase-4 surface: `-json version` exits 0 with one record and
  an empty stderr under a malformed `LOG_LEVEL`; `-json serve` exits 1 with one
  `UNSUPPORTED_OUTPUT` record; `-json --json=false version` writes the text version
  line (`TestHelpTextNamesJSONContract`, `TestJSONQueryScenarios`,
  `TestReleaseBinaryCommandSurface` pass unchanged).
- note — the phase-4 Interface block (JSON command/rejected-command/flag/space-flag
  matrix, the error-record message rule, text mode unchanged, `serve` remains MCP
  JSON-RPC) still matches the published docs token-for-token.
- note — both gate runs of the review are green and identical: `make qa` from the
  repository root, twice, each run gofumpt / `go vet` / staticcheck / `go fix` clean,
  every Go package ok, coverage 87.6 %, npm 35 pass / 0 fail.

### Review 13, 2026-12-01 — root sweep

- note — public root/command help, repository README, architecture index/CLI/errors/logging/login/TUI docs, release tests and spawned-process scenarios compared against README Goal, Flows, Scope, J1–J8 and all interface records. Missing-command help uses stdout; warnings may precede an error; successful version alone suppresses malformed-level diagnostics; refusal writer symbols are attributed to their actual files. R7/R9-03 remain closed; no regression or new finding. Architecture links resolve (29 files). Human checks: none.
- note — both full `make qa` runs passed; root journal records commands, evidence and the clean-worktree completion hold.
