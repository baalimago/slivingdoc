package cli

// The JSONL query surface seen by a process: status, log, version and a space
// listing as one record per line, a refusal as one error record whose message
// is the line text mode writes, a degraded backend as one warning record, and
// a page that never opens the picker (README J1, J2, J4, J5, J8).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/baalimago/slivingdoc/internal/integrationtest/itest"
)

// jsonRecords parses every non-empty line of a captured stream as one JSON
// object, which is the whole framing rule: no escape, no carriage return and
// no text line survives it.
func jsonRecords(t *testing.T, stream, name string) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.SplitSeq(stream, "\n") {
		if line == "" {
			continue
		}
		if strings.ContainsAny(line, "\x1b\r") {
			t.Fatalf("%s line %q carries an escape or a carriage return", name, line)
		}
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("%s line %q is not one JSON object: %v", name, line, err)
		}
		if version, ok := record["schema_version"].(float64); !ok || version != 1 {
			t.Fatalf("%s line %q does not name schema_version 1", name, line)
		}
		records = append(records, record)
	}
	return records
}

// onlyJSONRecord returns the one record of a type, proving the stream carries
// exactly one result and no second record of the same kind.
func onlyJSONRecord(t *testing.T, records []map[string]any, recordType, stream string) map[string]any {
	t.Helper()
	var found []map[string]any
	for _, record := range records {
		if record["type"] == recordType {
			found = append(found, record)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s carries %d %s records, want exactly one: %v", stream, len(found), recordType, records)
	}
	return found[0]
}

// jsonGroups reads the space.list record's groups as plain objects.
func jsonGroups(t *testing.T, record map[string]any) []map[string]any {
	t.Helper()
	raw, ok := record["groups"].([]any)
	if !ok {
		t.Fatalf("space.list groups = %v, want an array", record["groups"])
	}
	groups := make([]map[string]any, 0, len(raw))
	for _, group := range raw {
		object, ok := group.(map[string]any)
		if !ok {
			t.Fatalf("space.list group = %v, want an object", group)
		}
		groups = append(groups, object)
	}
	if len(groups) == 0 {
		t.Fatal("space.list carries no group at all")
	}
	return groups
}

// jsonRows reads one group's rows as plain objects, in the order the record
// wrote them.
func jsonRows(t *testing.T, group map[string]any) []map[string]any {
	t.Helper()
	raw, ok := group["rows"].([]any)
	if !ok {
		t.Fatalf("rows = %v, want an array", group["rows"])
	}
	rows := make([]map[string]any, 0, len(raw))
	for _, row := range raw {
		object, ok := row.(map[string]any)
		if !ok {
			t.Fatalf("row = %v, want an object", row)
		}
		rows = append(rows, object)
	}
	return rows
}

// jsonRowNames reads one group's row names in the order the record wrote them.
func jsonRowNames(t *testing.T, group map[string]any) []string {
	t.Helper()
	rows := jsonRows(t, group)
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		name, ok := row["name"].(string)
		if !ok {
			t.Fatalf("row = %v, want a name", row)
		}
		names = append(names, name)
	}
	return names
}

