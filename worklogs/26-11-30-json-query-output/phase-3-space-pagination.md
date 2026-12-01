# Phase 3 — Space pagination and records

**Parent:** space · **Class:** composition · [README](README.md)

## Goal

Add deterministic non-interactive pagination and an explicit `space.list` JSON schema while preserving the current human listing and picker.

## Interface

Written to `internal/app/space.go`, `internal/app/present.go`, and `cmd/login/login.go`.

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
func (s *Space) SpaceList(ctx context.Context, page, pageSize int) (SpaceListResult, error)

// pageFlag refuses a value it cannot read as a one-based number with the rule
// it declares, so no record has to echo the value the caller passed (J8).
func (f *pageFlag) Refusal() error
```

The flags apply only to a list with no positional name. JSON mode rejects `new` and named default selection. The JSON result contains `type`, `schema_version`, `page`, `page_size`, `total`, `has_next`, and `groups`; each group contains explicit backend identity, default name, hints, and the paged rows. Rows contain name, owner/access where applicable, reachability, capped directory display, and default status. Text mode uses the same ordering and applies pagination only when flags are present; no flags preserve the complete current listing. The interactive picker is used only in text mode with no pagination flags.

The page flags refuse a non-positive or unreadable value with their own rule (`page must be at least 1`, `page-size must be at least 1`), which the router writes as the `INVALID_ARGUMENT` record's `message` (J8). Every `space` refusal that names a fix is declared with `app.Refuse`, so a JSON caller reads the same one line text mode writes (the missing stored login, an unknown AWS profile, no reachable backend); a refusal whose text interpolates a cause keeps the router's `COMMAND_FAILED` placeholder instead of copying the cause.

The complete successful record is:

```json
{"type":"space.list","schema_version":1,"page":1,"page_size":50,"total":2,"has_next":false,"groups":[{"kind":"hosted","endpoint":"https://api.slivingdoc.dev","account":"ada@example.com","default":"notes","hints":[],"rows":[{"name":"main","owner":"ada@example.com","access":"write","directories":[],"reachable":true,"default":false},{"name":"notes","owner":"ada@example.com","access":"write","directories":["/work/notes"],"reachable":true,"default":true}]}]}
```

Consumes: Phase 1 `OutputMode`, `app.Refusal`, `app.Refuse`, and `app.Refuser`; README J2, J4, J5, J6, J8; `spaceGroup`, `SpaceRow`, `listing`, and `tui.Columns` (local code).

Clauses:

- `SpaceList.1` rejects non-positive page values before backend work and uses one-based page numbers, refusing through a `pageFlag` that declares its rule (J5, J8).
- `SpaceList.2` sorts groups and rows deterministically, then returns the requested global page with `total`, `page_size`, and `has_next` (J5).
- `SpaceList.3` returns explicit group and row DTOs, including empty groups, defaults, hints, reachability, and capped directories (J2, J6).
- `SpaceList.4` never reads stdin or invokes the picker, and named selection/create operations are rejected in JSON mode (J4).
- `SpaceList.5` keeps the existing complete text listing and picker unchanged without JSON or pagination flags (J7).
- `SpaceList.6` declares each `space` refusal that names a fix as an `app.Refusal`, so JSON mode writes that line as the record's `message` and keeps the placeholder for a refusal that interpolates a cause (J8).

## Acceptance criteria

| # | Criterion | Proves | Proof |
| --- | --- | --- | --- |
| 1 | Page and page-size validate and select a deterministic window | J5 | `TestSpacePagination` |
| 2 | JSON records retain group identity, defaults, hints, empty groups, and rows | J2, J6 | `TestSpaceJSONSchema` |
| 3 | JSON never opens the picker or reads stdin | J4 | `TestSpaceJSONIsNonInteractive` |
| 4 | Existing text listing and picker remain unchanged without pagination | J7 | existing space tests and golden diff |
| 5 | A page below one is refused with the flag's authored rule, not the flag parser's text | J5, J8 | `TestJSONSpacePageRuleIsTheRecordMessage` |
| 6 | `space` refusals reach the JSON record as their authored line | J8 | `TestJSONSpaceRefusalMessages` |

## Test cases

| Test | Level | Proves | Given | Then | Must not |
| --- | --- | --- | --- | --- | --- |
| `TestSpacePagination` | unit | SpaceList.2 | multiple backend groups and rows | one-based page, stable ordering, correct metadata | mix rows between pages or omit empty groups |
| `TestSpacePaginationValidation` | command | SpaceList.1 | zero, negative, and oversized values | `INVALID_ARGUMENT` whose `message` is `page must be at least 1` or `page-size must be at least 1`, or an empty page for an oversized page | contact a backend before validation |
| `TestJSONSpacePageRuleIsTheRecordMessage` | command | SpaceList.1 | `-json space --page 0`, `--page -1`, `--page abc`, and `--page-size 0` | one `INVALID_ARGUMENT` record naming the flag's rule | echo the rejected value or the `-h` hint |
| `TestJSONSpaceRefusalMessages` | command | SpaceList.6 | no stored login under `--storage hosted`, an unknown `--profile`, and no reachable backend | one `COMMAND_FAILED` record per failure whose `message` is the authored line text mode writes | write the placeholder for a cause-free refusal, or copy a cause |
| `TestSpaceJSONSchema` | integration scenario | SpaceList.3 | hosted, S3, default, unreachable, hints, and directories | explicit versioned DTO with no secret fields | marshal internal structs or paint functions |
| `TestSpaceJSONIsNonInteractive` | command | SpaceList.4 | forced terminal and input that would block | immediate result | call picker or prompt |
| `TestSpaceTextCompatibility` | command | SpaceList.5 | no JSON and no pagination flags | existing listing/picker output | change text output |

## Error management

| Failure | Expected outcome | Test |
| --- | --- | --- |
| page or page-size is not positive | normalized `INVALID_ARGUMENT` whose `message` is `page must be at least 1` or `page-size must be at least 1`, no backend call, no rejected value | `TestSpacePaginationValidation`, `TestJSONSpacePageRuleIsTheRecordMessage` |
| JSON names a target or create operation | normalized `UNSUPPORTED_OUTPUT`, no default change | `TestSpaceJSONIsNonInteractive` |
| no stored login, unknown AWS profile, or no reachable backend | normalized `COMMAND_FAILED` whose `message` is the authored refusal line, no cause | `TestJSONSpaceRefusalMessages` |
| backend listing fails, or a refusal interpolates a cause (S3 identity diagnostic, the site's own words) | normalized warning or the `COMMAND_FAILED` placeholder, never the cause | `TestSpaceJSONSchema` |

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

| Run   | Commit      | Command  | Result |
| ----- | ----------- | -------- | ------ |
| start | 8b96fe6+wip | `make qa` | PASS: lint clean, every Go package ok, npm 35 pass / 0 fail |
| end   | 8b96fe6+wip | `make qa` | PASS: lint clean, 35 Go packages ok, coverage 87.6%, npm 35 pass / 0 fail |
| end   | 8b96fe6+wip | `make qa` | PASS: lint clean, 35 Go packages ok, coverage 87.6%, npm 35 pass / 0 fail |
| replan | 8b96fe6+wip | — | re-planned 2026-12-01 for R5-01: `pageFlag.Refusal`, the cause-free refusals declared with `app.Refuse`, and the `TestJSONSpacePageRuleIsTheRecordMessage` / `TestJSONSpaceRefusalMessages` rows (J8) |
| fix-start | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |
| fix-end   | 8b96fe6+wip | `make qa` | PASS: lint clean, all Go packages ok, npm 35 pass / 0 fail |

Andon: none.

Surprises:

- Only the prepared command knows the flags-resolved backends, so `SpaceList`
  is a method of the prepared `Space`. The block first wrote it receiver-less
  and recorded the deviation here (R5-02); it now carries the method form, so
  the block and the implementation agree and nothing is left to this section.
- The block's `SpaceRow` is the new JSON record, so the pre-existing internal
  row type became `spaceRow`. Every use is inside `internal/app/space.go` and
  `internal/app/present.go`; no test, other package, or JSON field changed.
- A non-positive or unreadable page is refused by the flag (`pageFlag`) while
  the flags are parsed, so the router's existing flag-error path emits the
  normalized `INVALID_ARGUMENT` record. `pageFlag` declares its rule through
  `Refusal()` (J8), so the record carries `page must be at least 1` /
  `page-size must be at least 1` and never the parser's text, the rejected
  value or the `-h` hint; a flag that declares nothing still records
  `invalid command flags`. `TestJSONSpacePageRuleIsTheRecordMessage` pins the
  records and the unchanged text lines.
- The signed-off `SpaceGroup` names only `kind`, `endpoint` and `account`, so
  two S3 identities that differ only in region or profile emit identical group
  records where the text listing names endpoint, region and profile. The schema
  test therefore plants an explicit endpoint; widening the record would change
  the signed-off interface, so it is left to plan.
- The paginated text listing (the new snapshot of the `Golden diff` row) prints
  every group header of the listing and only the page's rows, then the caption
  `page N, S rows per page, T targets`; the hints still come from the complete
  listing. JSON mode emits one `LISTING_INCOMPLETE` warning when a backend
  could not be listed and keeps the reason in the group's `hints`, because no
  raw text may reach stderr in JSON mode (J1).
- `architecture/login.md` and `architecture/tui.md` still list `SpaceRow` in
  their space and presentation symbol tables and say nothing about `--page`,
  `--page-size`, `space.list` or `Space.renderPage`. Phase 4 owns the
  documentation rows, so the correction is recorded here rather than made in
  this phase.
- The phase's Interface citation named `components/slivingdoc/internal/...`,
  the same plan-owned defect phase 2 corrected in its own block; it now names
  `internal/app/space.go` and `internal/app/present.go`.
- The listing's cause-free refusals — the missing stored login, the unknown
  or unselected AWS profile, no reachable backend, the expired login, and an
  S3 flag beside a hosted backend — are declared with `app.Refuse`, so their
  record message is byte-identical to the text-mode line, which
  `TestJSONSpaceRefusalMessages` checks by running both modes over the same
  input. The refusal that interpolates the S3 identity's own words keeps a
  plain error and therefore the `COMMAND_FAILED` placeholder, and the create
  and set-default refusals stay plain because JSON mode refuses those
  operations before setup (J4). `SpaceList`'s own page guard is the flag
  path's rule repeated for a caller that builds the values itself.

## Review findings

### Review 5, 2026-11-30

Gate: `make qa` from the repository root, run twice after review start:
**PASS** each run — gofumpt, `go vet`, staticcheck and `go fix` clean, 35 Go
packages `ok`, coverage 87.6 % (floor 70 %), npm suite 35 pass / 0 fail; the
five phase tests were also run on their own and pass. No test differed between
the two runs, so no andon.

The written interface matches the phase `Interface` block field for field:
`SpaceListResult`, `SpaceGroup` and `SpaceRow` carry the declared fields, types
and tags, no member outside the block is exported, and every row of
`Acceptance criteria` and `Test cases` names a test that exists and runs.
Checked against a binary built from the tree: `-json space --page 2` writes one
`space.list` record plus one `LISTING_INCOMPLETE` warning on stderr,
`-json space notes` exits 1 with the `UNSUPPORTED_OUTPUT` record, and
`space --page 1` writes the group headers, the page's rows and the caption with
no picker, while `space` without flags is byte-identical to the earlier
listing.

Findings:

- [x] `R5-01` (`minor`, owner `plan`) — **resolved by fix 2026-12-01**: J8 is
      implemented. The router projects every failure through
      `app.RefusalMessage`, so an authored refusal — a domain
      `*notebook.Error`, an `app.Refusal` a command declared with
      `app.Refuse`, or a `Refuser` flag's own rule — is the record's
      `message`, and everything that wraps a cause or is unclassified keeps
      `command could not be completed`. `-json space --page 0` now records
      `page must be at least 1` and `-json space --storage hosted` records
      the login line text mode writes (`TestJSONErrorMessagesKeepAuthoredRefusals`,
      `TestJSONErrorMessagesCollapseCauses`,
      `TestJSONFlagRefusalKeepsAuthoredRule`,
      `TestJSONSpacePageRuleIsTheRecordMessage`,
      `TestJSONSpaceRefusalMessages`). The original finding:
      `internal/cli/route.go:204,337` with
      `internal/app/space.go:909`: every authored refusal is replaced by a
      placeholder before it reaches the record, so a JSON caller never learns
      why the command failed. Failure scenario: with no stored login
      `slivingdoc -json space --storage hosted` writes
      `{"type":"error","schema_version":1,"code":"COMMAND_FAILED","message":"command could not be completed","exit_code":1}`
      where text mode writes `error: space: --storage hosted needs a stored
      login; run 'slivingdoc login'`;
      `slivingdoc -json space --storage s3 --profile nope` likewise loses
      `space: no AWS profile named nope; check ~/.aws/config`; and
      `slivingdoc -json space --page 0` writes
      `"code":"INVALID_ARGUMENT","message":"invalid command flags"` while the
      README's `Errors and warnings` section documents
      `{"code":"INVALID_ARGUMENT","message":"page must be at least 1",…}` for
      exactly that input. Unmet clause: README `Errors and warnings` (a record
      is one object with `code`, `message` and `exit_code`, and only causes,
      credentials, tokens, raw command lines and ANSI text are excluded) and
      this phase's `Error management` row "normalized warning/error record with
      safe reason". `commandFail` keeps a reason only for `*notebook.Error` and
      `space` raises plain errors, so the whole JSON surface this phase lands
      reports one opaque failure. Reproduced with a binary built from the
      working tree. Action: carry the authored refusal — the text-mode line is
      already one sanitized line — into the record's `message`, keep the
      placeholder for an unclassified wrapped cause only, and pin both
      records; or amend the README section and the `Error management` row if
      the placeholder is the intended contract, which is why the owner was
      `plan`.

- [x] `R5-02` (`minor`, owner `fix`) — **verified closed 2026-12-01**: the
      `Interface` block now writes
      `func (s *Space) SpaceList(ctx context.Context, page, pageSize int) (SpaceListResult, error)`,
      matching `internal/app/space.go:1818` token for token, and the Surprises
      entry no longer records a deviation. The original finding:
      `phase-3-space-pagination.md:43`: the
      `Interface` block declares
      `func SpaceList(ctx context.Context, page, pageSize int) (SpaceListResult, error)`
      with no receiver, and the implementation is
      `func (s *Space) SpaceList(...)` (`internal/app/space.go:1818`); the
      deviation is recorded only in `Surprises`. Unmet clause: the phase's
      written interface is the block. Failure scenario: a reader who takes the
      block as the seam looks for a package-level `SpaceList` and finds none.
      Action: amend the block to the method form.

- [x] `R5-03` (`minor`, owner `plan`) — **resolved by plan 2026-12-01**: J5 now
      states that an out-of-range page keeps every group with an empty `rows`
      array, `has_next:false`, and an unchanged `total`, and succeeds, which is
      what the `space.list` record does (`TestSpacePagination`). The original
      finding: `README.md:89` (J5) promised that "an
      out-of-range page returns an empty `items` array and success", but no
      record in this worklog has an `items` member: the signed `space.list`
      record pages `groups[].rows`, and an out-of-range page returns every
      group with `"rows":[]` (`internal/app/space.go:1837`,
      `space_json_test.go:112-121`). Unmet clause: J5's wording against the
      `Command output interface` block. Failure scenario: a consumer written
      against J5 waits for `items`, which never arrives, and reads the empty
      page as a missing field. Action: say `groups[].rows` in J5 (phase 4 owns
      the README rows).

- [x] `A01` (`design andon`, owner `maintainer`) — **closed 2026-12-01 by the
      maintainer as not a defect**: bucket names are unique, a failed operation
      records no target, and two proven identities that reach one bucket keep
      their rows in separate groups with re-selection by name, so `SpaceGroup`
      stays as signed and no `region`/`profile` field is added. Original
      finding: `internal/app/space.go:1786`:
      `SpaceGroup` names only `kind`, `endpoint` and `account`, so two S3
      identities that differ only in region or profile serialise to identical
      group records, while `space.go:1880` orders them by the region and
      profile the record then drops and the text header names all three.
      Failure scenario: settings that record a target at `https://s3.example`
      in `eu-north-1` while the flags select the same endpoint in `us-east-1`
      produce two `{"kind":"s3","endpoint":"https://s3.example"}` groups whose
      rows cannot be attributed to one identity nor re-selected from the
      record. J6 permits a subset of the text facts, so this is not an `R`
      finding: the record cannot carry what a consumer paging across such
      identities needs. Action: decide whether `SpaceGroup` gains
      `region`/`profile` or the README states that group identity is
      endpoint-and-account only.

