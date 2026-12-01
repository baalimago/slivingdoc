# Router-wide JSON query output and space pagination

## Goal

Add clai-compatible router-wide `-json`/`--json` JSONL output to slivingdoc's non-blocking query commands, and add deterministic pagination to `space`. Keep the interactive picker, MCP transport, mutations, and credentials safe; do not change `go_away_boilerplate`.

## Glossary

| Term | Meaning |
| ---- | ------- |
| JSONL | One complete JSON object followed by one newline per emitted record, on the same stream as its text equivalent. |
| Query command | `space`, `status`, `log`, or `version` when run without a mutation or prompt. |
| Result record | One command-owned JSON object on stdout, with a stable `type` and `schema_version`. |
| Diagnostic record | One normalized JSON object on stderr, such as `error` or `warning`. |
| Page | A one-based window over a deterministic list. |

## Flows

### A query runs in JSON mode

```text
user ── slivingdoc -json <query> ──▶ router
                                      │ scan and remove -json
                                      ▼
                                  query command
                                      │ typed result
                                      ▼
                                  JSONL stdout
                                      │ refusal/diagnostic
                                      ▼
                                  JSONL stderr
```

### Space listing is paginated

```text
user ── space [--page N] [--page-size N] ──▶ Space
                                               │ list backends
                                               ▼
                                           ordered groups
                                               │ page rows
                                               ▼
                                      text or space.list JSONL
```

## Status board

**Line:** done

| # | Node | Parent | Class | Interface | Status |
| --- | ---- | ------ | ----- | --------- | ------ |
| 1 | JSON mode and router contract | router | contract | `cli.Run` / `ProcessOptions.Output` | Complete |
| 2 | Query result records | query records | composition | `status`, `log`, `version` JSON presenters | Complete |
| 3 | Space pagination and records | space | composition | `space --page --page-size` and `space.list` | Complete |
| 4 | Command integration and documentation | documentation | composition | command matrix, help, architecture and README | Complete |

## router (sub-package)

Facts shared by phase 1 only: None.

## query records (sub-package)

Facts shared by phase 2 only: None.

## space (sub-package)

Facts shared by phase 3 only: None.

## documentation (sub-package)

Facts shared by phase 4 only: None.

## Scope

This effort does not change `go_away_boilerplate`, the interactive table widget, the MCP JSON-RPC protocol, storage APIs, login credentials, or the hosted service.

This effort does not reword a text-mode refusal to make it JSON-ready: a refusal whose text interpolates a cause keeps the JSON placeholder instead, and every other refusal reaches a record as the line text mode already writes (J8).

`serve`, `login`, `logout`, and `encrypt` reject `-json` before setup because they are protocol or potentially interactive commands. `pull` and `commit` accept it and write one operation record, with no prompt and no progress line. `space` in JSON mode is a non-blocking listing only: positional selection and `new` reject JSON mode. The existing human picker remains unchanged without `-json`.

## Root facts

**J1 — JSONL is strict.** With JSON mode selected, every non-empty line emitted on stdout or stderr is one JSON object; no ANSI, table text, usage text, prompts, carriage returns, or raw logger lines are emitted. `-json=false` selects text. Binds the router, output mode, logger, and every query presenter.

**J2 — Results are normalized.** Successful output is one result object on stdout with a stable `type` and `schema_version`; it is never captured text. A `pull` or `commit` result adds the fields of the MCP operation success object under its own `type`. Errors and warnings are normalized records on the stream used by their text equivalent. Binds all presenters and the router error path.

**J3 — JSON coverage is explicit.** JSON is supported by the queries `status`, `log`, `version`, and a `space` listing, and by the operations `pull` and `commit`. `serve` remains MCP JSON-RPC and rejects JSONL mode before startup. Binds command dispatch and help.

**J4 — No interactive JSON.** JSON mode never opens a picker, reads stdin, signs in, asks for a passphrase, or creates/selects a space. Binds `space`, command setup, and future query commands.

**J5 — Pagination is deterministic.** `--page` is one-based and defaults to `1`; `--page-size` defaults to `50` and must be positive. Pagination applies to rows in one globally ordered space listing after backend groups and rows are sorted by stable identity and name. The result reports `page`, `page_size`, `total`, and `has_next`; an out-of-range page returns every group with an empty `rows` array, `has_next:false`, and an unchanged `total`, and succeeds.

**J6 — JSON is an allowlist.** DTOs use explicit fields and JSON tags. They never marshal credentials, tokens, causes, paint functions, or arbitrary domain structs. Space output may expose the same endpoint/account/owner/name/access facts already shown by text output, but never secret keys; directory display is capped to the existing three-plus-count form.

**J7 — Text compatibility is preserved.** Without `-json`, and without space pagination flags, existing command output, picker behavior, exit status, and dependency timing remain unchanged. Binds all phases.

