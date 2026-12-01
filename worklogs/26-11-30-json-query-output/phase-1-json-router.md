# Phase 1 — JSON mode and router contract

**Parent:** router · **Class:** contract · [README](README.md)

## Goal

Select and propagate clai-compatible JSONL mode before any logger, command, or startup dependency can emit output.

## Interface

Written to `internal/cli/cli.go`, `internal/cli/route.go`, `internal/app/app.go`,
and `internal/app/command.go`.

```go
type OutputMode int

const (
	OutputText OutputMode = iota
	OutputJSON
)

// cli.Run scans -json before logger construction and passes the mode to every command.
func Run(ctx context.Context, args []string, engine git.Engine, opts app.ProcessOptions) int

// Refusal is an authored, caller-safe command refusal: one line that names the
// fix and carries no cause, credential, or command line.
type Refusal struct{ Line string }

func (r *Refusal) Error() string { return r.Line }

// Refuse declares the authored refusal line for a failure a caller can fix.
func Refuse(format string, args ...any) *Refusal

// RefusalMessage reports the record message for err and whether err is an
// authored refusal; ok is false for any error that carries a cause.
func RefusalMessage(err error) (message string, ok bool)

// Refuser is a flag value that declares the rule it refused, so neither text
// mode nor a record has to echo the value the caller passed.
type Refuser interface{ Refusal() error }
```

`-json`, `--json`, and `-json=<bool>` use clai's boolean rules. JSON mode emits JSONL records only. Supported commands are `space` list, `status`, `log`, `version`, `pull`, and `commit`; all other commands reject it before setup. `serve` never wraps MCP stdout. The router's help, usage, and error paths use normalized JSON records when JSON was requested. The scanner preserves value-taking flags, `--`, and existing command flag placement.

The rejected-command record is exactly `{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT","message":"-json is supported for query commands and pull or commit","exit_code":1}`. Invalid flag and routing errors use the same fields with their own stable code and message.

Every error record's `message` is projected, never copied out of a cause (J8). It is the authored refusal for a `*notebook.Error` that is the failure itself and carries no cause (through `app.RefusalLine`), for an `app.Refusal` a command declared, and for a `Refuser` flag's own rule; and it is the fixed placeholder `command could not be completed` for anything that wraps or embeds a cause — an outer `%w` wrapper around a domain error or refusal, or a domain error with its own `Cause` — or that is otherwise unclassified. The choice of message never changes the `code`: a command refusal stays `COMMAND_FAILED`, a flag-value refusal stays `INVALID_ARGUMENT`. A flag-value refusal names the flag's rule (`page must be at least 1`, `page-size must be at least 1`) and never the flag parser's `invalid value "0" for flag -page: ...; run 'slivingdoc space -h' for its flags` text, which echoes the rejected value and the hint: when a flag parse fails, the router reads the rule a `flag.Value` on that command's set declared through `app.Refuser`, and keeps `invalid command flags` when none did. Text mode output is unchanged (J7).

Consumes: README J1, J2, J3, J4, J6, J8; clai's `internal/cli/compose.go` scanning behavior (import).

Clauses:

- `Run.1` selects the output mode before logger construction and passes it to command setup and execution (J1).
- `Run.2` accepts clai-compatible JSON flag spellings and preserves value-taking flag values and `--` (J1).
- `Run.3` rejects unsupported commands before setup with one normalized error record and a nonzero exit (J3, J4).
- `Run.4` emits only JSONL records on both streams when JSON mode is selected (J1, J2).
- `Run.5` writes an authored refusal as the record's `message`: a `*notebook.Error` through `app.RefusalLine`, a declared `app.Refusal` through its line, and a `Refuser` flag through the rule it declared, keeping the path's `code` (J2, J8).
- `Run.6` collapses every other failure to `COMMAND_FAILED` with the placeholder `command could not be completed`, and copies no cause, credential, token, command line, ANSI escape, or control character into a record (J6, J8).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | JSON selection occurs before logger and command setup | J1 | `TestJSONModeInitializesBeforeOutput`, `TestRunPassesOutputModeToCommands` |
| 2 | Accepted boolean spellings match clai | J1 | `TestJSONFlagForms` |
| 3 | Unsupported commands refuse before setup | J3, J4 | `TestJSONCommandMatrix`, `TestJSONSpaceListingFlagValues` |
| 4 | Every JSON output line parses as one object on both streams | J1, J2 | `TestJSONRouterRecords` |
| 5 | An authored refusal reaches `message`; a cause-carrying failure keeps the placeholder | J8 | `TestJSONErrorMessagesKeepAuthoredRefusals`, `TestJSONErrorMessagesCollapseCauses` |
| 6 | A flag-value refusal names the flag's rule and not the rejected value | J8 | `TestJSONFlagRefusalKeepsAuthoredRule` |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestJSONFlagForms` | contract suite | Run.2 | flag before/after command, `=true`, `=false`, `--` | expected mode and positional args | consume a value flag's value |
| `TestJSONCommandMatrix` | command | Run.3 | each supported and rejected command | correct setup/result or normalized refusal | open engine, store, picker, or prompt for rejected command |
| `TestJSONRouterRecords` | integration scenario | Run.4 | help, unknown command, flag error, warning, query error | JSON object per non-empty line, no ANSI | emit raw usage or error text |
| `TestServeJSONRefusesBeforeSetup` | command | Run.3 | `-json serve` | one JSON error and no MCP bytes | start the server |
| `TestJSONSpaceListingFlagValues` | contract suite | Run.3 | `space` listing with value-taking flags (`--page 2`, `--page-size 10`, `--storage s3`) and positional selections | flag values are not positionals: the listing is allowed and every selection is refused | read a flag value as a positional space selection |
| `TestJSONSpaceListingReachesCommand` | command | Run.3 | `-json space --page 2 --page-size 10` | the space command is set up and run, no `UNSUPPORTED_OUTPUT` record | refuse the paginated listing in the router |
| `TestRunPassesOutputModeToCommands` | contract suite | Run.1 | `-json` and text runs through the router entry point | every executing command map and the command itself carry the selected mode | build the expected options inside the test |
| `TestJSONErrorMessagesKeepAuthoredRefusals` | contract suite | Run.5 | a command returning `app.Refuse("space: --storage hosted needs a stored login; run 'slivingdoc login'")`, a domain `*notebook.Error`, and a flag whose `Refusal` names `page must be at least 1` | one `error` record per case whose `message` is that authored line and whose `code` is the path's code | fall back to the placeholder or echo a cause |
| `TestJSONErrorMessagesCollapseCauses` | contract suite | Run.6 | a failure wrapping a sentinel credential and a private path with `%w`, an unclassified error, a domain error carrying a `Cause`, and a `%w` wrapper around a cause-free domain error | `COMMAND_FAILED` with `command could not be completed`, cause absent from both streams | copy the cause, the credential, or the path, or keep an authored line for a wrapped or cause-carrying failure |
| `TestJSONFlagRefusalKeepsAuthoredRule` | contract suite | Run.5 | a stub command whose page flag implements `Refuser` and refuses `page must be at least 1`, and a stub command whose flag refuses nothing | `INVALID_ARGUMENT` whose `message` is the declared rule, and `invalid command flags` for the undeclared flag | report `invalid command flags` for a rule a flag declared, or echo the rejected value or the `-h` hint |

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| invalid `-json` boolean | normalized `INVALID_ARGUMENT`, exit 1 | `TestJSONFlagForms` |
| JSON requested for mutation/protocol command | normalized `UNSUPPORTED_OUTPUT`, exit 1 | `TestJSONCommandMatrix` |
| command returns a declared refusal | normalized `COMMAND_FAILED` whose `message` is the refusal's line, exit 1 | `TestJSONErrorMessagesKeepAuthoredRefusals` |
| command or flag failure carrying a cause, or an unclassified error | normalized `COMMAND_FAILED` with the placeholder `command could not be completed`, exit 1 | `TestJSONErrorMessagesCollapseCauses` |
| flag value the flag's own rule refuses | normalized `INVALID_ARGUMENT` naming the rule, no rejected value, exit 1 | `TestJSONFlagRefusalKeepsAuthoredRule` |
| logger or output write failure | nonzero exit and normalized error where possible | `TestJSONRouterRecords` |

