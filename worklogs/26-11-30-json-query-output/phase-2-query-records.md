# Phase 2 — Query result records

**Parent:** query records · **Class:** composition · [README](README.md)

## Goal

Give `status`, `log`, and `version` stable normalized JSON result records without changing their text output.

## Interface

Written to `components/slivingdoc/internal/app/statuslog.go`, `components/slivingdoc/cmd/version/version.go`, and command packages.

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

Status always returns arrays, including empty arrays. Log preserves newest-first order and exposes the existing `More` fact as `has_more`. Version returns `{"type":"version","schema_version":1,"version":"..."}`. Errors use the phase-1 normalized error projection and never marshal wrapped causes.

The complete successful records are:

```json
{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":false,"changes":[{"path":"README.md","kind":"modified","insertions":2,"deletions":1}]}
{"type":"log","schema_version":1,"path":"/work/notes","entries":[{"message":"Minutes: planning"}],"has_more":false}
{"type":"version","schema_version":1,"version":"1.3.1"}
```

The complete successful records are:

```json
{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":false,"changes":[{"path":"README.md","kind":"modified","insertions":2,"deletions":1}]}
{"type":"log","schema_version":1,"path":"/work/notes","entries":[{"message":"Minutes: planning"}],"has_more":false}
{"type":"version","schema_version":1,"version":"1.3.1"}
```

Consumes: Phase 1 `OutputMode`; README J1, J2, J6; `notebook.Status` and `notebook.History` (import).

Clauses:

- `ReportStatusJSON.1` writes one versioned `status` result containing typed changes and an empty array when there are no changes (J2, J6).
- `ReportLogJSON.1` writes one versioned `log` result with newest-first entries and `has_more` (J2).
- `ReportVersionJSON.1` writes one versioned `version` result without setup or storage access (J2, J3).
- Each presenter returns a write or encoding error before claiming success and never marshals an arbitrary input value (J1, J6).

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

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| status/log domain refusal | normalized error record with stable code and reason | `TestReportStatusJSON`, `TestReportLogJSON` |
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

Not started.

## Review findings

None.