**J8 — Error records keep authored refusals.** Every error record's `message` is exactly one of two things: the authored refusal the same input produces in text mode, or the fixed placeholder `command could not be completed`. The authored line is used when the failure is a refusal authored to name the fix: a domain `*notebook.Error` (rendered `CODE · reason` and its message, as `app.RefusalLine` does), an `app.Refusal` declared by a command or by one of its flags, or one of the router's own messages (`UNSUPPORTED_OUTPUT`, `UNKNOWN_COMMAND`, `COMMAND_UNAVAILABLE`, `a command is required before flags`, `invalid command flags`). The placeholder replaces every other failure: an error that wraps or embeds a cause (any `%w`, any SDK, network, I/O or cancellation error), an unclassified error, and any refusal whose line is not cause-free. The choice of message never changes the `code`: a command refusal keeps `COMMAND_FAILED`, and a flag-value or routing refusal keeps `INVALID_ARGUMENT`. A record never carries a wrapped cause, a credential or token, a raw command line, an ANSI escape, or a control character; a flag-value refusal names the flag's own rule (`page must be at least 1`, `page-size must be at least 1`) and never the flag parser's text, which echoes the rejected value and the `run '<command> -h'` hint. Binds the router error path, every command and flag refusal, and the normalized error record.

## Command output interface

The following records are the public JSON interface. Field names, types, required fields, and the `schema_version` value are stable within version 1. JSON is compact JSONL. Examples show one complete stdout line; each ends with `\n`.

### `slivingdoc -json status [flags] [path]`

Successful stdout:

```json
{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":false,"changes":[{"path":"README.md","kind":"modified","insertions":2,"deletions":1}]}
```

`changes` is always an array. `kind` is `added`, `modified`, or `deleted`. A recovery result has `recovery_required:true` and an empty `changes` array.

### `slivingdoc -json log [--limit N] [flags] [path]`

Successful stdout:

```json
{"type":"log","schema_version":1,"path":"/work/notes","entries":[{"message":"Minutes: planning"},{"message":"Minutes: review"}],"has_more":true}
```

`entries` is newest first and always an array. `has_more` reports history that was not returned.

### `slivingdoc -json version`

Successful stdout:

```json
{"type":"version","schema_version":1,"version":"1.3.1"}
```

This command does not initialize storage, read configuration, or emit diagnostics on success.

### `slivingdoc -json pull [flags] [path]` and `slivingdoc -json commit -m <msg> [flags] [path]`

Successful stdout, the fields of the MCP operation success object under the same record header (maintainer, 2026-12-01):

```json
{"type":"pull","schema_version":1,"code":"OK","path":"/work/notes","generation":7,"materialized":false,"filesChanged":1,"insertions":2,"deletions":1,"files":[{"path":"README.md","insertions":2,"deletions":1}],"readOnly":[],"writable":[]}
```

The `type` is `pull` or `commit`, so one decoder reads every record. Every other field is exactly the MCP tool's structured success object (`internal/mcp/success.go` `SuccessInfo`): `code` is `OK`, `files` and `outline` follow the MCP materialization rule, and `readOnly` and `writable` are the process's normalized path sets. Neither command prompts: a JSON pull or commit of an encrypted notebook without key material ends at the `STORAGE_FAILURE · KEY_REQUIRED` error record, and terminal progress is not written.

### `slivingdoc -json space [--page N] [--page-size N]`

Successful stdout:

```json
{"type":"space.list","schema_version":1,"page":1,"page_size":50,"total":2,"has_next":false,"groups":[{"kind":"hosted","endpoint":"https://api.slivingdoc.dev","account":"ada@example.com","default":"notes","hints":[],"rows":[{"name":"main","owner":"ada@example.com","access":"write","directories":[],"reachable":true,"default":false},{"name":"notes","owner":"ada@example.com","access":"write","directories":["/work/notes"],"reachable":true,"default":true}]}]}
```

`groups` is always an array. Each group has `kind`, optional `endpoint` and `account`, optional `default`, `hints`, and `rows`. Each row has `name`, `directories`, `reachable`, and `default`; hosted rows also have `owner` and `access`. `directories` uses the same maximum-three display rule as text output. `total` counts rows across all groups before paging.

### Errors and warnings

Every error or warning is one JSONL object on the stream where text mode would write it:

```json
{"type":"error","schema_version":1,"code":"INVALID_ARGUMENT","message":"page must be at least 1","exit_code":1}
```

```json
{"type":"warning","schema_version":1,"code":"LISTING_INCOMPLETE","message":"the S3 identity could not be listed"}
```

The message is projected from the failure, never copied out of a cause:

| Failure | `code` | `message` |
| --- | --- | --- |
| domain refusal (`*notebook.Error`) | `COMMAND_FAILED` | `CODE · reason` and its message, on one line (`app.RefusalLine`) |
| authored command refusal (`app.Refusal`) | `COMMAND_FAILED` | the refusal's own line, e.g. `space: --storage hosted needs a stored login; run 'slivingdoc login'` |
| flag-value refusal | `INVALID_ARGUMENT` | the flag's own rule, e.g. `page must be at least 1` |
| router refusal | `UNSUPPORTED_OUTPUT`, `UNKNOWN_COMMAND`, `COMMAND_UNAVAILABLE`, `INVALID_ARGUMENT` | the router's fixed message |
| cause-carrying or unclassified failure | `COMMAND_FAILED` | `command could not be completed` (the placeholder) |

