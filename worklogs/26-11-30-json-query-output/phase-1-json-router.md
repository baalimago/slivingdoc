# Phase 1 — JSON mode and router contract

**Parent:** router · **Class:** contract · [README](README.md)

## Goal

Select and propagate clai-compatible JSONL mode before any logger, command, or startup dependency can emit output.

## Interface

Written to `components/slivingdoc/internal/cli/cli.go`, `components/slivingdoc/internal/cli/route.go`, and `components/slivingdoc/internal/app/app.go`.

```go
type OutputMode int

const (
	OutputText OutputMode = iota
	OutputJSON
)

// cli.Run scans -json before logger construction and passes the mode to every command.
func Run(ctx context.Context, args []string, engine git.Engine, opts app.ProcessOptions) int
```

`-json`, `--json`, and `-json=<bool>` use clai's boolean rules. JSON mode emits JSONL records only. Supported commands are `space` list, `status`, `log`, and `version`; all other commands reject it before setup. `serve` never wraps MCP stdout. The router's help, usage, and error paths use normalized JSON records when JSON was requested. The scanner preserves value-taking flags, `--`, and existing command flag placement.

The rejected-command record is exactly `{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT","message":"-json is supported only for non-blocking query commands","exit_code":1}`. Invalid flag and routing errors use the same fields with their own stable code and message.

The rejected-command record is exactly `{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT","message":"-json is supported only for non-blocking query commands","exit_code":1}`. Invalid flag and routing errors use the same fields with their own stable code and message.

Consumes: README J1, J2, J3, J4; clai's `internal/cli/compose.go` scanning behavior (import).

Clauses:

- `Run.1` selects the output mode before logger construction and passes it to command setup and execution (J1).
- `Run.2` accepts clai-compatible JSON flag spellings and preserves value-taking flag values and `--` (J1).
- `Run.3` rejects unsupported commands before setup with one normalized error record and a nonzero exit (J3, J4).
- `Run.4` emits only JSONL records on both streams when JSON mode is selected (J1, J2).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | JSON selection occurs before logger and command setup | J1 | `TestJSONModeInitializesBeforeOutput` |
| 2 | Accepted boolean spellings match clai | J1 | `TestJSONFlagForms` |
| 3 | Unsupported commands refuse before setup | J3, J4 | `TestJSONCommandMatrix` |
| 4 | Every JSON output line parses as one object on both streams | J1, J2 | `TestJSONRouterRecords` |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestJSONFlagForms` | contract suite | Run.2 | flag before/after command, `=true`, `=false`, `--` | expected mode and positional args | consume a value flag's value |
| `TestJSONCommandMatrix` | command | Run.3 | each supported and rejected command | correct setup/result or normalized refusal | open engine, store, picker, or prompt for rejected command |
| `TestJSONRouterRecords` | integration scenario | Run.4 | help, unknown command, flag error, warning, query error | JSON object per non-empty line, no ANSI | emit raw usage or error text |
| `TestServeJSONRefusesBeforeSetup` | command | Run.3 | `-json serve` | one JSON error and no MCP bytes | start the server |

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| invalid `-json` boolean | normalized `INVALID_ARGUMENT`, exit 1 | `TestJSONFlagForms` |
| JSON requested for mutation/protocol command | normalized `UNSUPPORTED_OUTPUT`, exit 1 | `TestJSONCommandMatrix` |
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

Not started.

## Review findings

None.