// TestJSONQueryScenarios proves the whole documented query surface through
// one-shot processes: every supported query writes JSONL and nothing else,
// text mode keeps its own output, each failure carries the authored line or
// the placeholder, and pagination is one deterministic window over the same
// order (DocumentJSONContract.1, DocumentJSONContract.2).
func TestJSONQueryScenarios(t *testing.T) {
	t.Parallel()

	t.Run("status and log are one result record each", func(t *testing.T) {
		t.Parallel()
		env, root, _ := RealCLIEnv(t, "integrationtest-json-query")
		notes := filepath.Join(root, "notes")
		RunCLIOK(t, "real", env, nil, "pull", notes)
		WriteCLIFile(t, filepath.Join(notes, "a.md"), "one\ntwo\n")
		RunCLIOK(t, "real", env, nil, "commit", notes, "-m", "first notes")
		WriteCLIFile(t, filepath.Join(notes, "a.md"), "one\nthree\nfour\n")

		code, stdout, stderr := RunCLI(t, "real", env, "-json", "status", notes)
		if code != 0 || stderr != "" {
			t.Fatalf("-json status = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		status := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "status", "stdout")
		if status["path"] != notes || status["generation"] != float64(1) {
			t.Fatalf("status record = %v, want path %q at generation 1", status, notes)
		}
		changes, ok := status["changes"].([]any)
		if !ok || len(changes) != 1 {
			t.Fatalf("status changes = %v, want one change", status["changes"])
		}
		change, _ := changes[0].(map[string]any)
		if change["path"] != "a.md" || change["kind"] != "modified" || change["insertions"] != float64(2) || change["deletions"] != float64(1) {
			t.Fatalf("status change = %v, want the modified a.md with +2 -1", change)
		}

		// The same input without -json keeps the plain report: text mode is
		// the compatibility path (J7).
		code, textOut, _ := RunCLI(t, "real", env, "status", notes)
		if code != 0 {
			t.Fatalf("status = exit %d, want 0", code)
		}
		if !strings.HasPrefix(textOut, notes+"  ") || !strings.Contains(textOut, "\ngeneration 1\n") || !strings.Contains(textOut, "  modified  a.md  +2 -1\n") {
			t.Fatalf("status = %q, want the plain report", textOut)
		}
		if strings.Contains(textOut, "schema_version") {
			t.Fatalf("text status = %q, want no record", textOut)
		}

		code, stdout, stderr = RunCLI(t, "real", env, "-json", "log", notes)
		if code != 0 || stderr != "" {
			t.Fatalf("-json log = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		logRecord := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "log", "stdout")
		entries, ok := logRecord["entries"].([]any)
		if !ok || len(entries) != 1 {
			t.Fatalf("log entries = %v, want the one publication", logRecord["entries"])
		}
		entry, _ := entries[0].(map[string]any)
		if entry["message"] != "first notes" || logRecord["has_more"] != false ||
			entry["author"] != "slivingdoc" || !strings.HasSuffix(fmt.Sprint(entry["created"]), "Z") ||
			entry["files_changed"] != float64(1) || entry["insertions"] != float64(2) || entry["deletions"] != float64(0) {
			t.Fatalf("log record = %v, want the newest publication and has_more false", logRecord)
		}
	})

	t.Run("version and help are records too", func(t *testing.T) {
		t.Parallel()
		env, _ := CliRoots(t)
		code, stdout, stderr := RunCLI(t, "fake", env, "-json", "version")
		if code != 0 || stderr != "" {
			t.Fatalf("-json version = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		version := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "version", "stdout")
		_, textVersion, _ := RunCLI(t, "fake", env, "version")
		if want := strings.TrimPrefix(strings.TrimSpace(textVersion), "slivingdoc "); version["version"] != want {
			t.Fatalf("version record = %v, want the version text mode prints (%q)", version, want)
		}

		// A malformed LOG_LEVEL is no diagnostic of a version success: the
		// record is the whole output, whatever spelling asked for it, while
		// text mode keeps the warning it always wrote (R9-02).
		badLevel := append(append([]string{}, env...), "LOG_LEVEL=not-a-level")
		for _, args := range [][]string{{"-json", "version"}, {"-json", "v"}, {"-json", "--version"}} {
			code, stdout, stderr := RunCLI(t, "fake", badLevel, args...)
			if code != 0 || stderr != "" {
				t.Fatalf("%v with a malformed LOG_LEVEL = exit %d, stderr %q; want no diagnostic", args, code, stderr)
			}
			if record := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "version", "stdout"); record["version"] != version["version"] {
				t.Fatalf("%v record = %v, want the version record", args, record)
			}
		}
		code, stdout, stderr = RunCLI(t, "fake", badLevel, "version")
		if code != 0 || !strings.HasPrefix(stdout, "slivingdoc ") || !strings.Contains(stderr, "falling back to the default log level") {
			t.Fatalf("text version with a malformed LOG_LEVEL = exit %d, stdout %q, stderr %q; want the text line and the unchanged warning", code, stdout, stderr)
		}

		// The silence is scoped to a version success: a version query the
		// router refuses before the presenter keeps the warning, ahead of its
		// error record (R10-01).
		for _, args := range [][]string{{"-json", "version", "--not-a-flag"}, {"-json", "v", "--not-a-flag"}} {
			code, stdout, stderr := RunCLI(t, "fake", badLevel, args...)
			if code != 1 || stdout != "" {
				t.Fatalf("%v with a malformed LOG_LEVEL = exit %d, stdout %q; want the one error record on stderr", args, code, stdout)
			}
			if errRecords := jsonRecords(t, stderr, "stderr"); len(errRecords) != 2 ||
				errRecords[0]["type"] != "warning" || errRecords[0]["code"] != "INVALID_LOG_LEVEL" ||
				errRecords[1]["type"] != "error" || errRecords[1]["code"] != "INVALID_ARGUMENT" {
				t.Fatalf("%v stderr = %q, want the INVALID_LOG_LEVEL warning then the INVALID_ARGUMENT error record", args, stderr)
			}
		}

		// The help of a JSON mode is a record as well, and it publishes the
		// same command matrix the docs do (J3).
		code, stdout, stderr = RunCLI(t, "fake", env, "-json", "-h")
		if code != 0 || stderr != "" {
			t.Fatalf("-json -h = exit %d, stderr %q", code, stderr)
		}
		help, ok := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "help", "stdout")["message"].(string)
		if !ok {
			t.Fatal("the help record carries no message")
		}
		for _, want := range []string{"-json", "space.list", "refuse -json"} {
			if !strings.Contains(help, want) {
				t.Fatalf("the help record does not name %q: %q", want, help)
			}
		}
	})

	t.Run("a space listing is paged without a picker", func(t *testing.T) {
		t.Parallel()
		g, _, env, _ := RememberedEnv(t)
		header := "HOSTED  " + g.URL() + "  " + LoginAccount + "\n"

		code, stdout, stderr := RunCLI(t, "real", env, "-json", "space")
		if code != 0 || stderr != "" {
			t.Fatalf("-json space = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		list := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "space.list", "stdout")
		if list["page"] != float64(1) || list["page_size"] != float64(50) || list["total"] != float64(2) || list["has_next"] != false {
			t.Fatalf("space.list = %v, want page 1 of 50 rows, total 2, no next page", list)
		}
		groups := jsonGroups(t, list)
		if len(groups) != 1 {
			t.Fatalf("space.list groups = %v, want the one stored login", groups)
		}
		if groups[0]["kind"] != "hosted" || groups[0]["endpoint"] != g.URL() || groups[0]["account"] != LoginAccount || groups[0]["default"] != HostedSpace {
			t.Fatalf("group = %v, want the hosted identity with its default", groups[0])
		}
		names := jsonRowNames(t, groups[0])
		if len(names) != 2 || names[0] != SecondSpace || names[1] != HostedSpace {
			t.Fatalf("rows = %v, want the two spaces ordered by name", names)
		}

		// One row per page walks the same order, and a page past the end
		// keeps every group with an empty rows array (J5).
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "space", "--page", "1", "--page-size", "1")
		if code != 0 || stderr != "" {
			t.Fatalf("-json space --page 1 --page-size 1 = exit %d, stderr %q", code, stderr)
		}
		page := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "space.list", "stdout")
		if got := jsonRowNames(t, jsonGroups(t, page)[0]); len(got) != 1 || got[0] != SecondSpace || page["has_next"] != true {
			t.Fatalf("first page = %v rows %v, want the first target and another page", page, got)
		}
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "space", "--page", "2", "--page-size", "1")
		if code != 0 || stderr != "" {
			t.Fatalf("-json space --page 2 --page-size 1 = exit %d, stderr %q", code, stderr)
		}
		page = onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "space.list", "stdout")
		rows := jsonRows(t, jsonGroups(t, page)[0])
		if len(rows) != 1 || rows[0]["name"] != HostedSpace || rows[0]["default"] != true || page["has_next"] != false {
			t.Fatalf("second page = %v, want the default target and no next page", page)
		}
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "space", "--page", "3", "--page-size", "1")
		if code != 0 || stderr != "" {
			t.Fatalf("-json space --page 3 --page-size 1 = exit %d, stderr %q; a page past the end succeeds", code, stderr)
		}
		page = onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "space.list", "stdout")
		if got := jsonRowNames(t, jsonGroups(t, page)[0]); len(got) != 0 || page["total"] != float64(2) || page["has_next"] != false {
			t.Fatalf("page past the end = %v rows %v, want no rows, the unchanged total and no next page", page, got)
		}

		// The plain listing of the same state is unchanged (J7).
		RunCLIExact(t, "real", env, header+
			"  "+SecondSpace+"  write  "+LoginAccount+"\n"+
			"* "+HostedSpace+"  write  "+LoginAccount+"\n", "space")
	})

	t.Run("refusals carry the authored line", func(t *testing.T) {
		t.Parallel()
		env, _ := CliRoots(t)

		// A declared refusal is the very line text mode writes.
		code, textOut, textErr := RunCLI(t, "real", env, "space", "--storage", "hosted")
		if code != 1 || strings.TrimSpace(textOut) != "" || !strings.HasPrefix(textErr, "error: space:") {
			t.Fatalf("space --storage hosted = exit %d, stdout %q, stderr %q; want the plain refusal", code, textOut, textErr)
		}
		code, stdout, stderr := RunCLI(t, "real", env, "-json", "space", "--storage", "hosted")
		if code != 1 || stdout != "" {
			t.Fatalf("-json space --storage hosted = exit %d, stdout %q; want a refusal with no result", code, stdout)
		}
		record := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
		if want := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(textErr), "error: ")); record["message"] != want {
			t.Fatalf("error record = %v, want the authored line %q", record, want)
		}
		if record["code"] != "COMMAND_FAILED" || record["exit_code"] != float64(1) {
			t.Fatalf("error record = %v, want COMMAND_FAILED and exit_code 1", record)
		}

		// A flag refusal names the flag's own rule, never the rejected value
		// or the parser's `-h` hint.
		for _, row := range []struct{ flag, rule string }{
			{flag: "page", rule: "page must be at least 1"},
			{flag: "page-size", rule: "page-size must be at least 1"},
		} {
			code, stdout, stderr := RunCLI(t, "real", env, "-json", "space", "--"+row.flag, "0")
			if code != 1 || stdout != "" {
				t.Fatalf("-json space --%s 0 = exit %d, stdout %q; want a refusal", row.flag, code, stdout)
			}
			record := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
			if record["code"] != "INVALID_ARGUMENT" || record["message"] != row.rule {
				t.Fatalf("--%s record = %v, want INVALID_ARGUMENT %q", row.flag, record, row.rule)
			}
			for _, forbidden := range []string{"invalid value", "-h'", `flag -`} {
				if strings.Contains(stderr, forbidden) {
					t.Fatalf("--%s stderr = %q, want no %q", row.flag, stderr, forbidden)
				}
			}
		}

		// A failure that carries a cause keeps the placeholder and copies
		// nothing of the cause.
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "space", "--storage", "bogus")
		if code != 1 || stdout != "" {
			t.Fatalf("-json space --storage bogus = exit %d, stdout %q; want a refusal", code, stdout)
		}
		record = onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
		if record["code"] != "COMMAND_FAILED" || record["message"] != "command could not be completed" {
			t.Fatalf("cause-carrying record = %v, want the placeholder", record)
		}
		if strings.Contains(stderr, "bogus") {
			t.Fatalf("stderr = %q, want no rejected value in the record", stderr)
		}

		// Every command outside the JSON allowlist refuses before setup, and
		// a positional space selection is not a query (J3, J4).
		for _, args := range [][]string{
			{"-json", "serve"},
			{"-json", "login"},
			{"-json", "logout"},
			{"-json", "encrypt"},
			{"-json", "space", "notes"},
			{"-json", "space", "new", "notes"},
		} {
			code, stdout, stderr := RunCLI(t, "fake", env, args...)
			if code != 1 || stdout != "" {
				t.Fatalf("%v = exit %d, stdout %q; want a refusal with no result", args, code, stdout)
			}
			record := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
			if record["code"] != "UNSUPPORTED_OUTPUT" || record["message"] != "-json is supported for query commands and pull or commit" {
				t.Fatalf("%v record = %v, want the documented UNSUPPORTED_OUTPUT record", args, record)
			}
		}
	})

	t.Run("a cause-carrying domain failure keeps the placeholder", func(t *testing.T) {
		t.Parallel()
		env, root, _ := RealCLIEnv(t, "integrationtest-json-invalid-content")
		notes := filepath.Join(root, "notes")
		RunCLIOK(t, "real", env, nil, "pull", notes)
		// A NUL byte is content the notebook contract refuses; the notebook
		// attaches the scan failure as the domain error's cause, so no
		// authored line may reach the record (J8, R9-01).
		WriteCLIFile(t, filepath.Join(notes, "binary.dat"), "a\x00b")

		code, stdout, stderr := RunCLI(t, "real", env, "-json", "status", notes)
		if code != 1 || stdout != "" {
			t.Fatalf("-json status with invalid content = exit %d, stdout %q; want one error record and no result", code, stdout)
		}
		record := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
		if record["code"] != "COMMAND_FAILED" || record["message"] != "command could not be completed" {
			t.Fatalf("error record = %v, want COMMAND_FAILED with the placeholder", record)
		}
		for _, forbidden := range []string{"binary.dat", "INVALID_CONTENT", "INVALID_REQUEST", "invalid content"} {
			if strings.Contains(stderr, forbidden) {
				t.Fatalf("stderr = %q, want no %q", stderr, forbidden)
			}
		}

		// Text mode keeps its full report of the same failure (J7).
		code, textOut, textErr := RunCLI(t, "real", env, "status", notes)
		if code != 1 || !strings.Contains(textOut, "INVALID_CONTENT") || !strings.Contains(textOut, "binary.dat") {
			t.Fatalf("text status = exit %d, stdout %q, stderr %q; want the unchanged domain report", code, textOut, textErr)
		}
	})

	t.Run("a degraded login is one warning beside the record", func(t *testing.T) {
		t.Parallel()
		g, site, env, _ := LoginEnv(t)
		Approve(site, g, LoginKey, "write", LoginExpiry)
		RunLogin(t, env, site, LoggedIn(g, "read and write", WithDefault), "--no-browser")
		// The site no longer knows the stored login, so the group degrades:
		// the command still succeeds and says why in one warning record.
		site.Revoke(LoginKey)
		code, stdout, stderr := RunCLI(t, "real", env, "-json", "space")
		if code != 0 {
			t.Fatalf("-json space with a revoked login = exit %d, want 0; stderr: %s", code, stderr)
		}
		list := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "space.list", "stdout")
		groups := jsonGroups(t, list)
		if len(groups) != 1 || groups[0]["kind"] != "hosted" || groups[0]["endpoint"] != g.URL() || groups[0]["default"] != HostedSpace {
			t.Fatalf("space.list groups = %v, want the degraded login with its default", groups)
		}
		rows := jsonRows(t, groups[0])
		if len(rows) != 1 || rows[0]["name"] != HostedSpace || rows[0]["reachable"] != false || rows[0]["default"] != true {
			t.Fatalf("rows = %v, want the unreachable default kept visible", rows)
		}
		warning := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "warning", "stderr")
		if warning["code"] != "LISTING_INCOMPLETE" {
			t.Fatalf("warning = %v, want LISTING_INCOMPLETE", warning)
		}
	})

	t.Run("pull and commit are records of their operation", func(t *testing.T) {
		t.Parallel()
		env, root, _ := RealCLIEnv(t, "integrationtest-json-operation")
		notes := filepath.Join(root, "notes")

		// The first pull of an empty publication is a record like any query,
		// and it carries the fields of the MCP success object (J1, J2).
		code, stdout, stderr := RunCLI(t, "real", env, "-json", "pull", notes)
		if code != 0 || stderr != "" {
			t.Fatalf("-json pull = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		pull := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "pull", "stdout")
		if pull["code"] != "OK" || pull["path"] != notes || pull["generation"] != float64(0) || pull["materialized"] != false {
			t.Fatalf("pull record = %v, want OK at generation 0 with nothing materialized", pull)
		}
		if files, ok := pull["files"].([]any); !ok || len(files) != 0 {
			t.Fatalf("pull files = %v, want the empty array of a no-op", pull["files"])
		}

		WriteCLIFile(t, filepath.Join(notes, "a.md"), "one\ntwo\n")
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "commit", notes, "-m", "first notes")
		if code != 0 || stderr != "" {
			t.Fatalf("-json commit = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		commit := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "commit", "stdout")
		if commit["code"] != "OK" || commit["path"] != notes || commit["generation"] != float64(1) ||
			commit["filesChanged"] != float64(1) || commit["insertions"] != float64(2) || commit["deletions"] != float64(0) {
			t.Fatalf("commit record = %v, want OK at generation 1 with the one added file", commit)
		}
		files, ok := commit["files"].([]any)
		if !ok || len(files) != 1 {
			t.Fatalf("commit files = %v, want exactly the one changed file", commit["files"])
		}
		if file, _ := files[0].(map[string]any); file["path"] != "a.md" || file["insertions"] != float64(2) {
			t.Fatalf("commit file = %v, want the added a.md with two insertions", files[0])
		}

		// A settled pull is still one record and never a spinner line.
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "pull", notes)
		if code != 0 || stderr != "" {
			t.Fatalf("second -json pull = exit %d, stderr %q; want exit 0 and an empty stderr", code, stderr)
		}
		if again := onlyJSONRecord(t, jsonRecords(t, stdout, "stdout"), "pull", "stdout"); again["generation"] != float64(1) || again["filesChanged"] != float64(0) {
			t.Fatalf("second pull record = %v, want the settled state at generation 1", again)
		}

		// A conflict is the router's error record carrying the line text mode
		// writes, and it leaves stdout empty (J8).
		mirror := filepath.Join(root, "mirror")
		RunCLIOK(t, "real", env, nil, "pull", mirror)
		WriteCLIFile(t, filepath.Join(notes, "a.md"), "one\nthree\n")
		RunCLIOK(t, "real", env, nil, "commit", notes, "-m", "second notes")
		WriteCLIFile(t, filepath.Join(mirror, "a.md"), "one\nfour\n")
		code, stdout, stderr = RunCLI(t, "real", env, "-json", "pull", mirror)
		if code != 1 || stdout != "" {
			t.Fatalf("-json pull with a conflict = exit %d, stdout %q; want one error record and no result", code, stdout)
		}
		record := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
		if record["code"] != "COMMAND_FAILED" {
			t.Fatalf("conflict record = %v, want COMMAND_FAILED", record)
		}
		if message, _ := record["message"].(string); !strings.HasPrefix(message, "CONTENT_CONFLICT · ") {
			t.Fatalf("conflict message = %q, want the authored CONTENT_CONFLICT line", record["message"])
		}

		// A usage refusal authored with app.Refuse reaches the record as the
		// line text mode writes, so a plain command-line mistake stays
		// actionable instead of collapsing to the placeholder (J8).
		for _, row := range []struct {
			args []string
			want string
		}{
			{args: []string{"commit", notes}, want: "commit: a message is required: -m <message>"},
			{args: []string{"status", "a", "b"}, want: "status: at most one notebook path argument is accepted, got 2"},
		} {
			code, stdout, stderr := RunCLI(t, "real", env, append([]string{"-json"}, row.args...)...)
			if code != 1 || stdout != "" {
				t.Fatalf("-json %v = exit %d, stdout %q; want one error record and no result", row.args, code, stdout)
			}
			record := onlyJSONRecord(t, jsonRecords(t, stderr, "stderr"), "error", "stderr")
			if record["code"] != "COMMAND_FAILED" || record["message"] != row.want {
				t.Fatalf("-json %v record = %v, want COMMAND_FAILED %q", row.args, record, row.want)
			}
		}
	})
}