A missing stored login is one authored refusal:

```json
{"type":"error","schema_version":1,"code":"COMMAND_FAILED","message":"space: --storage hosted needs a stored login; run 'slivingdoc login'","exit_code":1}
```

A failure that carries a cause keeps the placeholder:

```json
{"type":"error","schema_version":1,"code":"COMMAND_FAILED","message":"command could not be completed","exit_code":1}
```

Error records never include wrapped causes, credentials, tokens, raw command lines, or ANSI text, and a flag-value refusal never echoes the rejected value or the `run '<command> -h'` hint text mode adds.

### Rejected JSON commands

`serve`, `login`, `logout`, and `encrypt` emit the error record below and exit 1 without setup. `space <name>` and `space new <name>` use the same record:

```json
{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT","message":"-json is supported for query commands and pull or commit","exit_code":1}
```

## Parameters

| Parameter | Default | Decided by |
| --- | --- | --- |
| JSON flag | off; `-json`, `--json`, and `-json=<bool>` follow clai boolean parsing | maintainer, 2026-11-30 |
| JSON result type | `status`, `log`, `version`, `space.list`, `pull`, `commit` | worklog contract; the operation types added by the maintainer, 2026-12-01 |
| JSON schema version | `1` | worklog contract |
| Space page | `1` | worklog contract |
| Space page size | `50` | worklog contract |
| Space ordering | backend kind, backend identity, then space name; stable within each group | worklog contract |

## Validation policy

### Gates

```sh
make qa
```

Run the gate once before and twice after every phase. The gate uses the local S3 test lease and does not contact production storage.

### Human checks

None.

## Findings

| ID | Severity | Node | Owner | Status | Summary |
| --- | -------- | ---- | ----- | ------ | ------- |
| R1-01 | major | router | fix | Closed 8b96fe6+wip | `jsonCommandAllowed` treats a space flag value as a positional, so `-json space --page 2` / `--page-size 10` exit 1 with `UNSUPPORTED_OUTPUT` although the README documents them as supported JSON listings (`internal/cli/route.go:242-246`). |
| R1-02 | minor | router | fix | Closed 8b96fe6+wip | Phase-1 Interface block cites nonexistent `components/slivingdoc/internal/...` paths and repeats the rejected-command paragraph verbatim (`phase-1-json-router.md:11,27-29`). |
| R1-03 | minor | router | fix | Closed 8b96fe6+wip | Run.1 propagation is evidenced by a tautological test that builds `ProcessOptions{Output:int(mode)}` itself; nothing observes what `cli.Run` passes to a command (`internal/cli/json_router_test.go:193-202`). |
| R1-04 | minor | router | plan | Closed 8b96fe6+wip | Success path of an accepted JSON query is unpinned: `-json version` still writes the text version line and `TestJSONRouterRecords` never exercises a successful query; phase 2 must add the JSONL success tests (`internal/cli/route.go:237`). |
| R3-01 | blocker | query records | fix | Closed 8b96fe6+wip | `-json status` and `-json log` emit raw, ANSI-coloured slog lines on stderr before the result record: the executing command map is built before `opts.Logger` is assigned, so the commands run with a nil logger and `app.setup` rebuilds a handler over stderr (`internal/cli/cli.go:114,134`, `internal/app/app.go:470-472`), violating J1. |
| R3-02 | major | query records | fix | Closed 8b96fe6+wip | A logging flag or `SLIVINGDOC_LOG_TIMESTAMP` rebuilds the runtime logger over `p.stderr` (`internal/app/app.go:483-491`), bypassing the JSON sink, so `-json status --log-level=debug` writes raw text records on stderr even after R3-01 (J1). |
| R5-01 | minor | router | fix | Closed 8b96fe6+wip | `-json` error records replaced every authored refusal with a placeholder: `-json space --storage hosted` returned `{"code":"COMMAND_FAILED","message":"command could not be completed"}` where text mode names the fix, and `-json space --page 0` returned `"message":"invalid command flags"` where the README documents `page must be at least 1` (`internal/cli/route.go:204,337`). Decided in J8: an authored refusal — a domain error, an `app.Refusal` a command or flag declared, or a router message — is the record's `message`; a cause-carrying or unclassified failure keeps the placeholder; a flag refusal names the rule and never the rejected value. Clauses `Run.5`/`Run.6`, the phase 1/2/3 `Error management` rows, and their `Test cases` rows carry the fix. |
| R5-02 | minor | space | fix | Closed 8b96fe6+wip | The phase `Interface` block declares a receiver-less `func SpaceList(ctx, page, pageSize)`, but the implementation is `func (s *Space) SpaceList(...)`, disclosed only in `Surprises` (`phase-3-space-pagination.md:43`). |
| R5-03 | minor | space | plan | Closed 8b96fe6+wip | README J5 said an out-of-range page returns an empty `items` array, but the signed `space.list` record pages `groups[].rows` and has no `items` member. J5 now states that an out-of-range page keeps every group with an empty `rows` array, `has_next:false`, and an unchanged `total`, and succeeds. |
| A01 | design andon | space | maintainer | Closed: not a defect | `SpaceGroup` carries only `kind`, `endpoint` and `account`, so two S3 identities that differ only in region or profile serialise identically and their rows cannot be attributed or re-selected from a `space.list` record (`internal/app/space.go:1786`). |
| R7-01 | minor | documentation | fix | Closed 8b96fe6+wip | `architecture/errors.md:110,124` promises one `error` record on stderr with an empty stdout for every `-json` failure, but the missing-command path writes a `help` record on stdout: `slivingdoc -json` exits 1 with a `help` record on stdout and an empty stderr, and `-json --log-level=debug` writes the `help` record on stdout beside the `INVALID_ARGUMENT` record (`internal/cli/route.go`, the `idx < 0` branch). |
| R7-02 | minor | documentation | fix | Closed 8b96fe6+wip | `architecture/cli.md:27` cites `WriteJSONLine` under `internal/app/command.go`; `WriteJSONLine` and `JSONOutput` are defined in `internal/app/statuslog.go`, whose row omits them. |

