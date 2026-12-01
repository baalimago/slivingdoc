# Error taxonomy

How failures are classified from the storage and Git layers up to the MCP tool result and the CLI exit code. The taxonomy is stable API: the `code`, `reason`, `action`, `retryable` flag, and structured `files` are contract; message text is not. This doc answers "which error does a caller see for this failure, and where is that decided?"

Read this when: adding a failure mode, a reason or action token, a store refusal, changing retryability, redaction, the engine `detail` allowlist, strict JSON rejection, or how the CLI exits on an error.

## Key files

| File | Purpose |
|------|---------|
| `internal/notebook/errors.go` | `Code`, `Reason`, `FileReason`, `Action` tokens; `actionForPairing`, `actionFor`; `Error` (`Code`, `Reason`, `Action`, `Message`, `Files`, `Recovery`, `Cause`); `ErrorFile`; `RecoveryReport`, `RemoteAccepted`; constructors `invalidRequest`, `contentConflict`, `storageIntegrity`, `storageFailure` (with `refusalMessage`, `storageSays` and `storeRefusal`), `remoteBusy`, `recoveryFailure` (with `recoveryRefusalMessages`); `isRefusalReason`; internal `errCASLost`, `errManifestRefused`, `errStaleManifest`; `contentConflictFiles` |
| `internal/notebook/notebook.go` | `mapLocalError`, `scanErrorFiles`, `failAfterAccept`, `ValidateMessage` |
| `internal/git/errors.go` | Named engine failures `ErrNoNewObjects`, `ErrObjectMissing`, `ErrEmptyPack`, `ErrHeadRequired`; `UnsupportedModeError` |
| `internal/git/policy.go` | `OverlapError` (both path sets name one path; a startup refusal) |
| `internal/storage/store.go`, `manifest.go`, `key.go`, `sha256.go`, `uuid.go`, `encrypted.go` | Storage sentinels `ErrNotFound`, `ErrPreconditionFailed`, `ErrTransport`, `ErrIncompatible`, `ErrQuotaExceeded`, `ErrRequestLimit`, `ErrRateLimited`, `ErrAccessDenied`, `ErrTooLarge`, `ErrCredentialRenewed`, `ErrIntegrity`, `ErrUpgradeRequired`, `ErrKeyRequired`, `ErrInvalidKey`, `ErrInvalidPrefix`, `ErrInvalidSHA256`, `ErrInvalidUUID`; the `Refusal` type; `envelopeError` (a key-material refusal — `ErrKeyRequired` when the process holds no secret at all — or `ErrUpgradeRequired` for an unsupported envelope) |
| `internal/crypt/keyring.go`, `kdf.go`, `envelope.go` | `ErrKeyRejected`, `ErrKeyringLocked`, `ErrCandidateLimit`, `ErrKDFGate`, `ErrKDFParams`, `ErrSecretBounds`, `ErrMalformedEnvelope`, `ErrUnsupportedFormat`, `ErrAuthentication`, `ErrEnvelopeTooLarge` |
| `internal/keyrecord/`, `internal/recovery/` | The key-record and recovery-code refusals: `ErrNoMaterial`, `ErrEnvfile`, `ErrUnsupportedVersion`, `ErrExposed`, `ErrTooLarge` (module-internal, re-worded by the command) |
| `internal/app/signin.go` | The first-use sign-in reasons `SIGN_IN_REQUIRED` (`signIn.signInRequired`) and `SETUP_REQUIRED` (`setupRequired`), raised before a `serve` without a credential has a store ([login.md](./login.md), Sign in on first use); `SETUP_REQUIRED` is a permanent refusal (`mcp.permanentRefusal`) |
| `internal/notebook/encryption.go`, `internal/app/encryption.go` | The encryption reasons `KEY_REQUIRED`, `KEY_REJECTED`, `KEY_MATERIAL_INVALID`, `DOOR_LIMIT`, `ENCRYPTION_ALREADY_ENABLED`, `ENCRYPTION_NOT_ENABLED` ([encryption.md](./encryption.md)) |
| `internal/workspace/path.go`, `scan.go` | `ErrInvalidPath`, `PathEscapeError`, `ErrSymlink`, `ErrUnsupportedFile`, `ErrInvalidContent`, `ScanError` |
| `internal/strictjson/json.go` | `Parse` rejections (malformed, duplicate field, `null`, non-`uint64` number, trailing data), `RejectUnknown` |
| `internal/mcp/errors.go` | `ToolError`, `ErrorFile`, `ErrorRange`, `RecoveryInfo`, `MapError`, `mapNotebookError`, `safeEngineDetail`, `retryable`, `permanentRefusal`, `invalidPathMessage`, `decodeFailureError`, `invalidRequest`, `Redact`, `redactValues`, the redaction regexes |
| `internal/app/command.go` | `Report` (CLI rendering; returns `errors.New(te.Code)`), `fileReasonWords`, `actionWordings`; the authored refusals a JSON error record keeps: `Refusal`, `Refuse`, `Refuser`, `RefusalMessage`, `RefusalLine` |
| `internal/cli/route.go` | `commandFail`, `routingFail`, `jsonFailure`, `flagRefusal`: which message a JSON error record carries, and under which code |
| `internal/app/app.go` | Startup refusal wrapping: `app: invalid configuration: ...`, `app: open native engine: ...`, `app: create object store: ...` / `app: create hosted store: ...` (`realStoreFactory`), and in `checkStore` `app: INCOMPATIBLE_STORE: ...`, `app: hosted storage refused the token: ...` (or `refused the token minted for space ...: ...; run 'slivingdoc space' ... or 'slivingdoc login' again` for a token minted from a stored login), `app: the stored login could not mint a token for space ... at <site>: ...` (`mintRefusal`, `minted.go`), `app: hosted storage check failed: ...` |

