# Phase 3 — Space pagination and records

**Parent:** space · **Class:** composition · [README](README.md)

## Goal

Add deterministic non-interactive pagination and an explicit `space.list` JSON schema while preserving the current human listing and picker.

## Interface

Written to `components/slivingdoc/internal/app/space.go`, `components/slivingdoc/internal/app/present.go`, and `cmd/login/login.go`.

```go
type SpaceListResult struct {
	Type          string        `json:"type"`
	SchemaVersion int           `json:"schema_version"`
	Page          int           `json:"page"`
	PageSize      int           `json:"page_size"`
	Total         int           `json:"total"`
	HasNext       bool          `json:"has_next"`
	Groups        []SpaceGroup  `json:"groups"`
}

type SpaceGroup struct {
	Kind          string     `json:"kind"`
	Endpoint      string     `json:"endpoint,omitempty"`
	Account       string     `json:"account,omitempty"`
	Default       string     `json:"default,omitempty"`
	Hints         []string   `json:"hints"`
	Rows          []SpaceRow `json:"rows"`
}

type SpaceRow struct {
	Name        string   `json:"name"`
	Owner       string   `json:"owner,omitempty"`
	Access      string   `json:"access,omitempty"`
	Directories []string `json:"directories"`
	Reachable   bool     `json:"reachable"`
	Default     bool     `json:"default"`
}

// SpaceList returns a deterministic, non-interactive page of space rows.
func SpaceList(ctx context.Context, page, pageSize int) (SpaceListResult, error)
```

The flags apply only to a list with no positional name. JSON mode rejects `new` and named default selection. The JSON result contains `type`, `schema_version`, `page`, `page_size`, `total`, `has_next`, and `groups`; each group contains explicit backend identity, default name, hints, and the paged rows. Rows contain name, owner/access where applicable, reachability, capped directory display, and default status. Text mode uses the same ordering and applies pagination only when flags are present; no flags preserve the complete current listing. The interactive picker is used only in text mode with no pagination flags.

The complete successful record is:

```json
{"type":"space.list","schema_version":1,"page":1,"page_size":50,"total":2,"has_next":false,"groups":[{"kind":"hosted","endpoint":"https://api.slivingdoc.dev","account":"ada@example.com","default":"notes","hints":[],"rows":[{"name":"main","owner":"ada@example.com","access":"write","directories":[],"reachable":true,"default":false},{"name":"notes","owner":"ada@example.com","access":"write","directories":["/work/notes"],"reachable":true,"default":true}]}]}
```

Consumes: Phase 1 `OutputMode`; README J2, J4, J5, J6; `spaceGroup`, `SpaceRow`, `listing`, and `tui.Columns` (local code).

Clauses:

- `SpaceList.1` rejects non-positive page values before backend work and uses one-based page numbers (J5).
- `SpaceList.2` sorts groups and rows deterministically, then returns the requested global page with `total`, `page_size`, and `has_next` (J5).
- `SpaceList.3` returns explicit group and row DTOs, including empty groups, defaults, hints, reachability, and capped directories (J2, J6).
- `SpaceList.4` never reads stdin or invokes the picker, and named selection/create operations are rejected in JSON mode (J4).
- Without JSON or pagination flags, the existing complete text listing and picker remain unchanged (J7).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | Page and page-size validate and select a deterministic window | J5 | `TestSpacePagination` |
| 2 | JSON records retain group identity, defaults, hints, empty groups, and rows | J2, J6 | `TestSpaceJSONSchema` |
| 3 | JSON never opens the picker or reads stdin | J4 | `TestSpaceJSONIsNonInteractive` |
| 4 | Existing text listing and picker remain unchanged without pagination | J7 | existing space tests and golden diff |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestSpacePagination` | unit | SpaceList.2 | multiple backend groups and rows | one-based page, stable ordering, correct metadata | mix rows between pages or omit empty groups |
| `TestSpacePaginationValidation` | command | SpaceList.1 | zero, negative, and oversized values | normalized invalid-argument refusal or empty page as specified | contact a backend before validation |
| `TestSpaceJSONSchema` | integration scenario | SpaceList.3 | hosted, S3, default, unreachable, hints, and directories | explicit versioned DTO with no secret fields | marshal internal structs or paint functions |
| `TestSpaceJSONIsNonInteractive` | command | SpaceList.4 | forced terminal and input that would block | immediate result | call picker or prompt |
| `TestSpaceTextCompatibility` | command | SpaceList.5 | no JSON and no pagination flags | existing listing/picker output | change text output |

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| page or page-size is not positive | normalized `INVALID_ARGUMENT`, no backend call | `TestSpacePaginationValidation` |
| JSON names a target or create operation | normalized `UNSUPPORTED_OUTPUT`, no default change | `TestSpaceJSONIsNonInteractive` |
| backend listing fails | normalized warning/error record with safe reason and command result policy | `TestSpaceJSONSchema` |

## Golden diff

| Golden | Change |
| --- | --- |
| space text listings and picker snapshots | unchanged without new flags; new paginated text snapshots added |

## Removes

None.

## Local facts

`SpaceRow` does not contain backend identity or default state; `spaceGroup` does. `present.go` currently limits directory display to three entries plus a count. The JSON schema must not marshal either internal type directly.

## Human required

None.

## Implementation notes

Not started.

## Review findings

None.