Verified good:

- `note` — the record matches the README example field for field and in order
  (`type` … `groups`; `kind` … `rows`; `name` … `default`), with `omitempty` on
  `endpoint`, `account`, `default`, `owner` and `access`. `hints`, `rows` and
  `directories` are always arrays (`spaceGroupRecord` copies into a fresh
  slice, `cappedDirectories` returns one), and `TestSpaceJSONSchema` decodes
  with `DisallowUnknownFields`, so no internal type or extra fact can leak.
- `note` — J5 ordering holds: `sortedSpaceGroups` clones the listing, sorts
  each group's rows by name and the groups stably by kind, endpoint, region,
  profile then account, and `spacePage` cuts one global window from that order;
  two calls for the same page marshal identically
  (`TestSpacePagination`), and an S3 access key id reaches no record.
- `note` — the page arithmetic cannot overflow: `pageFlag.Set` funnels through
  `parseUnsigned` (`internal/app/config.go:805`, 31-bit), so
  `(page-1)*pageSize` stays below 2^63; an out-of-range page is empty, keeps
  every group and `total`, reports `has_next:false`, and succeeds.
- `note` — J4 holds on both paths: `PrepareSpace` refuses a named or create
  operation in JSON mode before reading credentials or settings, the router
  refuses it before setup, `listJSON` never reaches the picker, and
  `TestSpaceJSONIsNonInteractive` proves no stdin read, no
  `POST /cli/v1/spaces` and an unchanged default under a forced terminal.