## Flow

```text
storage / git / workspace error
  → notebook maps it to *notebook.Error{Code, Reason, Action(actionFor), Files, Recovery, Cause}
  → app.Service returns it unchanged
MCP:  handler.resultFor(err) → mcp.MapError(err)   (the CLI report uses the same mapper)
        *notebook.Error                    → mapNotebookError (Redact message, safeEngineDetail)
        workspace.ErrInvalidPath/ErrSymlink → INVALID_REQUEST / PATH_OUTSIDE_ROOT / FIX_INPUT
                                               (a one-shot command's path only)
        context.Canceled/DeadlineExceeded  → not a domain error: protocol error
        anything else                      → STORAGE_FAILURE / INTERNAL / RETRY, retryable
      retryable(code, reason): STORAGE_FAILURE or RECOVERY_FAILURE with STORAGE_FULL,
                               REQUEST_LIMIT, ACCESS_DENIED, OBJECT_TOO_LARGE or
                               UPGRADE_REQUIRED → false
      → errorResult: isError + errorText + ToolError{DiagnosticID = mcpReqID, ReadOnly, Writable}
      decode failure → decodeFailureError → notebook message error keeps its tokens,
                                            else INVALID_REQUEST / MALFORMED_INPUT
CLI:  app.Report(out, result, err, ...) → MapError → writeError → return errors.New(code)
      → the router prints `error: <CODE>` on stderr and exits 1
Startup: Setup error → router prints `error: <err>` on stderr (`✗ <err>` on a terminal), exit 1, empty stdout
```

## Behavior

**Codes.** `notebook.Code` values plus the startup-only `INCOMPATIBLE_STORE`:

| Code | Meaning | Retryable (`mcp.retryable`) |
|---|---|---|
| `INVALID_REQUEST` | bad input or a refused state before Git/S3 work, or a first pull refused before L or the pull state changes | no |
| `CONTENT_CONFLICT` | three-tree conflict, or unresolved markers in a commit | no |
| `REMOTE_BUSY` | CAS lost `--commit-retries` + 1 times | yes |
| `STORAGE_FAILURE` | store operation failed without a known accepted result; also the fallback for unknown errors | yes, except reasons `STORAGE_FULL`, `REQUEST_LIMIT`, `ACCESS_DENIED`, `OBJECT_TOO_LARGE`, `UPGRADE_REQUIRED` |
| `STORAGE_INTEGRITY` | stored or local state failed validation | no |
| `RECOVERY_FAILURE` | failure after local mutation began, or entry recovery of an earlier such failure; generic recovery ran | yes, except reasons `STORAGE_FULL`, `REQUEST_LIMIT`, `ACCESS_DENIED`, `OBJECT_TOO_LARGE`, `UPGRADE_REQUIRED` |
| `INCOMPATIBLE_STORE` | startup probe failed, or the hosted server is not a compatible storage API; never a tool result | n/a (process exits) |