| R9-01 | major | router | fix | Closed 8b96fe6+wip | J8 / Run.6: `RefusalMessage` accepts a domain error through `errors.AsType` without rejecting an outer wrapper or a non-nil `notebook.Error.Cause`. Against the built binary, a managed notebook containing a NUL file makes `-json status <path>` return the authored `INVALID_REQUEST · INVALID_CONTENT` line instead of the mandatory cause-carrying-failure placeholder (`internal/app/command.go:233-234`). |
| R9-02 | major | query records | fix | Closed 8b96fe6+wip | The version interface promises no diagnostics on success, but `LOG_LEVEL=not-a-level .build/slivingdoc -json version` exits 0 with the result on stdout and an `INVALID_LOG_LEVEL` warning on stderr; `v` and `--version` do likewise because the router initializes logging before dispatch (`internal/cli/cli.go:154-156`). |
| R9-03 | minor | documentation | fix | Closed 8b96fe6+wip | `architecture/errors.md:110` says a command, flag-value or routing failure writes only its one error record, but `LOG_LEVEL=not-a-level .build/slivingdoc -json status --not-a-flag` emits a warning followed by the error, as `TestJSONRouterRecords` intentionally verifies. Document that warnings can accompany an error. |
| R10-01 | minor | query records | fix | Closed 8b96fe6+wip | `router.versionQuery` drops the `INVALID_LOG_LEVEL` warning for a version query that fails too, while `architecture/errors.md:110` and `architecture/cli.md:131` scope the silence to a *successful* one: `LOG_LEVEL=not-a-level .build/slivingdoc -json version --not-a-flag` exits 1 with only the `INVALID_ARGUMENT` error record (`internal/cli/route.go:267`). |

| R14-01 | major | router | fix | Closed wip | JSON mode still asked for the passphrase: `cmd/pull` and `cmd/commit` call `Runtime.AskForSecret`, which asked whenever stdin and stderr were terminals, so `-json pull` of an encrypted notebook wrote a raw prompt on stderr and read stdin, against J1, J4 and the command help that promised no prompt. `Runtime.AskForSecret` now returns before the ask when `p.jsonOutput` is set, and the request ends at the `STORAGE_FAILURE · KEY_REQUIRED` error record (`internal/app/encryption.go`). Pinned by `TestScenarioJSONPullNeverAsks`, which fails without the gate. |
| R14-02 | major | query records | fix | Closed wip | The pull and commit record carried no `type` and no `schema_version` (`app.ReportOperationJSON` wrote `mcp.SuccessInfo` directly), contradicting J2 and the root README's "each record naming its `type` and `schema_version`". `app.OperationResult` now embeds `*mcp.SuccessInfo` under `type` (`pull`/`commit`) and `schema_version: 1`, so every record keeps one header and one decoder (`internal/app/command.go`, `TestReportOperationJSONCarriesTheMCPShapeUnderItsHeader`). |
| R14-03 | major | documentation | fix | Closed wip | The signed contract rejected `-json pull` and `-json commit` (`README.md` Scope and J3, `phase-1-json-router.md:43,45`, `phase-4-integration-docs.md:20-21`) and quoted a refusal text the binary no longer used, while the shipped CLI, its help and `architecture/cli.md` accepted and documented them. Scope, J2, J3, the record interface, `Parameters`, both phase matrices, the root README and the architecture docs now state the shipped contract, including the operation record's shape. |
| R14-04 | major | documentation | fix | Closed wip | No scenario covered the JSON pull and commit path: only the presenter had a unit test, so success, the settled no-op pull, the conflict record and the absent progress line were unpinned. The `pull and commit are records of their operation` case of `TestJSONQueryScenarios` covers them end to end. |

| R14-05 | major | router | fix | Closed wip | A usage refusal stayed opaque in JSON mode: `-json commit` without `-m` and `-json status a b` answered `command could not be completed`, because the shared argument refusals were plain `fmt.Errorf`/`errors.New` values, and `OperationSetup` re-wrapped them with `%w`. They are now declared with `app.Refuse`, prefixed by `app.Prefixed` so the wrapper keeps the refusal authored and cause-free, and the records carry the exact lines text mode prints (`internal/app/command.go`, `cmd/commit/commit.go`, `TestPrefixedKeepsAuthoredRefusals`). |