- `note` — J7 text compatibility: `list` keeps the earlier path when no page
  flag is set, the pre-existing listing and picker tests are untouched and
  pass, and the group-per-page layout with the caption appears only with
  `--page`/`--page-size`.
- `note` — `architecture/login.md` still lists `SpaceRow` and omits `--page`
  and `--page-size`; the phase already records that phase 4 owns those rows, so
  no finding is filed for it.

### Review 6, 2026-12-01

Gate: `make qa` from the repository root, run twice: **PASS** each run —
gofumpt, `go vet`, staticcheck and `go fix` clean, 35 Go packages `ok`,
coverage 87.6 % (floor 70 %), npm suite 35 pass / 0 fail. No test differed
between the two runs, so no andon; the phase's own tests were also run alone
and pass.

Prior findings:

- [x] `R5-01` (`minor`) — **verified closed**: the error records now carry the
      authored refusal. Checked with a binary built from the tree:
      `-json space --page 0|--page -1` writes `INVALID_ARGUMENT` with
      `page must be at least 1`, `--page-size 0` with
      `page-size must be at least 1`, `-json space --storage hosted` writes
      `COMMAND_FAILED` with `space: --storage hosted needs a stored login; run
      'slivingdoc login'`, `--profile nope` with `space: no AWS profile named
      nope; check ~/.aws/config`, and each line is byte-identical to the text
      mode line for the same input. No record carries the rejected value, the
      parser's text or the `-h` hint. J8 holds on the paths it binds: a
      domain refusal and a declared refusal keep the authored line, a
      cause-carrying or unclassified failure (including a refusal wrapped with
      `%w` and a manifest S3 identity failure) keeps
      `command could not be completed`, and the `code` never changes with the
      message (`internal/cli/route.go:199-217,364-389`,
      `internal/app/command.go:229-255`).