## Golden diff

None.

## Removes

None.

## Local facts

`route.go` currently styles help and writes errors directly; `cli.Run` constructs the logger before `newRouter`. The phase must move format selection earlier without changing text mode.

## Human required

None.

## Implementation notes

| Run   | Commit  | Command  | Result |
| ----- | ------- | -------- | ------ |
| start | 8b96fe6 | `make qa` | PASS: Go checks/tests and 35 npm tests |
| end   | 8b96fe6+wip | `make qa` | PASS: Go checks/tests and 35 npm tests |
| end   | 8b96fe6+wip | `make qa` | PASS: Go checks/tests and 35 npm tests |
| fix-start | 8b96fe6+wip | `make qa` | PASS: Go checks/tests and 35 npm tests |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: Go checks/tests and 35 npm tests |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: Go checks/tests and 35 npm tests |
| replan    | 8b96fe6+wip | —        | re-planned 2026-12-01 for R5-01: `Run.5`/`Run.6`, the `Refusal`/`Refuse`/`RefusalMessage`/`Refuser` members in `internal/app/command.go`, and the three error-message rows; the gate is not re-run by plan |
| fix-start | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-start | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; npm 35 pass / 0 fail (review 9 fix) |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail |

Andon: none.

Surprises:

- The first post-change gate required the test loop to use `strings.SplitSeq`; fixed before the final two passing runs.
- R1-01 fix: the allowlist now reads the value of every value-taking flag (`--storage s3`, `--page 2`, `--page-size 10`) as a flag value, so only a real positional (`space <name>`, `space new <name>`) refuses. `--page` and `--page-size` are documented by README J5 but not yet declared by the space command, so `-json space --page 2` now reaches the router's space path and the command's own flag parse refuses the undeclared flag until phase 3 registers it.
- R9-01 fix: `RefusalMessage` classifies the failure it is given, not something it finds by unwrapping, so a `%w` wrapper around a refusal and a domain error that carries a `Cause` both collapse to the placeholder; `RefusalLine` keeps its unwrapping read for text mode, which still prints the full report and `error: <CODE>` for the same input (J7).
- R5-01 fix: the error path reads `app.RefusalMessage`, so `commandFail` keeps an authored refusal and collapses everything else to the placeholder, and the flag-parse path asks the command's own flag values through `app.Refuser` for the rule they refused, keeping `invalid command flags` when none declared one. The message rule needed no new text: `RefusalMessage` reports a refusal only when the failure *is* the refusal — a wrapper adds text text mode would print and any `%w` belongs to the placeholder — and only when the line is free of newlines, ANSI escapes and other control characters. The router's text-only `fail` lost its unreachable JSON branch, so every record now comes from `routingFail`, `commandFail` or `jsonFailure`.

## Review findings

### Review 1, 2026-11-30

Gate: `make qa` from the repository root, run three times (two consecutive
runs after review start): **PASS** every time — gofumpt, `go vet`,
staticcheck and `go fix` clean, every Go package `ok`, npm suite 35 pass /
0 fail. No test differed between runs, so no andon.

Findings:

- [x] `R1-01` (`major`, owner `fix`) — `internal/cli/route.go:242-246`: the
      space allowlist treats a flag *value* as a positional, so
      `slivingdoc -json space --page 2` and `slivingdoc -json space
      --page-size 10` both exit 1 with
      `{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT",...}`.
      Unmet clause: Run.3 and the Interface sentence "Supported commands are
      `space` list, `status`, `log`, and `version`", with README J3/J5 and
      `slivingdoc -json space [--page N] [--page-size N]`. Failure scenario:
      a paginated JSON listing is documented as supported yet is refused
      before setup, so phase 3 cannot reach the router's space path. Evidence:
      reproduced with a binary built from the working tree — exit 1 and the
      refusal record above; `jsonCommandAllowed` returns false for any
      argument not starting with `-`.