## Session journal

- 2026-11-30 · plan · README drafted after source research of router, status, log, version, space, and presentation paths
- 2026-11-30 · plan · validation fixes: added sub-package ownership, explicit interface clauses, compatibility invariant J7, DTO members, and clause-level test references
- 2026-11-30 · validate · V1 Ready · structural inspection: tree, dependencies, clauses, flows, provenance, classes, and human sections checked · notes: 2
- 2026-11-30 · plan · README amended: added the normative output interface and exact success, warning, error, and unsupported-command JSONL records for every supported query
- 2026-11-30 · validate · V2 Ready · structural inspection: output records, schema fields, stream rules, and phase references checked · notes: 1
- 2026-11-30 · maintainer · README signed
- 2026-11-30 · validate · V3 Ready · make qa: failed (directory absent); structural/provenance/type inspection: complete · notes: 4
- 2026-11-30 · work · phase 1 Complete
- 2026-11-30 · review · router round 1 Not ready · make qa x3 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; all Go packages ok; npm 35 pass / 0 fail) · findings: R1-01 major, R1-02/R1-03/R1-04 minor
- 2026-11-30 · fix · R1-01, R1-02, R1-03 closed · make qa (repository root) x2 after the fix: PASS each run (gofumpt, go vet, staticcheck, go fix clean; all Go packages ok; coverage 87.5%; npm 35 pass / 0 fail) · notes: 1
- 2026-11-30 · review · router round 2 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; all Go packages ok; coverage 87.5%; npm 35 pass / 0 fail) · findings: none new; R1-01, R1-02, R1-03 verified closed; R1-04 open (plan, phase 2) · notes: 5
- 2026-11-30 · work · phase 2 Complete · R1-04 closed: `-json version`, `-json status` and `-json log` now write result records, pinned by `TestJSONQuerySuccessRecords` and the command tests; the `space` success record stays phase 3 (J5)
- 2026-11-30 · review · query records round 3 Not ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; 35 Go packages ok; coverage 87.5%; npm 35 pass / 0 fail) · findings: R3-01 blocker, R3-02 major; R1-04 success-record half verified closed, J1 stream half filed as R3-01/R3-02
- 2026-11-30 · fix · R3-01, R3-02 closed · make qa before changes: PASS (gofumpt, go vet, staticcheck, go fix clean; all Go packages ok; coverage 87.5%; npm 35 pass / 0 fail); make qa x2 after: PASS each run (same checks, coverage 87.5%, npm 35 pass / 0 fail) · notes: 3
- 2026-11-30 · review · query records round 4 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; 35 Go packages ok; coverage 87.5%; npm 35 pass / 0 fail) · R3-01, R3-02 verified closed; no new findings; R1-04 space half stays phase 3
- 2026-11-30 · work · phase 3 Complete · `space --page`/`--page-size` page a deterministic non-interactive listing and `-json space` writes one `space.list` record; `-json space <name>`/`new` stay refused and the unpaged listing and picker are unchanged · make qa before: PASS (lint clean, all Go packages ok, npm 35 pass / 0 fail); make qa x2 after: PASS each run (coverage 87.6%, npm 35 pass / 0 fail) · R1-04's space half closed: `-json space` no longer prints the text table · notes: 7
- 2026-11-30 · review · space round 5 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; 35 Go packages ok; coverage 87.6%; npm 35 pass / 0 fail) · J5 ordering and global paging, J4 non-interactive JSON, the LISTING_INCOMPLETE warning and J7 text compatibility verified against a binary built from the tree · findings: R5-01/R5-02/R5-03 minor, A01 design andon
- 2026-11-30 · maintainer · A01 closed as not a defect: bucket names are unique, a failed operation records no target (`app.rememberSpace`), and two proven identities that reach one bucket keep their rows in separate groups with re-selection by name; `SpaceGroup` stays as signed
- 2026-12-01 · plan · README amended: J8 added with the error-record message rule (authored refusal kept, cause-carrying or unclassified failure keeps the placeholder, flag refusals never echo the value), the `Errors and warnings` table now projects every failure, and R5-01 moved to owner `fix`
- 2026-12-01 · plan · README amended: J5 out-of-range page now states `groups[].rows`, `has_next:false`, and an unchanged `total` (R5-03)
- 2026-12-01 · plan · phases 1, 2 and 3 re-planned: error-projection clauses `Run.5`/`Run.6`, the `app.Refusal` and `Refuser` members, the page-flag refusal declaration, and the refusal test rows
- 2026-12-01 · fix · R5-01, R5-02 closed · make qa (repository root) before changes: PASS (gofumpt, go vet, staticcheck, go fix clean; 35 Go packages ok; npm 35 pass / 0 fail); make qa x2 after: PASS each run (same checks, coverage 87.6%, npm 35 pass / 0 fail) · notes: R5-01: the router projects errors through app.RefusalMessage — an authored refusal (domain, app.Refusal, Refuser flag rule) is the record's message and any cause-carrying or unclassified failure keeps the placeholder; pageFlag declares its rule and the log limit refusal is declared with app.Refuse. R5-02: the phase-3 Interface block now writes the method form `func (s *Space) SpaceList(...)`.
- 2026-12-01 · review · space round 6 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; 35 Go packages ok; coverage 87.6%; npm 35 pass / 0 fail) · R5-01 and R5-02 verified closed against a binary built from the tree, A01 confirmed closed as not a defect with the signed schema unchanged, J8 record messages checked for authored, cause-carrying and flag-value failures; no new findings · notes: 3
- 2026-12-01 · work · phase 4 Complete · the JSON command matrix is published in `slivingdoc -h` (the two fixed matrix phrases, the JSONL and pagination rules, and the error-record message rule), in `status`/`log`/`version`/`space` help, and in `architecture/cli.md` (JSON queries and the message rule), `architecture/errors.md` (JSON error records), `architecture/tui.md`, `architecture/login.md` (paging and `space.list`, `spaceRow` vs `SpaceRow`), `architecture/README.md` and the repository README; `TestHelpTextNamesJSONContract`, `TestJSONQueryScenarios` and the extended `TestReleaseBinaryCommandSurface` pin the matrix, the records and the refusals · make qa before: PASS (lint clean, all Go packages ok, coverage 87.6%, npm 35 pass / 0 fail); make qa x2 after: PASS each run (same checks, coverage 87.6%, npm 35 pass / 0 fail) · the phase-3 documentation gaps are closed: no architecture doc lists `SpaceRow` for the internal row, and login.md/tui.md now name `--page`, `--page-size`, `space.list` and `renderPage` · notes: 7
- 2026-12-01 · review · documentation round 7 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; every Go package ok; coverage 87.6%, npm 35 pass / 0 fail) · matrix, J8 messages and J7 text parity checked against a binary built from the tree; findings: R7-01/R7-02 minor · notes: 5
- 2026-12-01 · fix · R7-01, R7-02 closed · make qa (repository root) before changes: PASS (gofumpt, go vet, staticcheck, go fix clean; every Go package ok; npm 35 pass / 0 fail); make qa x2 after: PASS each run (gofumpt, go vet, staticcheck, go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail) · notes: R7-01: architecture/errors.md now says stdout is empty for a command, flag-value or routing failure and that the missing-command path writes text mode's usage as a `help` record on stdout (`-json` alone writes only that record, and flags before the missing command add the INVALID_ARGUMENT record on stderr). R7-02: architecture/cli.md cites `JSONOutput` and `WriteJSONLine` under internal/app/statuslog.go and no longer under internal/app/command.go.
- 2026-12-01 · review · documentation round 8 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck, go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail) · R7-01 and R7-02 verified closed against a binary built from the tree (the missing-command `help` record on stdout and the statuslog.go symbol rows); the JSON matrix, text mode and the release tests unchanged; no new findings · notes: 4