**Reason to action table (`actionForPairing`).**

| Code | Reason | Action |
|---|---|---|
| `INVALID_REQUEST` | `MALFORMED_INPUT`, `PATH_OUTSIDE_ROOT`, `MESSAGE_BLANK`, `MESSAGE_TOO_LONG`, `MESSAGE_INVALID`, `DIRECTORY_NOT_EMPTY` | `FIX_INPUT` |
| `INVALID_REQUEST` | `PULL_REQUIRED` | `PULL` |
| `INVALID_REQUEST` | `INVALID_CONTENT`, `READ_ONLY_PATH`, `IGNORED_CONFLICT` | `EDIT_FILES` |
| `CONTENT_CONFLICT` | `MERGE_CONFLICT`, `UNRESOLVED_MARKERS` | `EDIT_FILES` |
| `REMOTE_BUSY` | `RETRIES_EXHAUSTED` | `RETRY` |
| `STORAGE_FAILURE` | `MANIFEST_READ`, `PACK_DOWNLOAD`, `PACK_UPLOAD`, `MANIFEST_WRITE`, `LOCAL_STATE`, `INTERNAL` | `RETRY` |
| `STORAGE_FAILURE` | `PUBLICATION_UNPROVEN` | `PULL` |
| `STORAGE_FAILURE` | `RATE_LIMITED` | `RETRY` |
| `STORAGE_FAILURE` | `STORAGE_FULL`, `REQUEST_LIMIT`, `ACCESS_DENIED`, `OBJECT_TOO_LARGE`, `UPGRADE_REQUIRED` | `OPERATOR` |
| `STORAGE_INTEGRITY` | `MANIFEST_INVALID`, `PACK_INVALID`, `ENVELOPE_INVALID`, `HISTORY_INVALID`, `ENGINE_FAILED` | `OPERATOR` |
| `RECOVERY_FAILURE` | `LOCAL_MUTATION_FAILED` | `PULL` if `Recovery.Resynchronized`, else `RETRY` |
| `RECOVERY_FAILURE` | `RATE_LIMITED` | `RETRY` (the store refused the resynchronizing read) |
| `RECOVERY_FAILURE` | `STORAGE_FULL`, `REQUEST_LIMIT`, `ACCESS_DENIED`, `OBJECT_TOO_LARGE`, `UPGRADE_REQUIRED` | `OPERATOR` (the store refused the resynchronizing read) |
| `STORAGE_FAILURE` | `KEY_REQUIRED`, `KEY_REJECTED`, `KEY_MATERIAL_INVALID` | `OPERATOR` (no retry changes a missing, rejected or unusable secret) |
| `STORAGE_FAILURE` | `SIGN_IN_REQUIRED` | `RETRY` (a `serve` without a credential waits for the person to approve its sign-in, [login.md](./login.md)) |
| `STORAGE_FAILURE` | `SETUP_REQUIRED` | `OPERATOR` (that `serve` cannot sign in, or its login reaches no space it can use) |
| `INVALID_REQUEST` | `DOOR_LIMIT`, `ENCRYPTION_ALREADY_ENABLED`, `ENCRYPTION_NOT_ENABLED` | `FIX_INPUT` |

An unmapped pairing is a programming error: `actionFor` returns `RETRY` plus `errUnknownActionPairing`; the constructors discard that error, so tests must cover every pairing.

**File reasons.** `TEXT_CONFLICT` and `PATH_CONFLICT` (from `contentConflictFiles`: a conflict with content is text, else path), `UNRESOLVED_MARKERS`, `READ_ONLY`, `INVALID_CONTENT`, and `NOT_IN_NOTEBOOK` / `DIFFERS_FROM_NOTEBOOK` (from `guardFirstPull`). Each file carries one-based inclusive `ranges` (`git.MarkerRange`); the array is empty when the reason has no marker block (`READ_ONLY`, `INVALID_CONTENT`, `NOT_IN_NOTEBOOK`, `DIFFERS_FROM_NOTEBOOK`). File paths are relative to the notebook directory in slash form.

