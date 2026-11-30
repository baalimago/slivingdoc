# Phase 4 — Command integration and documentation

**Parent:** documentation · **Class:** composition · [README](README.md)

## Goal

Publish the command matrix, help text, architecture, and release tests for normalized JSON queries.

## Interface

Written to `components/slivingdoc/architecture/cli.md`, `components/slivingdoc/architecture/tui.md`, `components/slivingdoc/README.md`, command help strings, and release/integration tests.

```go
type JSONQueryDocumentation interface {
    // DocumentJSONContract publishes the stable public query-output rules.
    DocumentJSONContract() error
}

// Public CLI contract documented by this phase:
JSON query commands: space [list], status, log, version
JSON-rejected commands: serve, pull, commit, login, logout, encrypt
Flag: -json | --json | -json=<bool>
Space flags: --page N, --page-size N
```

Documentation states JSONL framing, stdout/stderr routing, schemas, exit behavior, pagination, command coverage, and the fact that `serve` remains MCP JSON-RPC. Release tests assert the public command surface and that text mode stays unchanged.

Consumes: Phases 1–3; README J1–J7.

Clauses:

- `DocumentJSONContract.1` documents every supported and rejected command, flag spelling, stream rule, schema version, and pagination rule (J1–J5).
- `DocumentJSONContract.2` documents that text mode remains the compatibility path and that `serve` remains MCP JSON-RPC (J3, J7).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | Help documents the complete JSON command matrix | J3, J4 | `TestHelpTextNamesJSONContract` |
| 2 | Architecture documents JSONL and pagination semantics | J1, J5 | documentation review and release tests |
| 3 | Full query scenarios pass with no mixed output | J1, J2 | `TestJSONQueryScenarios` |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestHelpTextNamesJSONContract` | command | DocumentJSONContract.1 | command help and root usage | supported/rejected commands and flags are named | advertise unsupported behavior |
| `TestJSONQueryScenarios` | integration scenario | DocumentJSONContract.2 | status, log, version, space, errors, warnings | every record parses and schemas match | emit ANSI, prompts, or human text |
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

Not started.

## Review findings

None.