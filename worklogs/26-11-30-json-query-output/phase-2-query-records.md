# Phase 2 — Query result records

**Parent:** query records · **Class:** composition · [README](README.md)

## Goal

Give `status`, `log`, and `version` stable normalized JSON result records without changing their text output.

## Interface

Written to `internal/app/statuslog.go`, `cmd/version/version.go`, and the `status` and `log` command packages.

```go
type StatusResult struct {
	Type          string       `json:"type"`
	SchemaVersion int          `json:"schema_version"`
	Path          string       `json:"path"`
	Target        string       `json:"target"`
	Generation    uint64       `json:"generation"`
	Pulled        bool         `json:"pulled"`
	Recovery      bool         `json:"recovery_required"`
	Changes       []ChangeItem `json:"changes"`
}

type LogResult struct {
	Type          string      `json:"type"`
	SchemaVersion int         `json:"schema_version"`
	Path          string      `json:"path"`
	Entries       []LogItem   `json:"entries"`
	HasMore       bool        `json:"has_more"`
}

type ChangeItem struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
}

type LogItem struct {
	Message string `json:"message"`
}

func ReportStatusJSON(out io.Writer, st notebook.Status, path, target string) error
func ReportLogJSON(out io.Writer, h notebook.History, path string) error
func ReportVersionJSON(out io.Writer, version string) error
```

Status always returns arrays, including empty arrays. Log preserves newest-first order and exposes the existing `More` fact as `has_more`. Version returns `{"type":"version","schema_version":1,"version":"..."}`. Errors use the phase-1 normalized error projection (J8): a refusal these commands declare with `app.Refuse` reaches the record's `message` as the same line text mode writes, and a cause-carrying failure keeps the `COMMAND_FAILED` placeholder. No presenter marshals a wrapped cause.

The complete successful records are:

```json
{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":false,"changes":[{"path":"README.md","kind":"modified","insertions":2,"deletions":1}]}
{"type":"log","schema_version":1,"path":"/work/notes","entries":[{"message":"Minutes: planning"}],"has_more":false}
{"type":"version","schema_version":1,"version":"1.3.1"}
```

Consumes: Phase 1 `OutputMode`, `app.Refusal` and `app.Refuse`; README J1, J2, J6, J8; `notebook.Status` and `notebook.History` (import).

Clauses:

- `ReportStatusJSON.1` writes one versioned `status` result containing typed changes and an empty array when there are no changes (J2, J6).
- `ReportLogJSON.1` writes one versioned `log` result with newest-first entries and `has_more` (J2).
- `ReportVersionJSON.1` writes one versioned `version` result without setup or storage access (J2, J3).
- Each presenter returns a write or encoding error before claiming success and never marshals an arbitrary input value (J1, J6).
- Each command refusal reachable in JSON mode is declared with `app.Refuse`, so `-json log --limit 0` writes `log: --limit must be at least 1, got 0` as the record's `message` instead of the placeholder (J8).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | Status JSON carries all machine-readable status facts | J2, J6 | `TestReportStatusJSON` |
| 2 | Log JSON preserves order and truncation metadata | J2 | `TestReportLogJSON` |
| 3 | Version JSON is dependency-free and stable | J2, J3 | `TestVersionJSON` |
| 4 | Existing text output is byte-compatible | J7 | existing command tests and golden diff |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestReportStatusJSON` | unit | ReportStatusJSON.1 | added, modified, deleted, recovery and empty statuses | one `status` object with explicit fields | include ANSI or text lines |
| `TestReportLogJSON` | unit | ReportLogJSON.1 | entries, multiline messages, and `More` | sanitized entries newest first and `has_more` | expose raw control characters |
| `TestVersionJSON` | command | ReportVersionJSON.1 | JSON version command | one version object without setup | touch storage or print text |
| `TestQueryJSONDoesNotMarshalSecrets` | security test | ReportStatusJSON.1 | sentinel credential and wrapped error | sentinel absent from both streams | serialize causes or credentials |
| `TestLogJSONRefusal` | command | ReportLogJSON.1 | `-json log --limit 0`, and a limit set below one after `Setup` | one `COMMAND_FAILED` record whose `message` is the command's authored refusal line | write the placeholder for a declared refusal, or a cause |
| `TestJSONVersionEmitsNoDiagnostics` | contract suite | ReportVersionJSON.1 | `-json version`, `-json v` and `-json --version` with a malformed `LOG_LEVEL`, a refused `version --not-a-flag` (and `v --not-a-flag`), and the text forms of the same | one version record and an empty stderr in JSON mode; a refused version query gets the `INVALID_LOG_LEVEL` warning before its `INVALID_ARGUMENT` error record; text mode keeps its logger warning | emit a diagnostic beside a version success, drop the warning for a version query that fails, or drop the text-mode warning |
| `TestJSONQueryScenarios` | integration scenario | ReportStatusJSON.1 | a notebook whose contents the domain refuses (a NUL byte in a visible file) | one `COMMAND_FAILED` record with the placeholder, naming no code, reason or file, while text mode keeps its report | carry a cause, a code, a reason or a path into the record |

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| status/log domain refusal | normalized error record whose `message` is `app.RefusalLine`'s `CODE · reason` and message | `TestReportStatusJSON`, `TestReportLogJSON` |
| log refuses a limit below one | normalized `COMMAND_FAILED` whose `message` is the authored line `log: --limit must be at least 1, got 0` | `TestLogJSONRefusal` |
| a status/log failure that wraps or carries a cause | normalized `COMMAND_FAILED` with the placeholder `command could not be completed` | `TestQueryJSONDoesNotMarshalSecrets`, `TestJSONErrorMessagesCollapseCauses`, `TestJSONQueryScenarios` |
| output encoding/write failure | nonzero result, no success claim after failed write | `TestQueryJSONWriteFailure` |

## Golden diff

| Golden | Change |
| --- | --- |
| existing text command outputs | unchanged |

## Removes

None.

## Local facts

`ReportStatus` currently renders `notebook.Status` with `tui.Style`; `ReportLog` currently flattens control characters and writes human lines. Those transformations remain in text mode only.

## Human required

None.

## Implementation notes

| Run   | Commit      | Command  | Result |
| ----- | ----------- | -------- | ------ |
| start | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, npm 35 pass / 0 fail |
| end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.5%, npm 35 pass / 0 fail |
| end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.5%, npm 35 pass / 0 fail |
| fix-start | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.5%, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.5%, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, coverage 87.5%, npm 35 pass / 0 fail |
| replan    | 8b96fe6+wip | — | re-planned 2026-12-01 for R5-01: the `--limit` refusal is declared with `app.Refuse` and pinned as its authored record message (J8) |
| fix-start | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-start | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; npm 35 pass / 0 fail (review 9 fix) |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |
| fix-start | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail (review 10 fix, R10-01) |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |

Andon: none.

Surprises:

- R3-01: `cli.runWith` now builds the executing command map after it assigns
  `opts.Logger`, so a command hands its runtime the router's logger and the
  guarded stderr of the resolved mode; the map that supplies flag metadata
  still precedes the assignment, which is all it needs. `ProcessOptions.Stderr`
  is likewise the guard, not the raw stream. `process.logOutput` additionally
  keeps the JSON sink when `setup` must build a logger for a nil one, because
  the command packages construct options with `Output: 1` and no logger.
- R3-02: `setup` hands `runtimeLogger` `process.logOutput()` instead of
  `p.stderr`, so `--log-level`, `--log-timestamp` and
  `SLIVINGDOC_LOG_TIMESTAMP` rebuild the runtime logger over the sink of the
  resolved mode and cannot put a text record on a JSONL stderr.
- Both defects are pinned where they happen:
  `TestExecutingCommandsCarryTheRouterLogger` reads the options of the
  executing map, `TestJSONQueryStreamsCarryOnlyJSONL` runs `-json status` and `-json log`
  through `cli.Run` over a real engine with a log level flag, a timestamp
  flag and a timestamp variable and asserts an empty stderr, and
  `TestStatusJSONRecord` / `TestLogJSONRecord` now inspect the stderr buffer
  they used to keep unread. Each was shown to fail with its fix reverted.
- `architecture/logging.md` records the JSONL sink and the rebuild keeping it.

- The Interface block cited `components/slivingdoc/...` paths and repeated the
  complete-record paragraph verbatim, the same defects R1-02 fixed in phase 1
  (review 2 of phase 1 already recorded the citation as a plan-owned note).
  Both are corrected here; the interface itself is unchanged.
- A command cannot hand a domain refusal to a presenter: the presenters carry
  no error, so `status` and `log` return the refusal to the router, which
  already writes the phase-1 normalized error record. `ReportLogJSON.1` and
  `ReportStatusJSON.1` therefore need a domain error only through their
  command, and the command tests provoke one.
- `notebook.Log`'s own `--limit` guard is unreachable through `Setup` (the
  command refuses a limit below one first), so `TestLogJSONRefusal` sets the
  parsed limit to zero after setup to reach the domain refusal.
- The JSONL writer moved to `app.WriteJSONLine`: the router and the three
  presenters share one compact-record writer instead of three copies. Text
  output is untouched (J7).
- R9-02 fix: `runWith` keeps the `INVALID_LOG_LEVEL` warning for every JSON
  query except `version`, which `router.versionQuery` recognizes in all three
  spellings (`version`, `v`, `--version`), because the version interface
  promises a success with no diagnostics; text mode keeps the logger's own
  fallback warning, and `TestJSONVersionEmitsNoDiagnostics` pins both sides
  with a malformed `LOG_LEVEL` (the integration scenario checks the spawned
  process the same way).
- R10-01 fix: that exception is scoped to a version query that succeeds.
  `router.versionQuerySucceeds` reports true only when the invocation reaches
  the version presenter — the command is recognized in one of the three
  spellings, no help flag was asked for, and its flags parse — so an
  invocation the router refuses (an unknown flag, `--version` beside another
  flag) keeps the router's diagnostics and the warning precedes its error
  record, as `architecture/errors.md` and `architecture/cli.md` describe
  (`LOG_LEVEL=not-a-level` with `-json version --not-a-flag` writes the
  `INVALID_LOG_LEVEL` warning then the `INVALID_ARGUMENT` error). Text mode
  and every other query are unchanged; the failing spelling is pinned in
  `TestJSONVersionEmitsNoDiagnostics` and in the spawned-binary
  `TestJSONQueryScenarios`.
- The `--limit` refusal is declared with `app.Refuse`, so its record message is
  the line text mode writes (`log: --limit must be at least 1, got 0`).
  `TestLogJSONRefusal` reads the declared line from the projection the router
  uses, and the router-level record is pinned in `internal/cli`; no presenter
  changed, because a refusal still returns to the router to write (J8).

## Review findings

### Review 3, 2026-11-30

Gate: `make qa` from the repository root, run twice after review start:
**PASS** each run — gofumpt, `go vet`, staticcheck and `go fix` clean, 35 Go
packages `ok`, coverage 87.5 % (floor 70 %), npm suite 35 pass / 0 fail. No
test differed between the two runs, so no andon.

The written interface matches the phase `Interface` block token-for-token:
`StatusResult`, `LogResult`, `ChangeItem` and `LogItem` carry the declared
fields, tags and types, `ReportStatusJSON`, `ReportLogJSON` and
`ReportVersionJSON` have the declared signatures, and every row of
`Acceptance criteria` and `Test cases` names a test that exists and runs.

Findings:

- [x] `R3-01` (`blocker`, owner `fix`) — `internal/cli/cli.go:114,134` with
      `internal/app/app.go:470-472`: `runWith` builds the executing command map
      at `:114`, thirteen lines before it assigns `opts.Logger` at `:134`, so
      `status` and `log` capture options whose logger is nil; `app.setup` then
      builds a fresh slog handler over `p.stderr` (`app.go:470-472`) and the
      `io.Discard` sink the router installed for JSON mode is never used.
      Unmet clause: README J1 — "no ANSI, table text, usage text, prompts,
      carriage returns, or raw logger lines are emitted" and "Binds the
      router, output mode, logger, and every query presenter" — for the two
      queries this phase lands. Failure scenario: in any configured directory
      `slivingdoc -json status` writes
      `time=2026-11-30T22:27:06.663+0200 level=[32mINFO[0m
      msg="hosted space resolved" module=app …` to stderr before the
      `{"type":"status",…}` record, so no strict JSONL consumer can parse
      either stream; reproduced with a binary built from the working tree and,
      with the package's `fake` store, inside `cmd/status` itself. Action:
      build the executing command map after `opts.Logger` is assigned, or have
      `app.setup` keep the JSON sink when the mode is JSON, and pin the fix
      with a router-level success test for `-json status` and `-json log` that
      asserts stderr is empty —
      `TestJSONQuerySuccessRecords` (`internal/cli/json_router_test.go:274`)
      covers only `version`, while `TestStatusJSONRecord`
      (`cmd/status/status_test.go:62`) and `TestLogJSONRecord`
      (`cmd/log/log_test.go:73`) keep a stderr buffer they never inspect.

- [x] `R3-02` (`major`, owner `fix`) — `internal/app/app.go:483-491`: when
      `--log-level`, `--log-timestamp` or `SLIVINGDOC_LOG_TIMESTAMP` is set,
      `setup` rebuilds the runtime logger with
      `runtimeLogger(cfg, p.env, p.stderr)`, which ignores `p.logger` and
      writes straight to stderr. Failure scenario:
      `slivingdoc -json status --log-level=debug` emits
      `level=[36mDEBUG[0m msg="native engine open"` records on stderr
      even though the environment level is Info and the record is produced
      after the mode was resolved — reproduced with the working-tree binary.
      Unmet clause: J1, on a second and independent path; fixing the logger
      propagation of `R3-01` alone leaves this one open. Action: hand
      `runtimeLogger` the writer the router chose for the resolved mode and
      add a test that runs a query in JSON mode with a logging flag.

Verified good:

- `note` — the three records match their documented examples field for
  field: `status` carries `path`, `target`, `generation`, `pulled`,
  `recovery_required` and an always-present `changes` array (empty for a clean
  directory and for recovery, which `notebook.Status` guarantees at
  `internal/notebook/status.go:56`), `log` keeps newest-first order and maps
  `More` to `has_more`, `version` is the bare record from
  `cmd/version/version.go:66-70`.
- `note` — `R1-04`'s success-record half is verified closed: `-json version`,
  `-json v`, `version -json`, `version --json=true` and `-json --version` all
  print exactly `{"type":"version","schema_version":1,"version":"0.1.0-dev"}`
  with empty stderr, and `TestJSONQuerySuccessRecords` fails if the JSON branch
  of the version command is removed. Its J1 stream half is filed as `R3-01` /
  `R3-02`; its `space` half stays phase 3's obligation (J5, board row 3
  `Not Started`), where `-json space` still prints the text table.
- `note` — text mode is untouched (J7): `TestVersionText`,
  `TestPrintsForAnUnpulledDirectory`, `TestRouterPlainSurface` and the rest of
  the suite pass, `version` keeps its single `slivingdoc <version>` line, and
  the presenter switch sits after the runtime call so dependency timing is
  unchanged.
- `note` — J6 holds for the three DTOs: explicit fields and tags only, no
  domain struct embedded, no credential, cause or paint function, and
  `TestQueryJSONDoesNotMarshalSecrets` keeps a sentinel credential out of both
  streams for a plain failure and a wrapped `notebook.Error`.
- `note` — the README `status` example's `"target":"hosted space=notes"` is not
  a value the code produces: `Runtime.Target()` (`internal/app/progress.go:30`)
  renders `space notes` or `bucket b`, and the text report prints the same
  string, so the example value is illustrative only while path, generation and
  counts are reproducible.
- `note` — `TestLogJSONRefusal` reaches the domain refusal by setting
  `c.limit = 0` after `Setup`; the Surprises entry records why, but the test
  pins production state from the outside, so a future `Run` that re-reads the
  flag would silently stop proving the refusal.
- `note` — `WriteJSONLine` is generic over `any` while the presenters pass
  typed records; the "never marshals an arbitrary input value" clause is
  satisfied by every caller, and the helper is the one place a future
  presenter could break it.

### Review 4, 2026-11-30

Gate: `make qa` from the repository root, run twice:
**PASS** each run — gofumpt, `go vet`, staticcheck and `go fix` clean, 35 Go
packages `ok`, coverage 87.5 % (floor 70 %), npm suite 35 pass / 0 fail. No
test differed between the two runs, so no andon.

Round 4 re-review of the fixes for `R3-01` and `R3-02`. No clause of the
`Interface`, `Acceptance criteria`, `Test cases`, `Error management` or
`Golden diff` sections changed since review 3; the written interface still
matches the implementation token-for-token (`StatusResult`, `LogResult`,
`ChangeItem`, `LogItem` fields, tags and types, and the three
`Report*JSON` signatures), and every named test exists and runs.

Findings:

- [x] `R3-01` (`blocker`, owner `fix`) — **verified closed**.
      `internal/cli/cli.go:104-114` now builds a map for
      `scanOutputMode` flag metadata only; `internal/cli/cli.go:140`
      rebuilds the map the router executes (`:158-160`) *after*
      `opts.Stderr` is the mode guard (`:124`), the mode-selected logger is
      assigned (`:132-134`), and `process.logOutput`
      (`internal/app/app.go:226-231`) keeps a nil-logger `setup` on
      `io.Discard`. Pinned where it happens by
      `TestExecutingCommandsCarryTheRouterLogger`
      (`internal/cli/json_router_test.go:307`), which reads the options of
      the executing map and fails on a nil logger, and at the streams by
      `TestJSONQueryStreamsCarryOnlyJSONL`
      (`internal/cli/json_router_test.go:343`), which runs `-json status`
      and `-json log` through `cli.Run` over the real engine and a fake
      store and asserts an empty stderr; the stderr buffers of
      `TestStatusJSONRecord` (`cmd/status/status_test.go:62`) and
      `TestLogJSONRecord` (`cmd/log/log_test.go:73`) are now inspected, so
      a raw record re-appearing on either query fails a test.
- [x] `R3-02` (`major`, owner `fix`) — **verified closed**.
      `internal/app/app.go:506` hands `runtimeLogger` `p.logOutput()`
      instead of `p.stderr` (`:489` likewise for the nil-logger build), so
      `--log-level`, `--log-timestamp` and `SLIVINGDOC_LOG_TIMESTAMP`
      rebuild over the sink of the resolved mode and cannot put a text
      record on a JSONL stderr. Each of the three paths is a case of
      `TestJSONQueryStreamsCarryOnlyJSONL`, which asserts an empty stderr,
      so reverting the writer fails the suite.

Verified good:

- `note` — J7 still holds: `logOutput` returns `p.stderr`, the router's
  guard, in text mode, so text logging, progress and error lines keep the
  one-writer ordering the docs describe, and `TestVersionText`,
  `TestPrintsForAnUnpulledDirectory`, `TestRouterPlainSurface` and the rest
  of the suite pass unchanged.
- `note` — a run now builds a command map up to three times (scan
  metadata, allowlist, execution); the constructors are pure and only the
  execution map receives the logger, guard and output mode, so the extra
  builds change no behaviour but must stay side-effect free.
- `note` — `app.JSONOutput` reads any nonzero `ProcessOptions.Output` as
  JSONL, so `cli.OutputText`/`OutputJSON` and the `int` on
  `ProcessOptions` must stay in step; the mode is never re-scanned
  downstream.
- `note` — `R1-04` is unchanged from review 3: the success-record half is
  closed for `status`, `log` and `version`, and the `space` listing record
  and its page flags remain phase 3's obligation (J5, board row 3
  `Not Started`).

### Review 9, 2026-12-01 — root sweep

- **R9-02 · major · Open · `internal/cli/cli.go:154-156` · README version interface, ReportVersionJSON.1.** The interface says version emits no diagnostics on success and reads no configuration. Reproduction against the gate-built binary: `LOG_LEVEL=not-a-level .build/slivingdoc -json version`. Actual exit 0, stdout exactly the version result, stderr `{"type":"warning","schema_version":1,"code":"INVALID_LOG_LEVEL","message":"falling back to the default log level"}`. `-json --version` and `--json v` behave identically. The router parses logging configuration and emits its fallback warning before reaching the dependency-free presenter, so a command-only version test misses this.
  - [x] Make successful JSON version queries bypass logging-configuration diagnostics (including both aliases) without changing text mode. Add router/release binary tests with invalid LOG_LEVEL and unusable configuration paths, requiring one version result, empty stderr and exit 0; rerun the gates twice. Fixed: `router.versionQuery` recognizes `version`, `v` and `--version` before dispatch, so `runWith` emits no `INVALID_LOG_LEVEL` warning for them while every other JSON query keeps it and text mode keeps the logger's fallback warning; `TestJSONVersionEmitsNoDiagnostics` (router) and the extended `TestJSONQueryScenarios` (spawned binary, both streams) pin it.

Verified end-to-end: status before/after publication, added/modified/deleted changes and recovery with an empty array; empty and newest-first log entries, has_more with limit 1, and JSON logger sink preservation with debug/timestamp flags. Prior R3-01/R3-02 remain closed. A domain error carrying a cause still violates J8 as tracked in phase 1 under R9-01; presenters correctly return it without a partial success result.

### Review 10, 2026-12-01

Gate: `make qa` from the repository root, run twice:
**PASS** each run — gofumpt, `go vet`, staticcheck and `go fix` clean, 35 Go
packages `ok`, coverage 87.6 % (floor 70 %), npm suite 35 pass / 0 fail. Logs
`/tmp/p2-qa-run1.log` and `/tmp/p2-qa-run2.log`, exit 0 each; no test differed
between the two runs, so no andon. `git diff --check` clean; no source edited by
this review.

Round 10 re-review of the `R9-02` fix. The written interface still matches the
implementation token-for-token (`StatusResult`, `LogResult`, `ChangeItem` and
`LogItem` fields, tags and types in `internal/app/statuslog.go:22-54`; the
three `Report*JSON` signatures at `internal/app/statuslog.go:89,110` and
`cmd/version/version.go:69`), and every row of `Acceptance criteria`,
`Test cases` and `Error management` names a test that exists and passes.

Findings:

- [x] `R10-01` (`minor`, owner `fix`) — **verified closed**. `internal/cli/route.go:266-296` with
      `architecture/errors.md:110` and `architecture/cli.md:131`:
      `router.versionQuery` matches a `version` invocation whatever its
      outcome, so the `INVALID_LOG_LEVEL` warning is dropped for a version
      query that *fails* as well, while both docs scope the silence to a
      successful one — `errors.md:110` says a malformed `LOG_LEVEL` falls back
      "silently for a successful `version` query and as an `INVALID_LOG_LEVEL`
      warning beside every other query's records, error records included".
      Failure scenario against the gate-built binary:
      `LOG_LEVEL=not-a-level .build/slivingdoc -json version --not-a-flag`
      exits 1 with the single record
      `{"type":"error","schema_version":1,"code":"INVALID_ARGUMENT","message":"invalid command flags","exit_code":1}`
      and no warning, whereas the same malformed level beside any other
      failing query (`-json log --limit 0`) writes the warning first, and
      `TestJSONVersionEmitsNoDiagnostics` pins the success path only.
      Action: either scope the exception to a version success (keep the
      warning for an invocation refused before the presenter) or reword both
      doc sentences to say the version query is silent however it ends, and
      pin the chosen reading with the failing spelling in the test.
      Fixed: the exception is scoped to a version success.
      `router.versionQuerySucceeds` replaces `router.versionQuery` and reports
      true only for an invocation that reaches the presenter (one of the three
      spellings, no help flag, and a flag parse that succeeds), so
      `runWith` keeps the `INVALID_LOG_LEVEL` warning for a version query the
      router refuses and writes it before that query's error record. Docs are
      unchanged, because they already scope the silence to a successful
      version query. `TestJSONVersionEmitsNoDiagnostics` now also runs
      `-json version --not-a-flag` and `-json v --not-a-flag` and requires the
      warning record then the `INVALID_ARGUMENT` error record; the
      spawned-binary `TestJSONQueryScenarios` checks the same two spellings.
      Both new cases fail with the exception widened back to the command name
      alone. Text mode and every other query are unchanged.

Verified good:

- `note` — `R9-02` is **verified closed**. Against the gate-built binary,
  `LOG_LEVEL=not-a-level .build/slivingdoc -json version`, `-json v` and
  `-json --version` each exit 0 with exactly
  `{"type":"version","schema_version":1,"version":"0.1.0-dev"}` on stdout and
  an empty stderr; every other JSON query still writes the normalized warning
  (`-json log --limit 0` → `INVALID_LOG_LEVEL` warning then the authored
  `log: --limit must be at least 1, got 0` error; `-json status`, `-json log`,
  `-json space`, `-json help` and `-json --version=true` likewise), and text
  mode keeps the logger's own fallback warning beside the plain
  `slivingdoc <version>` line. `cli.go:154-167` keeps the warning branch and
  `route.go:262-275` resolves all three spellings before dispatch, so reverting
  either half fails `TestJSONVersionEmitsNoDiagnostics`
  (`internal/cli/json_router_test.go:593`) and the spawned-binary case at
  `internal/integrationtest/cli/json_integrationtest_test.go:188-204`.
- `note` — the three result records are unchanged from review 4: the `status`
  record carries `path`, `target`, `generation`, `pulled`, `recovery_required`
  and an always-present `changes` array built with `make([]ChangeItem, 0, …)`,
  the `log` record keeps newest-first entries through `plainLogMessage` and
  maps `More` to `has_more`, and `version` is the bare three-field record.
  `TestReportStatusJSON`, `TestReportLogJSON`, `TestStatusJSONRecord`,
  `TestLogJSONRecord`, `TestVersionJSON` and `TestJSONQuerySuccessRecords` all
  pass, and every field, tag and `schema_version` still matches the README
  examples and the phase `Interface` block.
- `note` — J1 at the router is untouched by the fix: the logger still goes to
  `io.Discard` in JSON mode (`cli.go:137-145`) and
  `TestJSONQueryStreamsCarryOnlyJSONL` and
  `TestExecutingCommandsCarryTheRouterLogger` pass, so `-json status` and
  `-json log` write one result record and nothing else.
- `note` — J8 is untouched by the fix: `-json log --limit 0` still writes the
  authored refusal line, `TestQueryJSONDoesNotMarshalSecrets` and
  `TestJSONErrorMessagesCollapseCauses` pass, and `TestQueryJSONWriteFailure`
  still proves the presenters report a failed write instead of claiming
  success.
- `note` — the documentation of the exception landed with the fix:
  `architecture/cli.md:131` names the `version` query as the one JSON query
  whose malformed `LOG_LEVEL` stays silent and `architecture/errors.md:110`
  records the warning-before-error order; both are worded for a *successful*
  version query, which is the narrow reading `R10-01` tracks.
- `note` — the phase-2 `Test cases` row for `TestJSONVersionEmitsNoDiagnostics`
  is a "contract suite" row while the test lives at the router and in the
  integration package; the level label is descriptive only and the test runs
  in both places.

### Review 11, 2026-12-01

Gate: `make qa` from the repository root, run twice:
**PASS** each run — gofumpt, `go vet`, staticcheck and `go fix` clean, 35 Go
packages `ok`, coverage 87.6 % (floor 70 %), npm suite 35 pass / 0 fail. Logs
`/tmp/p2-qa-r11-run1.log` and `/tmp/p2-qa-r11-run2.log`, exit 0 each; no test
differed between the two runs, so no andon. `git diff --check` clean; no
source edited by this review.

Round 11 re-review of the `R10-01` fix. The written interface still matches the
implementation token-for-token (`StatusResult`, `LogResult`, `ChangeItem` and
`LogItem` fields, tags and types in `internal/app/statuslog.go:22-54`; the
three `Report*JSON` signatures at `internal/app/statuslog.go:89,110` and
`cmd/version/version.go:69`), and every row of `Acceptance criteria`,
`Test cases` and `Error management` names a test that exists and passes.

Findings:

- [x] `R10-01` (`minor`, owner `fix`) — **verified closed**.
      `internal/cli/route.go:271-293` (`router.versionQuerySucceeds`) replaced
      `router.versionQuery`, and `internal/cli/cli.go:163` now emits the
      `INVALID_LOG_LEVEL` warning unless the invocation reaches the version
      presenter. It reports true only for `version`, `v` and `--version` when
      no help flag is asked for and the version flagset parses the remaining
      flags, so an invocation the router refuses (an unknown flag, a help
      request, `--version` beside another flag) keeps the warning. Against the
      gate-built binary, `LOG_LEVEL=not-a-level .build/slivingdoc -json
      version --not-a-flag` and `-json v --not-a-flag` exit 1 and write the
      `INVALID_LOG_LEVEL` warning record then the `INVALID_ARGUMENT` error
      record, while `-json version`, `-json v`, `-json --version`, `version
      -json` and `--json version` exit 0 with the one version record and an
      empty stderr. `TestJSONVersionEmitsNoDiagnostics`
      (`internal/cli/json_router_test.go:595`) pins both spellings of the
      refusal, and the spawned-binary `TestJSONQueryScenarios`
      (`internal/integrationtest/cli/json_integrationtest_test.go:209`) checks
      them too.

Verified good:

- `note` — the scope matches the docs: `architecture/errors.md:110` and
  `architecture/cli.md:131` word the silence for a *successful* `version` query
  and say a `warning` may precede an error record, so the code implements the
  narrower reading `R10-01` tracks; widening the exception back to the command
  name alone fails the refusal cases in both tests.
- `note` — no regression in the other queries: `-json log --limit 0` under a
  malformed level still writes the `INVALID_LOG_LEVEL` warning then the
  authored `COMMAND_FAILED` refusal, `-json --version=true` keeps the flag
  warning beside its `INVALID_ARGUMENT` and `help` records, and text mode keeps
  the logger fallback warning beside `slivingdoc <version>` (J7). The three
  result records are unchanged from review 10.
- `note` — `versionQuerySucceeds` parses a fresh `Flagset` (the version command
  builds a new one per call), so the check has no side effect on the command
  that later executes; `-json version foo` still succeeds with the one record
  and an empty stderr, matching what `router.run` reaches.

### Review 13, 2026-12-01 — root sweep

- note — result DTOs and presenter signatures match the signed interface after formatting. Real local-S3 binary scenarios cover added/modified/deleted changes, empty/unpulled/recovery status arrays, newest-first history, limit/has_more and empty history. Version succeeds without configuration and without diagnostics even with malformed LOG_LEVEL; refused version/v flags retain warning then error (R9-02/R10-01 verified closed). Cause-carrying failures keep the placeholder and authored log-limit refusals keep their line. No regression or new finding.
- note — both full `make qa` runs passed; root journal records commands, evidence and the clean-worktree completion hold.