- 2026-12-01 · review · root round 9 Not ready · `make qa` twice from `/home/imago/Projects/public/slivingdoc`: PASS each full run (gofumpt, go vet, staticcheck, go fix clean; every Go package under `-race -count=3 -timeout=30s`; coverage 87.6%; npm 35 pass / 0 fail). Full logs: `/tmp/slivingdoc-root-qa2.log`, `/tmp/slivingdoc-root-qa3.log`, both saved exit codes 0. An earlier invocation exceeded the CLI tool's 120-second deadline during npm and was not counted as a completed gate; the two replacement gates ran sequentially to completion. `git diff --check`: PASS. No quality andon: neither completed gate failed or differed in outcome.
- 2026-12-01 · review · root round 9 binary sweep · `.build/slivingdoc` built by the gates; isolated configuration/private state, a dedicated local S3 lease and a loopback hosted-listing fixture; README query and pagination flows exercised. Captured 71 binary invocations in `/tmp/slivingdoc-root-e2e.json` plus mixed-backend scenarios in `/tmp/slivingdoc-root-mixed-e2e.json`. Checked all four query records, empty arrays, added/modified/deleted changes, recovery status, newest-first log and limit/has_more; flag spellings and false/text mode; help, missing/unknown command and invalid flags; the complete rejected command/alias matrix and named/new space refusals; authored/flag/unclassified error messages and cause-carrying domain failure. J1/J3/J4/J5/J6/J7: PASS in exercised end-to-end paths. J2/interface: normalized records PASS, version's diagnostic-free success exception FAIL (R9-02). J8: FAIL (R9-01).
- 2026-12-01 · review · root round 9 safety/docs sweep · global pagination across hosted and real S3 groups, empty retained groups past the end, maximum accepted page/page-size 2147483647, directory three-plus-count cap, defaults and unreachable rows, and LISTING_INCOMPLETE JSONL warning: PASS. Actual PTYs: JSON listing exits without input; text listing still opens the picker and `q` changes nothing; credentials/settings byte-identical before/after. Public root/command help and README/architecture docs compared to live surface and signed interfaces; prior R1/R3/R5/R7 closure scenarios verified, A01 remains the maintainer's signed not-a-defect decision; no prior finding regressed. Human checks: None, so no missing human record. Source/dependency diff confirms no changes to go_away_boilerplate, MCP transport, credentials or interactive widget. New findings: R9-01/R9-02 major, R9-03 minor. Phases 1 and 2 reopened; phases 3 and 4 remain Complete. `**Line:**` remains `running`: findings are open and the supplied worktree already contains uncommitted implementation changes; no source was edited by this review.
- 2026-12-01 · fix · R9-01, R9-02, R9-03 closed · make qa (repository root) before changes: PASS (gofumpt, go vet, staticcheck and go fix clean; every Go package ok; npm 35 pass / 0 fail); make qa x2 after: PASS each run (same checks, coverage 87.6%, npm 35 pass / 0 fail) · notes: R9-01: `app.RefusalMessage` now reads the failure it is given instead of searching for a domain error, and refuses a `*notebook.Error` with a non-nil `Cause`, so only an unwrapped, cause-free domain error keeps the authored line; a cause-free domain refusal, a wrapped refusal, a wrapped domain error and a cause-carrying domain error are pinned in `internal/cli`, and `TestJSONQueryScenarios` runs the real NUL-file `-json status` that returns `COMMAND_FAILED` with the placeholder while text mode keeps its report. R9-02: `router.versionQuery` keeps the `INVALID_LOG_LEVEL` warning off `-json version`, `-json v` and `-json --version`, while every other JSON query keeps it and text mode keeps the logger's fallback warning, pinned by `TestJSONVersionEmitsNoDiagnostics` and the spawned-binary scenario. R9-03: `architecture/errors.md` says a command, flag-value or routing failure writes its one `error` record and nothing else but a `warning` record the router wrote earlier for the same invocation, `architecture/cli.md` and `errors.md` say the authored line belongs to a `*notebook.Error` that is the failure itself with no cause, and the exit/output row says a warning may precede the error. No andons.
- 2026-12-01 · review · router round 10 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail) · R9-01 verified closed: `app.RefusalMessage` keeps the authored line only for an unwrapped, cause-free `*notebook.Error` and collapses wrappers and non-nil `Cause` to the placeholder, pinned by `TestJSONErrorMessagesCollapseCauses`, `TestQueryJSONDoesNotMarshalSecrets` and the NUL-file `-json status` scenario; Run.1–Run.6 and the phase-1 Interface block re-verified; no new findings · notes: 1
- 2026-12-01 · review · query records round 10 Ready · `make qa` x2 (repository root): PASS each run (gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail · logs `/tmp/p2-qa-run1.log`, `/tmp/p2-qa-run2.log`, exit 0 each; no test differed, no andon) · R9-02 verified closed against the gate-built binary: `-json version`, `-json v` and `-json --version` exit 0 with the one version record and an empty stderr under `LOG_LEVEL=not-a-level`, every other JSON query keeps the `INVALID_LOG_LEVEL` warning and text mode keeps its fallback warning; status/log/version records unchanged and the phase-2 Interface block re-verified token-for-token · findings: R10-01 minor · notes: 6

