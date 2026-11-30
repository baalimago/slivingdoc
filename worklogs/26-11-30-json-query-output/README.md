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

**Line:** waiting on human: root

| # | Node | Parent | Class | Interface | Status |
| --- | ---- | ------ | ----- | --------- | ------ |
| 1 | JSON mode and router contract | router | contract | `cli.Run` / `ProcessOptions.Output` | Not Started |
| 2 | Query result records | query records | composition | `status`, `log`, `version` JSON presenters | Not Started |
| 3 | Space pagination and records | space | composition | `space --page --page-size` and `space.list` | Not Started |
| 4 | Command integration and documentation | documentation | composition | command matrix, help, architecture and README | Not Started |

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

`serve`, `pull`, `commit`, `login`, `logout`, and `encrypt` reject `-json` before setup because they are protocol, mutating, or potentially interactive commands. `space` in JSON mode is a non-blocking listing only: positional selection and `new` reject JSON mode. The existing human picker remains unchanged without `-json`.

## Root facts

**J1 — JSONL is strict.** With JSON mode selected, every non-empty line emitted on stdout or stderr is one JSON object; no ANSI, table text, usage text, prompts, carriage returns, or raw logger lines are emitted. `-json=false` selects text. Binds the router, output mode, logger, and every query presenter.

**J2 — Results are normalized.** Successful query output is one result object on stdout with a stable `type` and `schema_version`; it is never captured text. Errors and warnings are normalized records on the stream used by their text equivalent. Binds all query presenters and the router error path.

**J3 — Query coverage is explicit.** JSON is supported only by list/status/version queries: `space`, `status`, `log`, and `version`. `serve` remains MCP JSON-RPC and rejects JSONL mode before startup. Binds command dispatch and help.

**J4 — No interactive JSON.** JSON mode never opens a picker, reads stdin, signs in, asks for a passphrase, or creates/selects a space. Binds `space`, command setup, and future query commands.

**J5 — Pagination is deterministic.** `--page` is one-based and defaults to `1`; `--page-size` defaults to `50` and must be positive. Pagination applies to rows in one globally ordered space listing after backend groups and rows are sorted by stable identity and name. The result reports `page`, `page_size`, `total`, and `has_next`; an out-of-range page returns an empty `items` array and success.

**J6 — JSON is an allowlist.** DTOs use explicit fields and JSON tags. They never marshal credentials, tokens, causes, paint functions, or arbitrary domain structs. Space output may expose the same endpoint/account/owner/name/access facts already shown by text output, but never secret keys; directory display is capped to the existing three-plus-count form.

**J7 — Text compatibility is preserved.** Without `-json`, and without space pagination flags, existing command output, picker behavior, exit status, and dependency timing remain unchanged. Binds all phases.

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

Error records never include wrapped causes, credentials, tokens, raw command lines, or ANSI text.

### Rejected JSON commands

`serve`, `pull`, `commit`, `login`, `logout`, and `encrypt` emit the error record below and exit 1 without setup. `space <name>` and `space new <name>` use the same record:

```json
{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT","message":"-json is supported only for non-blocking query commands","exit_code":1}
```

## Parameters

| Parameter | Default | Decided by |
| --- | --- | --- |
| JSON flag | off; `-json`, `--json`, and `-json=<bool>` follow clai boolean parsing | maintainer, 2026-11-30 |
| JSON result type | `status`, `log`, `version`, `space.list` | worklog contract |
| JSON schema version | `1` | worklog contract |
| Space page | `1` | worklog contract |
| Space page size | `50` | worklog contract |
| Space ordering | backend kind, backend identity, then space name; stable within each group | worklog contract |

## Validation policy

### Gates

```sh
cd components/slivingdoc && make qa
```

Run the gate once before and twice after every phase. The gate uses the local S3 test lease and does not contact production storage.

### Human checks

None.

## Findings

| ID | Severity | Node | Owner | Status | Summary |
| --- | -------- | ---- | ----- | ------ | ------- |

## Session journal

- 2026-11-30 · plan · README drafted after source research of router, status, log, version, space, and presentation paths
- 2026-11-30 · plan · validation fixes: added sub-package ownership, explicit interface clauses, compatibility invariant J7, DTO members, and clause-level test references
- 2026-11-30 · validate · V1 Ready · structural inspection: tree, dependencies, clauses, flows, provenance, classes, and human sections checked · notes: 2
- 2026-11-30 · plan · README amended: added the normative output interface and exact success, warning, error, and unsupported-command JSONL records for every supported query
- 2026-11-30 · validate · V2 Ready · structural inspection: output records, schema fields, stream rules, and phase references checked · notes: 1