- [x] `R5-02` (`minor`) — **verified closed**: the `Interface` block writes
      `func (s *Space) SpaceList(ctx context.Context, page, pageSize int) (SpaceListResult, error)`
      (`phase-3-space-pagination.md:43`) and `internal/app/space.go:1838`
      matches it token for token; `SpaceListResult`, `SpaceGroup`, `SpaceRow`
      and `pageFlag.Refusal` match the block field for field and no other member
      was added.
- [x] `R5-03` (`minor`) — closed by plan; J5 and the record agree on
      `groups[].rows` for a page past the end (`space_json_test.go:114-125`).
- [x] `A01` (`design andon`) — closed by the maintainer as not a defect; the
      signed schema is unchanged: `SpaceGroup` still names `kind`, `endpoint`,
      `account`, `default`, `hints` and `rows`, and `compareSpaceHeaders` keeps
      ordering the groups it cannot serialise apart (`space.go:1913-1921`).

Findings: none new. No regression: the phase tests, the phase 1 and 2 router,
record and text-compatibility tests, and the npm suite all pass unchanged.

Verified good:

- `note` — J8's mechanical rule is visible in the argument-validation path
  too: `-json space --storage bogus` (`space.go:314`),
  `-json space --endpoint notaurl` (`space.go:326`) and
  `-json space --prefix /abs` (`space.go:422`) reach the record as the
  placeholder, because those refusals are built with `fmt.Errorf("…: %w", err)`
  and J8 assigns every `%w` failure to the placeholder. Text mode names the fix
  for each. That is the rule as signed, not a gap in `SpaceList.6`, which keeps
  the placeholder for a refusal that interpolates a cause.