- [x] `R1-02` (`minor`, owner `fix`) — `phase-1-json-router.md:11,27-29`: the
      Interface block cites `components/slivingdoc/internal/cli/cli.go`,
      `.../route.go` and `.../app/app.go`, paths that do not exist (the tree
      root is `internal/…`; README's gate line was already corrected to
      `make qa`), and the rejected-command paragraph is repeated verbatim
      twice. Unmet clause: contract-phase "the written interface matches the
      phase's `Interface` block". Failure scenario: a reader cannot locate
      the interface from the phase file.
- [x] `R1-03` (`minor`, owner `fix`) — `internal/cli/json_router_test.go:193-202`:
      Run.1's "passes it to command setup and execution" is evidenced by a
      tautological test that builds `app.ProcessOptions{Output: int(mode)}`
      itself and compares that field to `int(OutputJSON)`; nothing observes
      what `cli.Run` hands to a command, and no command reads `opts.Output`
      yet. Failure scenario: `Run` could stop setting `opts.Output` and every
      test would still pass. Unmet clause: Acceptance criterion 1 evidence.
- [ ] `R1-04` (`minor`, owner `plan`) — `internal/cli/route.go:237`
      (`jsonCommandAllowed`) and `internal/cli/json_router_test.go:120-160`:
      the success path of an accepted JSON query is unpinned, and
      `slivingdoc -json version` still writes the text line
      `slivingdoc 0.1.0-dev` to stdout instead of the README's
      `{"type":"version",...}` record. Run.4 ("emits only JSONL records on
      both streams when JSON mode is selected") therefore holds only for
      router-owned records; `TestJSONRouterRecords` covers help, unknown
      command, flag error, warning and query error, never a successful query.
      Failure scenario: until phase 2 lands, J1 is violated by the very
      commands phase 1 lets through. Action: phase 2 must add the
      success-path JSONL test for `version`, `status`, `log` and `space`, or
      phase 1 must refuse these commands until their presenter exists.

Verified good:

- `note` — the refusal record is byte-exact: `-json serve`,
  `-json pull|commit|login|logout|encrypt`, `-json space <name>` and
  `-json space new <name>` each print exactly the UNSUPPORTED_OUTPUT line to
  stderr, nothing to stdout, and never open engine, store, picker or prompt.
- `note` — JSON mode is selected before `app.NewLogger`
  (`internal/cli/cli.go:98-133`); `LOG_LEVEL=not-a-level` produces only the
  normalized `warning` record, and the logger sink is `io.Discard`, so no raw
  slog text can reach either stream.
- `note` — the scanner preserves value-flag values, `--`, and `-json=false`
  ("last spelling wins"); `-json`, `--json` and `-json=<bool>` all select the
  same mode.
- `note` — a failing JSON writer forces a nonzero exit
  (`TestJSONOutputWriteFailureReturnsNonzero`).
- `note` — text mode is unchanged: `TestRouterPlainSurface` and the rest of
  the suite pass untouched (J7).
- `note` — `app.ProcessOptions.Output` is a plain `int`
  (`internal/app/app.go:60-63`) because `app` cannot import `cli`; a wrong
  value silently reads as text. Phase 2 presenters should compare against one
  helper, not against literals.
- `note` — in JSON mode `opts.Stderr` stays the live guard and only the logger
  is discarded, so a command writing progress or table text straight to
  `opts.Stderr` would leak non-JSONL. Phase 2/3 presenters must emit through
  the router's record writer.
- `note` — the warning-write-failure path in `cli.Run` returns before
  `stopPerf()`, leaving an active `DEBUG_PERF` profile unstopped.

### Review 2, 2026-11-30

Gate: `make qa` from the repository root, run twice after review start: **PASS**
each run — gofumpt, `go vet`, staticcheck and `go fix` clean, every Go package
`ok`, coverage 87.5 % (floor 70 %), npm suite 35 pass / 0 fail. No test differed
between runs, so no andon.

Prior findings:

- `R1-01` **verified closed** at the router. Built from the working tree:
  `-json space`, `-json space --page 2` and `-json space --page-size 10` are
  admitted (`jsonCommandAllowed` consumes the values of `--page`/`--page-size`
  and of every value-taking space flag), while `-json space notes`,
  `-json space new notes`, `-json space --path-style notes` and
  `-json space --page 2 notes` still emit the byte-exact `UNSUPPORTED_OUTPUT`
  record and never reach setup. `TestJSONSpaceListingFlagValues`,
  `TestJSONSpaceListingReachesCommand` and the refusal rows of
  `TestJSONCommandMatrix` fail if the fix is reverted.
- `R1-02` **verified closed**. `phase-1-json-router.md:11` now names
  `internal/cli/cli.go`, `internal/cli/route.go` and `internal/app/app.go`, the
  rejected-command paragraph appears once (`:27`), and the `Interface` block
  still matches `OutputMode`, its two constants and `func Run` token-for-token.
- `R1-03` **verified closed**. `TestRunPassesOutputModeToCommands`
  (`internal/cli/json_router_test.go:266-304`) drives `runWith` with an injected
  builder and reads the `app.ProcessOptions` the router itself handed to the map
  that executes and to the command that ran; deleting `opts.Output = int(mode)`
  or building the executing map without `opts` fails the test.
- `R1-04` remains **open and unchanged**: `-json version`, `-json v` and
  `-json --version` still print `slivingdoc 0.1.0-dev`, and `-json status` still
  writes the text report plus raw slog lines, while `-json space` writes the
  text table and `!` warnings. Plan-owned for phase 2; not reopened.

Verified good:

- `note` — the documented paginated listing still exits 1, but now with
  `{"code":"INVALID_ARGUMENT"}` from the space command's own flag parse,
  because `SpaceFlags` (`internal/app/space.go:38-45`) declares no `--page` or
  `--page-size`; registering them is phase 3's J5 work, as the Surprises entry
  records. The pre-setup refusal R1-01 reported is gone.
- `note` — the same `components/slivingdoc/...` path error R1-02 fixed in this
  phase remains in the Interface blocks of `phase-2-query-records.md:11`,
  `phase-3-space-pagination.md:11` and `phase-4-integration-docs.md:11`
  (plan-owned; those phases are Not Started, and their reviews must not accept
  the citation).
- `note` — `runWith` builds the command map twice (`internal/cli/cli.go:104`,
  `:114`): the first map supplies flag metadata to the scan before the mode is
  known, the second executes with `opts.Output` set. `Commands` only constructs
  flag sets and copies of the options, so the discarded map has no observable
  effect.
- `note` — the round-1 note about a leaked `DEBUG_PERF` profile is inverted by
  the current order: the JSON warning write failure returns at
  `internal/cli/cli.go:139-141`, before `app.StartPerf` at `:151`, so no profile
  is ever started on that path.
- `note` — text mode is byte-identical to `8b96fe6`: binaries built from `HEAD`
  and from the working tree produce the same exit code and streams for `-h`,
  `help`, `help frob`, `frob`, `--frob`, `--version` and `version`, and
  `TestRouterPlainSurface` passes untouched (J7).

### Review 9, 2026-12-01 — root sweep

- **R9-01 · major · Open · `internal/app/command.go:233-234` · J8, Run.6.** `RefusalMessage` uses `errors.AsType[*notebook.Error]` before checking whether the original error is wrapped or the domain error has a `Cause`. Thus a cause-carrying domain failure is classified as an authored refusal. End-to-end reproduction: pull an isolated notebook against the local S3 lease, write `binary.dat` containing `a\x00b`, then run `.build/slivingdoc -json status <notebook-path>` with that notebook's configuration. Actual exit 1, empty stdout, stderr message `INVALID_REQUEST · INVALID_CONTENT  visible files violate the notebook contract`; J8 requires `command could not be completed`, with `COMMAND_FAILED` unchanged. `Notebook.mapLocalError` attaches the scan failure as the domain error's cause. The same branch also unwraps `%w` wrappers around domain errors. No credential disclosure was observed, but the stricter signed cause rule is unmet. The current `TestJSONErrorMessagesKeepAuthoredRefusals` even supplies a non-nil domain cause and expects the wrong projection.
  - [x] Reject outer wrappers and domain errors with a non-nil cause before allowing the authored line; preserve direct, cause-free domain refusals and existing codes/text output. Update contract/security tests for direct and wrapped domain errors, add the real invalid-content status regression, and rerun the gates twice. Fixed: `app.RefusalMessage` now reads the failure itself (`err.(*notebook.Error)`) and refuses a domain error with a non-nil `Cause`, so only a cause-free, unwrapped domain error keeps the authored line; `TestJSONErrorMessagesKeepAuthoredRefusals` uses a cause-free domain error, `TestJSONErrorMessagesCollapseCauses` and `TestQueryJSONDoesNotMarshalSecrets` pin the wrapped and cause-carrying placeholders, and `TestJSONQueryScenarios` runs the real NUL-file `-json status` (the record is `COMMAND_FAILED` with the placeholder, while text mode keeps its report).

Verified: prior router fixes remain closed; flag values are not mistaken for space selections, resolved output/logger options reach executing commands, page flag rules do not echo rejected values, and every exercised JSON line parses. The root version failure is tracked as R9-02 in phase 2 because it violates that result interface, although its fix is in the router's logging path.

### Review 10, 2026-12-01 — re-review after R9-01 fix

Gate: `make qa` from the repository root, run twice after review start: **PASS**
each run — gofumpt, `go vet`, staticcheck and `go fix` clean, every Go package
`ok`, coverage 87.6 % (floor 70 %), npm suite 35 pass / 0 fail. No test differed
between runs, so no andon.

Prior findings:

- `R9-01` **verified closed** at the router and in `internal/app/command.go`.
  `RefusalMessage` reads the failure itself (`err.(*notebook.Error)`) and
  refuses a domain error with a non-nil `Cause` (`internal/app/command.go:236-241`),
  so only an unwrapped, cause-free `*notebook.Error` keeps the authored line;
  any `%w` wrapper around a domain error or refusal and any cause-carrying
  domain error collapse to the placeholder (`commandFail`,
  `internal/cli/route.go:387-399`). Pinned by `TestJSONErrorMessagesCollapseCauses`
  (cause-carrying and wrapped-domain cases, cause absent from both streams),
  `TestQueryJSONDoesNotMarshalSecrets` and the real NUL-file `-json status`
  scenario of `TestJSONQueryScenarios` (record `COMMAND_FAILED` with the
  placeholder while text mode keeps its `INVALID_CONTENT` report); all pass.
  `RefusalLine` (text mode) still unwraps, so J7 is unchanged.

Verified good:

- `Run.1`–`Run.6` unchanged and still pass: mode is selected before the logger
  and executing command map (`internal/cli/cli.go:113-151`), flag spellings and
  value flags are preserved, unsupported commands refuse before setup, only
  JSONL is written, an authored refusal (declared command refusal, cause-free
  domain refusal, `Refuser` flag rule) reaches `message` on the path's code,
  and every cause-carrying or unclassified failure is one `COMMAND_FAILED`
  record with the placeholder.
- The phase-1 `Interface` block matches the code token-for-token: `OutputMode`,
  `OutputText`/`OutputJSON` and `func Run(...)` in `internal/cli/cli.go`,
  `Refusal`/`Refuse`/`RefusalMessage`/`Refuser` in `internal/app/command.go`; no
  undeclared public member was added by this phase.
- `git diff --check`: clean.

No new findings.

### Review 13, 2026-12-01 — root sweep

- note — `Run.1`–`Run.6` and J1–J4/J6/J8 rechecked against the router, executing command map, logger sink/rebuild, refusal projection and gate-built binary. Prior R1/R3/R9 router findings remain closed; no regression or new finding. The full rejected-command/alias matrix refuses before setup; page values are not positional selections; help, missing/unknown command, invalid boolean and invalid flags stay JSONL. An actual NUL-file status failure keeps the placeholder.
- note — both full `make qa` runs passed; root journal records commands, evidence and the clean-worktree completion hold.