**Recovery report.** `RECOVERY_FAILURE` carries `RecoveryReport{Stage, RemoteAccepted ("yes"|"no"|"unknown"), Resynchronized}`, exposed as `ToolError.Recovery`. The call never returns `OK`. See [commit.md](./commit.md).

**Layer mapping.** Storage sentinels are classified by the notebook: `ErrNotFound` on `current` is generation 0, not an error; `ErrPreconditionFailed` on a manifest write is contention (merge and retry, then `REMOTE_BUSY`); `ErrTransport` on a manifest write is ambiguous and resolved by reading back (`PUBLICATION_UNPROVEN` when unprovable); `ErrIntegrity` becomes `STORAGE_INTEGRITY`. Workspace content errors before mutation (`ErrInvalidContent`, `ErrSymlink`, `ErrUnsupportedFile`, `ErrInvalidPath`, `ErrPathCollision`) become `INVALID_REQUEST`/`INVALID_CONTENT` naming the file, and both files of a case-folding collision (`mapLocalError`, `scanErrorFiles`); other workspace errors during an operation become `STORAGE_FAILURE`/`LOCAL_STATE`. That includes failing to take the operation lock at the start of a pull or commit (`holdWorkspace`), a lock wait ended by the request's cancellation or deadline among them: it is a retryable domain error, not a protocol error like a cancellation later in the call. Failures opening the workspace or notebook in `app.Service.notebookFor` (other than invalid-path/symlink), `app: open notebook: ...`, and `app: service is closed` reach `MapError` raw and become `STORAGE_FAILURE`/`INTERNAL`/`RETRY`. A one-shot command's path outside the workspace root reaches `mcp.MapError` directly as a `workspace` error and becomes `PATH_OUTSIDE_ROOT`, whose message names the root but never the rejected path (`invalidPathMessage`); the MCP tools take no path, so a tool call cannot cause it. A present `path` member of a tool call is `MALFORMED_INPUT` at the decoder, before any workspace work.

**Newer notebook.** `storage.DecodeManifest` answers a manifest whose `version` is above `storage.ManifestVersion` with `*UpgradeRequiredError` (`ErrUpgradeRequired`) before it reads any other field, and `manifestError` (`readRemote`, `lookupPublication`) reports it as `STORAGE_FAILURE`/`UPGRADE_REQUIRED`, action `OPERATOR`, not retryable, naming the format found and the fix (upgrade slivingdoc on this machine). The version-two encrypted wrapper is the same refusal for a reader that does not know it: `ClassifyCurrent` returns `*UpgradeRequiredError` before it reads the `envelope` field, and the decorator maps an envelope format this build does not support to the same sentinel. It is neither `STORAGE_INTEGRITY` (the notebook is intact) nor retryable, and nothing local or remote changes: the read fails before any pack is touched and no write is attempted. A version below 1 or a non-number stays `STORAGE_INTEGRITY`/`MANIFEST_INVALID` ([compatibility.md](./compatibility.md)).

**Encryption refusals.** A process that cannot unlock an encrypted notebook does not reach the pack layer. `crypt.ErrKeyRejected` (no candidate opened a door) becomes `STORAGE_FAILURE`/`KEY_REJECTED`, a missing secret becomes `STORAGE_FAILURE`/`KEY_REQUIRED`, and unusable key material or a malformed record becomes `STORAGE_FAILURE`/`KEY_MATERIAL_INVALID`; all three are permanent refusals (`mcp.permanentRefusal`), action `OPERATOR`. An envelope that fails validation inside the decorator is `STORAGE_INTEGRITY`/`ENVELOPE_INVALID`, while an envelope of a newer format is `STORAGE_FAILURE`/`UPGRADE_REQUIRED`. The `encrypt` commands add `INVALID_REQUEST`/`FIX_INPUT` refusals: `DOOR_LIMIT` (a door list outside the supported bounds, including removing the last door), `ENCRYPTION_ALREADY_ENABLED` (init on an encrypted notebook) and `ENCRYPTION_NOT_ENABLED` (a door command on a plaintext notebook). Key-record and envfile failures name the setting, never a value or a path ([encryption.md](./encryption.md)). A record that exists and cannot be used refuses startup with the same `STORAGE_FAILURE`/`KEY_MATERIAL_INVALID` tokens, rendered by `app.RefusalLine` as one line, with its cause kept for the log ([cli.md](./cli.md)).