- `note` — the record's `hints` can carry a recorded backend's own error text
  through `mcp.Redact` (`space.go:1532-1545`, `1368`), the way the text listing
  already does; the tokens, keys and login userinfo are scrubbed, so the JSON
  surface adds no secret to what text mode prints (J6). A future phase that
  wants hints free of cause text would have to change text mode with it.
- `note` — the two `make qa` runs produced the same coverage (87.6 %) and the
  same result for every package, so the gate is stable on this tree.

### Review 9, 2026-12-01 — root sweep

No new phase-3 findings. Against the built binary and both a loopback hosted fixture and a dedicated real local S3 lease, verified global sorted paging across backend groups, defaults, retained empty groups and unchanged totals beyond the end, maximum accepted page values, directory capping, unreachable default rows and the LISTING_INCOMPLETE warning. JSON on actual terminal streams finishes without reading input; plain unpaged mode still opens the picker and `q` leaves credentials/settings byte-identical. Prior R5-01/R5-02/R5-03 remain resolved in their stated scenarios; A01 stays closed by the maintainer's decision. Phase remains Complete.

### Review 13, 2026-12-01 — root sweep

- note — `SpaceList.1`–`SpaceList.6` and the signed DTOs rechecked. Gate-built binary over a loopback hosted fixture and real local S3 lists globally sorted groups/rows, pages across the group boundary without duplication, retains empty groups past the end, reports unchanged total/has_next and accepts maximum parsed positive values. Defaults, reachability, normalized degraded-listing warning and three-plus-count directories verified. Actual PTYs prove JSON completes without input while unpaged text still opens the picker; q leaves credentials/settings byte-identical. R5 findings remain closed; A01 remains the maintainer's not-a-defect decision, not a schema change. No regression or new finding.
- note — both full `make qa` runs passed; root journal records commands, evidence and the clean-worktree completion hold.