- 2026-12-01 · fix · R10-01 closed · make qa (repository root) before changes: PASS (gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail); make qa x2 after: PASS each run (same checks, coverage 87.6%, npm 35 pass / 0 fail) · notes: R10-01: the `INVALID_LOG_LEVEL` silence is now scoped to a version query that succeeds (`router.versionQuerySucceeds` replaces `router.versionQuery` and accepts a spelling only when no help flag was asked for and the version flags parse), so `LOG_LEVEL=not-a-level -json version --not-a-flag` writes the warning record then the `INVALID_ARGUMENT` error record while `-json version`/`v`/`--version` still exit 0 with the one record and an empty stderr, text mode and every other query unchanged; pinned by `TestJSONVersionEmitsNoDiagnostics` (both refused spellings, shown to fail with the exception reverted) and by the spawned-binary `TestJSONQueryScenarios`. No andons.

- 2026-12-01 · review · query records round 11 Ready · `make qa` x2 (repository root): PASS each run (gofumpt, go vet, staticcheck and go fix clean; 35 Go packages ok; coverage 87.6%; npm 35 pass / 0 fail · logs `/tmp/p2-qa-r11-run1.log`, `/tmp/p2-qa-r11-run2.log`, exit 0 each; no test differed, no andon; `git diff --check` clean, no source edited) · R10-01 verified closed against the gate-built binary: `router.versionQuerySucceeds` scopes the `INVALID_LOG_LEVEL` silence to a successful `version`/`v`/`--version` query, so `-json version --not-a-flag` and `-json v --not-a-flag` write the warning record then the `INVALID_ARGUMENT` error record, while the success spellings (plus `version -json`, `--json version`) exit 0 with the one version record and an empty stderr; `-json log --limit 0`, `-json --version=true` and text mode unchanged; phase-2 Interface block re-verified token-for-token · findings: none new · notes: 3
- 2026-12-01 · review · documentation round 12 Ready · make qa x2 (repository root): PASS each run (gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail) · R9-03 verified closed against the gate-built binary: a warning record precedes the INVALID_ARGUMENT error for LOG_LEVEL=not-a-level -json status --not-a-flag, and the authored-line rule is scoped to an unwrapped, cause-free *notebook.Error (app.RefusalMessage); the version success stays diagnostic-free, -json serve refuses and -json --json=false version writes text; phase-4 Interface block and docs re-verified; no new findings · notes: 3