**Store refusals.** The account-level sentinels (raised by the hosted adapter, [hosted-mode.md](./hosted-mode.md), and, for `ErrAccessDenied`, by the S3 adapter, [s3store.md](./s3store.md)) are classified inside `storageFailure`: when `storeRefusal` recognizes the cause (`ErrQuotaExceeded` → `STORAGE_FULL`, `ErrRequestLimit` → `REQUEST_LIMIT`, `ErrRateLimited` → `RATE_LIMITED`, `ErrAccessDenied` → `ACCESS_DENIED`, `ErrTooLarge` → `OBJECT_TOO_LARGE`), its reason and fixed message replace the operation's own (`PACK_UPLOAD`, `MANIFEST_READ`, and so on), because the next step is about the account, not the operation. The fixed `ACCESS_DENIED` text (`storeRefusal`, `accessDeniedFix`) covers every cause the adapters map there (credentials missing, expired, revoked or read-only, not granted the space or bucket, a space or bucket that does not exist, an `--endpoint` that is not the storage API) and names both fixes: `SLIVINGDOC_TOKEN` or `slivingdoc login`, and `--space` for slivingdoc.dev; the AWS credentials, `--bucket` and `--endpoint` for S3. The notebook does not know which store is behind it or where a token came from, so this text covers both; only the startup refusal distinguishes them ([login.md](./login.md), [cli.md](./cli.md)). The service's own words follow `The storage says:`. A stored login's token refused by a streamed pack upload (`storage.ErrCredentialRenewed`: the token may have expired or been renewed while the upload ran, and the upload cannot be sent again) is not classified as a refusal: it keeps the operation's own retryable reason, `PACK_UPLOAD`, and `storageFailure` appends `credentialRenewedHint` (the token may have expired or been renewed; nothing was published, so retry) and the storage's own line (`storageSays`) instead of the `ACCESS_DENIED` text about `SLIVINGDOC_TOKEN`. The same 401 also stands for a revoked token: a minted token revoked alone is replaced by the retry's mint, and the retry succeeds; only a refusal the mint meets too (a revoked login key, a suspended account) fails the retry, with the mint's reason. A stored login's token that the site will not re-mint during a run surfaces through the same reasons (`mintError`): a revoked or expired key, a space no longer granted or suspended are `ACCESS_DENIED`, a busy site is `RATE_LIMITED`. When the cause is a `*storage.Refusal` with a non-empty `Message`, the server's sanitized one-line text is appended after `. The storage says: `; that text is untrusted server output and still passes through `Redact`. Only these refusals and a streamed upload's `ErrCredentialRenewed` (below) carry server text into a result. `recoveryFailure` applies the same classification (`storeRefusal` for the reason, `storageSays` for the server's line) to the failure of a recovery's resynchronizing read: the code stays `RECOVERY_FAILURE`, which keeps the rule that a failure after local mutation began is never reported as anything else, while the reason and action are the refusal's. The message is not `storeRefusal`'s, whose "nothing was published" is false after an accepted CAS and unknown at entry: it is `unexpected failure after local mutation started; recovery could not resynchronize the notebook directory: ` followed by the reason's text from `recoveryRefusalMessages`, which names the fix without any publication claim (every entry but `OBJECT_TOO_LARGE`, which asks an operator to check the storage, ends in "then pull"), and the same `The storage says:` line. `actionFor` gives a `RECOVERY_FAILURE` with a refusal reason (`isRefusalReason`) the `STORAGE_FAILURE` pairing's action.

**Strict JSON.** `strictjson` rejects malformed JSON, duplicate names, explicit `null`, numbers that are not unquoted `uint64`, and trailing data. In tool arguments this becomes `INVALID_REQUEST`/`MALFORMED_INPUT`; an absent or `null` `arguments` member is not a failure but the empty object (`parseArguments`). In the manifest (`storage.DecodeManifest`) it becomes `ErrIntegrity`, so `STORAGE_INTEGRITY`/`MANIFEST_INVALID`. The workspace private-state record uses the same parser.

**Engine detail.** `ToolError.Detail` is set only for `ENGINE_FAILED` with a cause that `safeEngineDetail` recognizes: `git.UnsupportedModeError` (names the entry, not a path), `ErrNoNewObjects`, `ErrObjectMissing`, `ErrEmptyPack`, `ErrHeadRequired`. Any other cause yields no detail; the raw cause is logged against `diagnosticId`. This is an allowlist on purpose: sanitizing free-form libgit2 text is not sound.

**Redaction.** `Redact` removes hosted API tokens (`sld_...`, first, so no later pattern cuts a token short), pack keys, probe keys, 40-hex Git IDs, 64-hex derived keys, `AKIA...` access key IDs, and URL user information, then trims. It runs on every notebook message, decode message, the config, probe and hosted-check startup diagnostics, and the hosted store-construction error; engine-open and S3 store-construction errors are not redacted. `redactValues` adds absolute-path removal and is for log `cause` fields only. Caller-facing text must never contain a credential, S3 key, private path, Git ID, or Git vocabulary.

**Fallback.** Any non-domain, non-cancellation error maps to retryable `STORAGE_FAILURE`/`INTERNAL` with a fixed message, so an unexpected internal error never leaks text.

**CLI exit codes.** The process exit code comes from `cli.Run`, which returns `router.run`'s code (`internal/cli/route.go`): 0 on success and for help, exactly 1 for everything else, including any `Setup` or `Run` error. A `space` refusal is plain CLI text outside this taxonomy: it carries no code, reason, or action token, because those belong to MCP results only. Its S3 refusals name the denied action, `s3:ListAllMyBuckets` or `s3:CreateBucket`, so an operator can fix the policy ([login.md](./login.md)).

**JSON error records.** In JSONL mode (`-json`) a failure is one `error` record on stderr with `type`, `schema_version`, `code`, `message` and `exit_code`, and the exit code is the same. Stdout stays empty except when the invocation names no command: the router then writes text mode's usage on stdout as a `help` record, so `slivingdoc -json` with no argument exits 1 with that `help` record on stdout and an empty stderr, while `slivingdoc -json <flags>` writes the `help` record on stdout beside its `INVALID_ARGUMENT` routing error record on stderr. Apart from that missing-command path, a command, flag-value or routing failure writes its one `error` record on stderr and nothing else, except that a `warning` record the router wrote earlier for the same invocation can precede it: a malformed `LOG_LEVEL` falls back to the default level silently for a successful `version` query and as an `INVALID_LOG_LEVEL` warning beside every other query's records, error records included (`LOG_LEVEL=not-a-level slivingdoc -json status --not-a-flag` writes the warning and then the `INVALID_ARGUMENT` error). The `code` is the router's: `COMMAND_FAILED` for a command refusal or a failure with no better class, `INVALID_ARGUMENT` for a flag value or a routing refusal, `UNSUPPORTED_OUTPUT` for a command outside the JSON allowlist, `UNKNOWN_COMMAND` and `COMMAND_UNAVAILABLE` for the two routing facts. The `message` is projected, never copied out of a cause, and `app.RefusalMessage` decides it: the authored line text mode writes for the same input — the `CODE · REASON` and message of a `*notebook.Error` that is the failure itself and carries no cause, the line of an `app.Refusal` a command declared with `app.Refuse`, a `Refuser` flag's own rule, or one of the router's fixed messages — and the fixed placeholder `command could not be completed` for everything else: any error that wraps or embeds a cause (a `%w` wrapper, a `*notebook.Error` with its own `Cause`, an SDK, network, I/O or cancellation failure), an unclassified error, and a refusal line that carries a newline, an ANSI escape or another control character. A flag-value refusal names the flag's rule (`page must be at least 1`, `page-size must be at least 1`) and never the parser's text, which echoes the rejected value and the `run '<command> -h'` hint. Text mode is unchanged by all of this: it still prints `error: <line>` and the full operation report ([cli.md](./cli.md), JSON queries).

| Situation | Exit | Output |
|---|---|---|
| success, `version` | 0 | stdout |
| `-h` before the first positional | 0 | the command's help text on stdout |
| `help`, `-h` or `--help` with no command | 0 | usage on stdout |
| domain error from `pull`/`commit` | 1 | full report on stdout; `error: <CODE>` on stderr |
| non-domain error from `pull`/`commit` (cancellation) | 1 | `error: <err>` on stderr |
| `Setup` refusal (argument, config, engine, store, probe or hosted check) | 1 | one stderr line `error: <diagnostic>` (config, probe and hosted parts redacted), empty stdout |
| flag parse error before the first positional | 1 | one stderr line `error: <command>: <flag error>; run 'slivingdoc <command> -h' for its flags` |
| missing or unknown command | 1 | usage on stdout (the home screen on a terminal, for a missing command); an unknown command also prints `error: "<name>" is not a slivingdoc command` on stderr |
| `serve` shutdown deadline expired | 1 | `error: app: shutdown deadline expired` |
| `serve` client EOF or clean signal shutdown | 0 | none |
| a failure in `-json` mode (any row above other than an invocation that names no command, as one `error` record on stderr) | 1 | stdout empty; the record carries the authored refusal line or the placeholder, and a `warning` record may precede it on stderr |
| `-json` with no command named | 1 | text mode's usage as a `help` record on stdout; `-json` alone writes only that `help` record, and a flag before the missing command adds its `INVALID_ARGUMENT` `error` record on stderr |
| a JSON query that succeeds or finds a degraded backend (`-json` `status`, `log`, `version`, `space`) | 0 | the result record on stdout; warnings, if any, on stderr |

## Gotchas

- `notebook.ReasonMalformedInput` and `ReasonPathOutsideRoot` exist in the table, but the MCP layer raises those two with its own constants in `mcp/errors.go`; keep the spellings identical.
- `retryable` is decided in `mcp.retryable` by code, and for `STORAGE_FAILURE` and `RECOVERY_FAILURE` also by reason (`permanentRefusal`); adding a code, or a refusal reason a retry cannot fix, means updating it. The CLI report's `retryable:` line comes from the same function.
- The `mcpReqID` is the `diagnosticId`; the CLI report has no diagnostic ID.
- `notebook.Error.Error()` includes the cause text; never render it to a caller. Use `MapError`.
- The JSON record's `message` is not `MapError`'s text: it is the authored one-line refusal (`app.RefusalMessage`), so a `space` refusal that names a fix reaches the record whole, while any failure that wraps a cause, or is a `*notebook.Error` carrying its own `Cause`, keeps the placeholder. Adding a new refusal means declaring it with `app.Refuse` (or a `Refuser` flag's `Refusal`), never formatting a cause into the line a caller is meant to read.
- A backend error must wrap `ErrNotFound`, `ErrPreconditionFailed`, `ErrTransport`, `ErrIntegrity`, or one of the refusal sentinels (`ErrIncompatible` is startup-only), or the notebook treats it as an opaque failure.
- `storageFailure` replaces the reason for a store refusal, so code that tests a `STORAGE_FAILURE` reason never sees the operation's reason for such a cause. A fact about the operation that must survive the replacement goes into the cause chain as a sentinel instead: `publish` wraps a refused manifest write in `errManifestRefused`, which `discardCompaction` tests.

## Related

- [product-contract.md](./product-contract.md): the caller-facing contract these tokens belong to.
- [guarantees.md](./guarantees.md): recovery and `RECOVERY_FAILURE` semantics.
- [mcp-server.md](./mcp-server.md): the envelopes.
- [storage.md](./storage.md), [s3store.md](./s3store.md), [hosted-mode.md](./hosted-mode.md): where storage sentinels originate.
- [commit.md](./commit.md), [pull.md](./pull.md), [conflicts.md](./conflicts.md): the notebook paths that raise each code.
- [security.md](./security.md): redaction as a security property.
- [encryption.md](./encryption.md): the encryption errors and their reasons.
- [AGENTS.md, Conventions](../AGENTS.md#conventions): the stable-API rule.