- 2026-12-01 · review · root round 13 Ready · `make qa` twice, sequentially from `/home/imago/Projects/public/slivingdoc`: PASS each complete run (gofumpt, go vet, staticcheck and go fix clean; same 35 passing Go packages under `-race -count=3 -timeout=30s`; coverage 87.6% against 70% floor; npm 35 pass / 0 fail / 0 skipped). Logs `/tmp/slivingdoc-root-r13-qa1.log`, `/tmp/slivingdoc-root-r13-qa2.log`; corresponding `.exit` files both contain 0. No gate failure or differing test outcome, so no quality andon. `go run github.com/mibk/dupl@v1.0.0 -t 80 .` twice: exit 0, identical five existing test/boundary clone groups, no new actionable duplication. `python3 scripts/check-architecture-links.py`: PASS (29 files); `git diff --check`: PASS.
- 2026-12-01 · review · root round 13 binary sweep · gate-built `.build/slivingdoc`, isolated temporary configuration/private state, dedicated local S3 lease and loopback hosted-listing fixture: both README flows and J1–J8 PASS. Evidence `/tmp/slivingdoc-root-r13-e2e.json` captures 96 binary invocations plus two actual PTYs. Verified all four result records, empty/unpulled/recovery arrays, three change kinds, newest-first history and limit/has_more; boolean spellings/last-wins false-text mode; public command/alias/help matrix; authored command and page-flag refusals, cause-carrying NUL-file placeholder; logger flags/timestamp variable; silent successful version and warning-before-error refused version/v; mixed-backend deterministic/global paging, retained empty groups, maximum parsed page/page-size, defaults, unreachable rows, capped directories and LISTING_INCOMPLETE. JSON PTY exits without stdin; unpaged text PTY opens the existing picker and q leaves credentials/settings byte-identical. Preliminary ad-hoc harness assumptions were corrected (signed S3 setup, private root outside workspace, the lease's preseeded bucket and selecting the correct private state); these were not gate or product failures. An exploratory empty-backend fixture initially supplied AWS_CONFIG_FILE and thereby selected S3; the corrected truly empty environment verifies the no-backend refusal and text parity without that selector.
- 2026-12-01 · review · root round 13 source/docs sweep · all four phase interfaces, acceptance/test/error rows, changed source/test files, public help, repository README and updated architecture documents compared with README Goal/Flows/Scope and user request. Prior R1/R3/R5/R7/R9/R10 findings verified closed; A01 remains closed by the maintainer's signed decision. No new or regressed product/spec gaps. Source/dependency diff leaves go_away_boilerplate, MCP transport, credentials and the interactive widget untouched; text compatibility paths remain intact. Human checks: none, so no missing human record. Review notes appended to all four phase files under README.md.lock.
- 2026-12-01 · review · root round 13 completion hold · product review Ready; all four phases remain Complete and the Findings table has zero Open or Regressed rows. `git status --short` still lists the 34 pre-existing modified/untracked implementation/worklog paths (including README.md.lock), so the requested clean-tree condition is not met: `**Line:**` remains `running`, not `done`. Only worklog Markdown was edited by this review; no source changes were made, staged, committed or discarded.
- 2026-12-01 · maintainer · line closed: root round 13 Ready with zero open findings; every phase Complete; the dirty worktree is the uncommitted implementation awaiting feature sign-off, not a review condition
- 2026-12-01 · review · root round 14 · the signed worklog and the shipped tree disagreed on the JSON pull and commit path (refusal vs two operation records), the operation record carried no `type`, JSON mode still asked for a passphrase, and no scenario covered the path · findings: R14-01/R14-02/R14-03/R14-04 major
- 2026-12-01 · maintainer · `-json pull` and `-json commit` are in scope; their success record is signed as the MCP `SuccessInfo` fields under the record's own `type` (`pull`/`commit`) and `schema_version: 1`, so every record keeps one header and one decoder
- 2026-12-01 · fix · R14-01, R14-02, R14-03, R14-04 closed · `Runtime.AskForSecret` returns before the ask under `p.jsonOutput`, `app.OperationResult`/`app.Operation` give the operation record its header, the Scope, J2, J3, `Parameters`, phase-1/phase-4 matrices, root README, `Usage`, command help and the architecture docs match the shipped contract, and `TestScenarioJSONPullNeverAsks` plus the `pull and commit are records of their operation` case of `TestJSONQueryScenarios` pin the path · make qa x2 on the final tree: PASS each run (gofumpt, go vet, staticcheck and go fix clean; every Go package ok; coverage 87.6%; npm 35 pass / 0 fail)
- 2026-12-01 · fix · R14-05 closed · the shared positional-path refusal and commit's `-m` refusal are authored (`app.Refuse`) and `app.Prefixed` keeps a command prefix from turning them into a cause; the `pull and commit are records of their operation` case asserts both records
