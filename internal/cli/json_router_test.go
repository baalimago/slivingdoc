package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baalimago/go_away_boilerplate/pkg/cmd"
	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/git"
	"github.com/baalimago/slivingdoc/internal/git2"
	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/storage"
	"github.com/baalimago/slivingdoc/internal/storage/fake"
)

type jsonFlagCommand struct{ fs *flag.FlagSet }

func (c jsonFlagCommand) Setup(context.Context) error { return nil }
func (c jsonFlagCommand) Run(context.Context) error   { return nil }
func (c jsonFlagCommand) Help() string                { return "help" }
func (c jsonFlagCommand) Describe() string            { return "test" }
func (c jsonFlagCommand) Flagset() *flag.FlagSet      { return c.fs }

type failingJSONCommand struct{ fs *flag.FlagSet }

func (c failingJSONCommand) Setup(context.Context) error { return nil }
func (c failingJSONCommand) Run(context.Context) error {
	return errors.New("secret cause must not escape")
}
func (c failingJSONCommand) Help() string           { return "help" }
func (c failingJSONCommand) Describe() string       { return "test" }
func (c failingJSONCommand) Flagset() *flag.FlagSet { return c.fs }

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type dispatchCommand struct {
	fs          *flag.FlagSet
	setupCalled bool
	runCalled   bool
}

func (c *dispatchCommand) Setup(context.Context) error { c.setupCalled = true; return nil }
func (c *dispatchCommand) Run(context.Context) error   { c.runCalled = true; return nil }
func (c *dispatchCommand) Help() string                { return "help" }
func (c *dispatchCommand) Describe() string            { return "test" }
func (c *dispatchCommand) Flagset() *flag.FlagSet      { return c.fs }

// observedCommand records the options cli.Run handed to command construction,
// so a test reads what the router passed instead of building the value itself.
type observedCommand struct {
	fs    *flag.FlagSet
	opts  app.ProcessOptions
	setup bool
	run   bool
}

func (c *observedCommand) Setup(context.Context) error { c.setup = true; return nil }
func (c *observedCommand) Run(context.Context) error   { c.run = true; return nil }
func (c *observedCommand) Help() string                { return "help" }
func (c *observedCommand) Describe() string            { return "test" }
func (c *observedCommand) Flagset() *flag.FlagSet      { return c.fs }

// TestJSONFlagForms proves Run.2: clai-compatible spellings are removed,
// boolean values select the mode, and value-taking flags and -- are retained.
func TestJSONFlagForms(t *testing.T) {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.String("value", "", "value-taking test flag")
	commands := map[string]cmd.Command{"status": jsonFlagCommand{fs}}
	for _, tc := range []struct {
		name string
		args []string
		mode OutputMode
		want []string
		bad  bool
	}{
		{name: "short before command", args: []string{"-json", "status"}, mode: OutputJSON, want: []string{"status"}},
		{name: "long after command", args: []string{"status", "--json"}, mode: OutputJSON, want: []string{"status"}},
		{name: "explicit true", args: []string{"--json=true", "status"}, mode: OutputJSON, want: []string{"status"}},
		{name: "explicit false", args: []string{"status", "-json=false"}, mode: OutputText, want: []string{"status"}},
		{name: "value flag owns following json token", args: []string{"-value", "-json", "status"}, mode: OutputText, want: []string{"-value", "-json", "status"}},
		{name: "terminator ends scan", args: []string{"status", "--", "-json"}, mode: OutputText, want: []string{"status", "--", "-json"}},
		{name: "invalid bool", args: []string{"-json=maybe", "status"}, mode: OutputJSON, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode, got, err := scanOutputMode(tc.args, commands)
			if (err != nil) != tc.bad {
				t.Fatalf("scan error = %v, want bad=%v", err, tc.bad)
			}
			if mode != tc.mode {
				t.Fatalf("mode = %v, want %v", mode, tc.mode)
			}
			if !tc.bad && strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
				t.Fatalf("args = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestJSONModeInitializesBeforeOutput proves Run.1 and Run.3: the selected
// mode is in force before logger construction, and a refusal is the only
// record even when the logging configuration is malformed.
func TestJSONModeInitializesBeforeOutput(t *testing.T) {
	code, stdout, stderr := route(t, []string{"LOG_LEVEL=not-a-level"}, "-json", "serve")
	if code != 1 || stdout != "" {
		t.Fatalf("Run = %d, stdout %q; want refusal before setup", code, stdout)
	}
	want := `{"type":"error","schema_version":1,"code":"UNSUPPORTED_OUTPUT","message":"-json is supported for query commands and pull or commit","exit_code":1}` + "\n"
	if stderr != want {
		t.Fatalf("stderr = %q, want %q", stderr, want)
	}
}

// TestJSONCommandMatrix proves Run.3 for protocol, mutating, interactive,
// and positional space commands: none reaches command setup.
func TestJSONCommandMatrix(t *testing.T) {
	for _, name := range []string{"serve", "login", "logout", "encrypt", "space notes", "space new notes"} {
		t.Run(strings.ReplaceAll(name, " ", "_"), func(t *testing.T) {
			args := append([]string{"-json"}, strings.Fields(name)...)
			code, stdout, stderr := route(t, nil, args...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, `"code":"UNSUPPORTED_OUTPUT"`) {
				t.Fatalf("Run = %d, stdout %q, stderr %q", code, stdout, stderr)
			}
		})
	}
	for _, name := range []string{"pull", "commit", "space", "status", "log", "version"} {
		command := &dispatchCommand{fs: flag.NewFlagSet(name, flag.ContinueOnError)}
		r := newRouter(map[string]cmd.Command{name: command}, app.ProcessOptions{Output: int(OutputJSON), Stdout: io.Discard, Stderr: io.Discard})
		r.mode = OutputJSON
		if !r.jsonCommandAllowed(name, nil) {
			t.Errorf("%s is not in JSON query allowlist", name)
		}
		if code := r.run(context.Background(), []string{"slivingdoc", name}); code != 0 || !command.setupCalled || !command.runCalled {
			t.Errorf("supported %s: exit %d, setup=%v, run=%v", name, code, command.setupCalled, command.runCalled)
		}
	}
}

// TestJSONSpaceListingFlagValues proves Run.3 for the documented paginated
// listing: a value-taking flag's value is a flag value, not a positional space
// selection, so `-json space --page 2` and `-json space --page-size 10` are
// not refused as `space <name>` while every real selection still is.
func TestJSONSpaceListingFlagValues(t *testing.T) {
	fs := flag.NewFlagSet("space", flag.ContinueOnError)
	fs.String("storage", "", "storage backend: auto, hosted, or s3")
	fs.Bool("path-style", false, "force S3 path-style addressing")
	r := newRouter(map[string]cmd.Command{"space": &dispatchCommand{fs: fs}}, app.ProcessOptions{Stdout: io.Discard, Stderr: io.Discard})
	r.mode = OutputJSON
	for _, tc := range []struct {
		name    string
		args    []string
		allowed bool
	}{
		{name: "bare listing", allowed: true},
		{name: "page", args: []string{"--page", "2"}, allowed: true},
		{name: "page size", args: []string{"--page-size", "10"}, allowed: true},
		{name: "page equals", args: []string{"--page=2"}, allowed: true},
		{name: "storage value", args: []string{"--storage", "s3"}, allowed: true},
		{name: "selection", args: []string{"notes"}, allowed: false},
		{name: "new", args: []string{"new", "notes"}, allowed: false},
		{name: "selection after bool flag", args: []string{"--path-style", "notes"}, allowed: false},
		{name: "selection after terminator", args: []string{"--", "notes"}, allowed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := r.jsonCommandAllowed("space", tc.args); got != tc.allowed {
				t.Fatalf("jsonCommandAllowed(space, %v) = %v, want %v", tc.args, got, tc.allowed)
			}
		})
	}
}

// TestJSONSpaceListingReachesCommand proves the same through the router: a
// paginated JSON listing is set up and run and never writes the
// UNSUPPORTED_OUTPUT refusal.
func TestJSONSpaceListingReachesCommand(t *testing.T) {
	fs := flag.NewFlagSet("space", flag.ContinueOnError)
	fs.Int("page", 1, "one-based page of the listing")
	fs.Int("page-size", 50, "rows per page")
	command := &dispatchCommand{fs: fs}
	var out, errOut strings.Builder
	r := newRouter(map[string]cmd.Command{"space": command}, app.ProcessOptions{Output: int(OutputJSON), Stdout: &out, Stderr: &errOut})
	r.mode = OutputJSON
	code := r.run(context.Background(), []string{"slivingdoc", "space", "--page", "2", "--page-size", "10"})
	if code != 0 || !command.setupCalled || !command.runCalled {
		t.Fatalf("paginated JSON listing: exit %d, setup %v, run %v; stderr %q", code, command.setupCalled, command.runCalled, errOut.String())
	}
	if strings.Contains(errOut.String(), "UNSUPPORTED_OUTPUT") {
		t.Fatalf("paginated JSON listing was refused: %q", errOut.String())
	}
}

// TestServeJSONRefusesBeforeSetup verifies that serve never starts MCP when
// JSONL is requested.
func TestServeJSONRefusesBeforeSetup(t *testing.T) {
	code, stdout, stderr := route(t, nil, "serve", "-json")
	if code != 1 || stdout != "" || !strings.Contains(stderr, `"code":"UNSUPPORTED_OUTPUT"`) {
		t.Fatalf("Run = %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// TestJSONSpacePageRuleIsTheRecordMessage proves SpaceList.1 and J8 through the
// real space command: a page or page size the flag refuses is one
// INVALID_ARGUMENT record naming the flag's own rule, before setup resolves a
// backend, and never the rejected value or the parser's `-h` hint. Text mode
// keeps the parser's line (J7).
func TestJSONSpacePageRuleIsTheRecordMessage(t *testing.T) {
	for _, tc := range []struct {
		flag  string
		value string
		// message is the flag's own rule; textReason is the parser's reason
		// for the same value, which text mode keeps (J7).
		message    string
		textReason string
	}{
		{flag: "--page", value: "0", message: "page must be at least 1", textReason: "must be at least 1"},
		{flag: "--page", value: "-1", message: "page must be at least 1", textReason: `invalid integer value "-1"`},
		{flag: "--page", value: "abc", message: "page must be at least 1", textReason: `invalid integer value "abc"`},
		{flag: "--page-size", value: "0", message: "page-size must be at least 1", textReason: "must be at least 1"},
	} {
		t.Run(tc.flag+" "+tc.value, func(t *testing.T) {
			code, stdout, stderr := route(t, nil, "-json", "space", tc.flag, tc.value)
			if code != 1 || stdout != "" {
				t.Fatalf("-json space %s %s: exit %d, stdout %q, stderr %q", tc.flag, tc.value, code, stdout, stderr)
			}
			record := decodeJSONRecord(t, stderr)
			if record["code"] != "INVALID_ARGUMENT" || record["message"] != tc.message {
				t.Fatalf("record = %v, want INVALID_ARGUMENT %q", record, tc.message)
			}
			for _, forbidden := range []string{"invalid value", "run 'slivingdoc", "-h", `"` + tc.value + `"`} {
				if strings.Contains(stderr, forbidden) {
					t.Fatalf("record %q carries %q, want only the flag's own rule", stderr, forbidden)
				}
			}
			// Text mode is unchanged: the same input keeps the parser's line.
			textCode, textOut, textErr := route(t, nil, "space", tc.flag, tc.value)
			want := "error: space: invalid value \"" + tc.value + "\" for flag -" +
				strings.TrimPrefix(tc.flag, "--") + ": " + tc.textReason + "; run 'slivingdoc space -h' for its flags\n"
			if textCode != 1 || textOut != "" || textErr != want {
				t.Fatalf("text run = %d, %q, %q; want the unchanged parser line %q", textCode, textOut, textErr, want)
			}
		})
	}
}

// decodeJSONRecord decodes the one record a JSON-mode stream carries.
func decodeJSONRecord(t *testing.T, stream string) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(stream)), &record); err != nil {
		t.Fatalf("stream %q is not one JSON record: %v", stream, err)
	}
	return record
}

// ruleFlag is a stub flag value that refuses every value the way the flag
// parser reports it, echoing the value and the hint text a record must never
// carry, and declares the rule it refused through app.Refuser (J8).
type ruleFlag struct{ rule error }

func (f *ruleFlag) String() string { return "" }

func (f *ruleFlag) Set(value string) error {
	return fmt.Errorf("invalid value %q for flag -page: must be at least 1", value)
}

func (f *ruleFlag) Refusal() error { return f.rule }

// TestJSONErrorMessagesKeepAuthoredRefusals proves Run.5 and J8: a refusal a
// command declared, a cause-free domain refusal, a flag's own rule and the log
// command's limit refusal each reach the record as the line text mode writes,
// on the code of the path that failed.
func TestJSONErrorMessagesKeepAuthoredRefusals(t *testing.T) {
	const declared = "space: --storage hosted needs a stored login; run 'slivingdoc login'"
	domain := &notebook.Error{
		Code:    notebook.CodeInvalidRequest,
		Reason:  notebook.ReasonMalformedInput,
		Message: "the notebook refused the request",
	}
	for _, tc := range []struct {
		name    string
		command cmd.Command
		mode    OutputMode
		args    []string
		code    string
		message string
	}{
		{
			name:    "declared command refusal",
			command: refusedJSONCommand{fs: flag.NewFlagSet("space", flag.ContinueOnError), err: app.Refuse(declared)},
			args:    []string{"slivingdoc", "space"},
			code:    "COMMAND_FAILED",
			message: declared,
		},
		{
			name:    "cause-free domain refusal",
			command: refusedJSONCommand{fs: flag.NewFlagSet("status", flag.ContinueOnError), err: domain},
			args:    []string{"slivingdoc", "status"},
			code:    "COMMAND_FAILED",
			message: app.RefusalLine(domain),
		},
		{
			name: "flag rule",
			command: jsonFlagCommand{fs: func() *flag.FlagSet {
				fs := flag.NewFlagSet("space", flag.ContinueOnError)
				fs.SetOutput(io.Discard)
				fs.Var(&ruleFlag{rule: app.Refuse("page must be at least 1")}, "page", "one-based page")
				return fs
			}()},
			args:    []string{"slivingdoc", "space", "--page", "0"},
			code:    "INVALID_ARGUMENT",
			message: "page must be at least 1",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut strings.Builder
			r := newRouter(map[string]cmd.Command{"space": tc.command, "status": tc.command}, app.ProcessOptions{Stdout: &out, Stderr: &errOut})
			r.mode = OutputJSON
			if code := r.run(context.Background(), tc.args); code != 1 {
				t.Fatalf("exit = %d, want 1; stderr %q", code, errOut.String())
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want no result after a refusal", out.String())
			}
			record := decodeJSONRecord(t, errOut.String())
			if record["type"] != "error" || record["code"] != tc.code || record["message"] != tc.message {
				t.Fatalf("record = %v, want a %s record whose message is %q", record, tc.code, tc.message)
			}
			if record["exit_code"] != float64(1) {
				t.Fatalf("record = %v, want exit 1", record)
			}
		})
	}

	// The log command declares its own limit refusal (J8): the record carries
	// the authored line, never the placeholder.
	code, stdout, stderr := route(t, nil, "-json", "log", "--limit", "0")
	if code != 1 || stdout != "" {
		t.Fatalf("-json log --limit 0: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	record := decodeJSONRecord(t, stderr)
	if record["code"] != "COMMAND_FAILED" || record["message"] != "log: --limit must be at least 1, got 0" {
		t.Fatalf("record = %v, want the declared limit refusal", record)
	}
}

// TestJSONErrorMessagesCollapseCauses proves Run.6 and J8: every failure that
// wraps or embeds a cause, every unclassified failure and every refusal whose
// line is not cause-free is one COMMAND_FAILED record with the placeholder,
// and no cause, credential, private path, ANSI escape or control character
// reaches either stream.
func TestJSONErrorMessagesCollapseCauses(t *testing.T) {
	const sentinel = "AKIA-SENTINEL-CREDENTIAL"
	const privatePath = "/home/ada/private/notes"
	causeFree := &notebook.Error{
		Code:    notebook.CodeInvalidRequest,
		Reason:  notebook.ReasonMalformedInput,
		Message: "the notebook refused the request",
	}
	withCause := &notebook.Error{
		Code:    notebook.CodeInvalidRequest,
		Reason:  notebook.ReasonInvalidContent,
		Message: "visible files violate the notebook contract",
		Cause:   errors.New("scan notes/binary.dat: " + privatePath + ": " + sentinel),
	}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{
			name: "wrapped cause",
			err:  fmt.Errorf("read %s: %w", privatePath, errors.New("the credential "+sentinel+" was refused")),
		},
		{name: "unclassified failure", err: errors.New("something unexpected happened")},
		{name: "wrapped refusal", err: fmt.Errorf("space: %w", app.Refuse("space: --storage hosted needs a stored login"))},
		{name: "refusal with a control character", err: app.Refuse("space: \x1b[31mhosted\x1b[0m login refused")},
		// A domain refusal keeps its authored line only as the failure itself
		// (R9-01): a cause it carries and any wrapper around it are the
		// placeholder's, because text mode prints their text too.
		{name: "domain refusal with a cause", err: withCause},
		{name: "wrapped domain refusal", err: fmt.Errorf("status: %w", causeFree)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut strings.Builder
			r := newRouter(map[string]cmd.Command{"status": refusedJSONCommand{fs: flag.NewFlagSet("status", flag.ContinueOnError), err: tc.err}}, app.ProcessOptions{Stdout: &out, Stderr: &errOut})
			r.mode = OutputJSON
			if code := r.run(context.Background(), []string{"slivingdoc", "status"}); code != 1 {
				t.Fatalf("exit = %d, want 1", code)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want no result after a failure", out.String())
			}
			record := decodeJSONRecord(t, errOut.String())
			if record["code"] != "COMMAND_FAILED" || record["message"] != "command could not be completed" {
				t.Fatalf("record = %v, want COMMAND_FAILED with the placeholder", record)
			}
			for stream, text := range map[string]string{"stdout": out.String(), "stderr": errOut.String()} {
				for _, leaked := range []string{sentinel, privatePath, "\x1b", "something unexpected"} {
					if strings.Contains(text, leaked) {
						t.Fatalf("%s = %q carries %q", stream, text, leaked)
					}
				}
			}
		})
	}
}

// TestJSONFlagRefusalKeepsAuthoredRule proves Run.5 and J8 at the flag parse:
// a flag that declared a rule names it, a flag that declared nothing keeps the
// router's own message, and neither record carries the rejected value, the
// parser's text or the `-h` hint.
func TestJSONFlagRefusalKeepsAuthoredRule(t *testing.T) {
	for _, tc := range []struct {
		name    string
		flag    *ruleFlag
		message string
	}{
		{name: "declared rule", flag: &ruleFlag{rule: app.Refuse("page must be at least 1")}, message: "page must be at least 1"},
		{name: "no declared rule", flag: &ruleFlag{}, message: "invalid command flags"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("space", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			fs.Var(tc.flag, "page", "one-based page")
			var out, errOut strings.Builder
			r := newRouter(map[string]cmd.Command{"space": jsonFlagCommand{fs: fs}}, app.ProcessOptions{Stdout: &out, Stderr: &errOut})
			r.mode = OutputJSON
			if code := r.run(context.Background(), []string{"slivingdoc", "space", "--page", "0"}); code != 1 {
				t.Fatalf("exit = %d, want 1", code)
			}
			record := decodeJSONRecord(t, errOut.String())
			if record["code"] != "INVALID_ARGUMENT" || record["message"] != tc.message {
				t.Fatalf("record = %v, want INVALID_ARGUMENT %q", record, tc.message)
			}
			for _, forbidden := range []string{`invalid value`, `"0"`, "run 'slivingdoc", "-h"} {
				if strings.Contains(errOut.String(), forbidden) {
					t.Fatalf("record %q carries %q, want only the record's own rule", errOut.String(), forbidden)
				}
			}
		})
	}
}

// TestJSONSpaceRefusalMessages proves SpaceList.6 and J8 through the real space
// command: the refusals that name a fix reach the record as the same line text
// mode writes, so a JSON caller learns why the listing failed.
func TestJSONSpaceRefusalMessages(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "absent")
	t.Setenv("AWS_CONFIG_FILE", absent)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", absent)
	for _, name := range []string{
		"AWS_PROFILE", "AWS_DEFAULT_PROFILE", "AWS_REGION", "AWS_DEFAULT_REGION",
		"AWS_ENDPOINT_URL", "AWS_ENDPOINT_URL_S3",
		"SLIVINGDOC_STORAGE", "SLIVINGDOC_ENDPOINT", "SLIVINGDOC_PREFIX", "SLIVINGDOC_PATH_STYLE",
	} {
		t.Setenv(name, "")
	}
	env := []string{"SLIVINGDOC_CONFIG_DIR=" + t.TempDir()}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "no stored login", args: []string{"space", "--storage", "hosted"}},
		{name: "unknown profile", args: []string{"space", "--storage", "s3", "--profile", "nope"}},
		{name: "no reachable backend", args: []string{"space"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := route(t, env, append([]string{"-json"}, tc.args...)...)
			if code != 1 || stdout != "" {
				t.Fatalf("-json %v: exit %d, stdout %q, stderr %q", tc.args, code, stdout, stderr)
			}
			record := decodeJSONRecord(t, stderr)
			if record["code"] != "COMMAND_FAILED" || record["message"] == "command could not be completed" {
				t.Fatalf("record = %v, want the authored refusal", record)
			}
			message, _ := record["message"].(string)
			// The record is the line text mode writes for the same input.
			textCode, textOut, textErr := route(t, env, tc.args...)
			if textCode != 1 || textOut != "" || textErr != "error: "+message+"\n" {
				t.Fatalf("text run = %d, %q, %q; want the record's line %q", textCode, textOut, textErr, message)
			}
		})
	}
}

// TestJSONRouterRecords proves Run.4 for router help, routing and flag errors,
// and logger warnings; every non-empty line on either stream is JSONL.
func TestJSONRouterRecords(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		env  []string
	}{
		{name: "help", args: []string{"-json", "help"}},
		{name: "unknown command", args: []string{"-json", "frob"}},
		{name: "flag error", args: []string{"-json", "status", "--not-a-flag"}, env: []string{"LOG_LEVEL=not-a-level"}},
		{name: "invalid json bool", args: []string{"-json=maybe", "version"}},
		{name: "query error", args: []string{"-json", "status"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			var stdout, stderr string
			if tc.name == "query error" {
				var out, errOut strings.Builder
				fs := flag.NewFlagSet("status", flag.ContinueOnError)
				fs.SetOutput(io.Discard)
				r := newRouter(map[string]cmd.Command{"status": failingJSONCommand{fs}}, app.ProcessOptions{Stdout: &out, Stderr: &errOut})
				r.mode = OutputJSON
				code = r.run(context.Background(), []string{"slivingdoc", "status"})
				stdout, stderr = out.String(), errOut.String()
			} else {
				code, stdout, stderr = route(t, tc.env, tc.args...)
			}
			if tc.name != "help" && code != 1 {
				t.Fatalf("exit = %d, want 1; stderr %q", code, stderr)
			}
			for stream, text := range map[string]string{"stdout": stdout, "stderr": stderr} {
				for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
					if line == "" {
						continue
					}
					var record map[string]any
					if err := json.Unmarshal([]byte(line), &record); err != nil {
						t.Fatalf("%s has non-JSON line %q: %v", stream, line, err)
					}
				}
			}
			if tc.name == "flag error" && !strings.Contains(stderr, `"type":"warning"`) {
				t.Fatalf("stderr %q has no normalized warning", stderr)
			}
			if tc.name == "query error" && (strings.Contains(stderr, "secret cause") || !strings.Contains(stderr, `"code":"COMMAND_FAILED"`)) {
				t.Fatalf("query error is not normalized safely: %q", stderr)
			}
		})
	}
}

func TestJSONOutputWriteFailureReturnsNonzero(t *testing.T) {
	code := Run(context.Background(), []string{"slivingdoc", "-json", "help"}, &stubEngine{}, app.ProcessOptions{Stdout: failedWriter{}})
	if code == 0 {
		t.Fatal("Run returned success after its JSON output writer failed")
	}
	// The same for a query result the command itself writes: a failed write
	// is never a claimed success.
	code = Run(context.Background(), []string{"slivingdoc", "-json", "version"}, &stubEngine{}, app.ProcessOptions{Stdout: failedWriter{}})
	if code == 0 {
		t.Fatal("Run returned success after a query result writer failed")
	}
}

// TestJSONQuerySuccessRecords pins the success path of the accepted JSON
// queries at the router: a query command writes its result record and
// nothing else, whatever spelling selected the mode. The status and log
// records are pinned by their command tests, which run the same presenters
// over a real runtime.
func TestJSONQuerySuccessRecords(t *testing.T) {
	want := `{"type":"version","schema_version":1,"version":"` + app.Version + `"}` + "\n"
	for _, args := range [][]string{
		{"-json", "version"},
		{"-json", "v"},
		{"version", "-json"},
		{"version", "--json=true"},
		{"-json", "--version"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, stdout, stderr := route(t, nil, args...)
			if code != 0 {
				t.Fatalf("Run = %d, want success; stderr %q", code, stderr)
			}
			if stdout != want {
				t.Fatalf("stdout = %q, want %q", stdout, want)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q, want no diagnostic on success", stderr)
			}
		})
	}
}

// TestJSONVersionEmitsNoDiagnostics proves the version interface's
// diagnostic-free success (README, `slivingdoc -json version`): a malformed
// LOG_LEVEL stays silent for `version`, its `v` shortcut and `--version`,
// while every other JSON query keeps the normalized warning and text mode
// keeps the warning it always writes (R9-02). The silence is scoped to a
// success: a version invocation the router refuses before the presenter keeps
// the warning, which precedes its error record (R10-01).
func TestJSONVersionEmitsNoDiagnostics(t *testing.T) {
	want := `{"type":"version","schema_version":1,"version":"` + app.Version + `"}` + "\n"
	for _, args := range [][]string{
		{"-json", "version"},
		{"-json", "v"},
		{"-json", "--version"},
		{"--version", "-json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, stdout, stderr := route(t, []string{"LOG_LEVEL=not-a-level"}, args...)
			if code != 0 || stdout != want {
				t.Fatalf("Run = %d, stdout %q; want the one version record", code, stdout)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q, want no diagnostic beside a successful version record", stderr)
			}
		})
	}

	// Another JSON query keeps its normalized warning, however it ends.
	code, stdout, stderr := route(t, []string{"LOG_LEVEL=not-a-level"}, "-json", "log", "--limit", "0")
	if code != 1 || stdout != "" {
		t.Fatalf("-json log --limit 0 = exit %d, stdout %q; want the authored refusal", code, stdout)
	}
	records := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(records) != 2 ||
		!strings.Contains(records[0], `"type":"warning"`) || !strings.Contains(records[0], `"code":"INVALID_LOG_LEVEL"`) ||
		!strings.Contains(records[1], `"type":"error"`) {
		t.Fatalf("stderr = %q, want the warning record then the error record", stderr)
	}

	// A version query that fails is no version success: the malformed level
	// still warns, on stderr, before the error record (R10-01).
	for _, args := range [][]string{
		{"-json", "version", "--not-a-flag"},
		{"-json", "v", "--not-a-flag"},
	} {
		code, stdout, stderr := route(t, []string{"LOG_LEVEL=not-a-level"}, args...)
		if code != 1 || stdout != "" {
			t.Fatalf("%v = exit %d, stdout %q; want the one error record on stderr", args, code, stdout)
		}
		records := strings.Split(strings.TrimSpace(stderr), "\n")
		if len(records) != 2 ||
			!strings.Contains(records[0], `"type":"warning"`) || !strings.Contains(records[0], `"code":"INVALID_LOG_LEVEL"`) ||
			!strings.Contains(records[1], `"type":"error"`) || !strings.Contains(records[1], `"code":"INVALID_ARGUMENT"`) {
			t.Fatalf("%v stderr = %q, want the warning record then the INVALID_ARGUMENT error record", args, stderr)
		}
	}

	// Text mode is unchanged: the same malformed level still warns beside the
	// text version line (J7).
	for _, args := range [][]string{{"version"}, {"--version"}} {
		code, stdout, stderr := route(t, []string{"LOG_LEVEL=not-a-level"}, args...)
		if code != 0 || stdout != "slivingdoc "+app.Version+"\n" {
			t.Fatalf("%v = exit %d, stdout %q; want the text version line", args, code, stdout)
		}
		if !strings.Contains(stderr, "falling back to the default log level") {
			t.Fatalf("%v stderr = %q, want the unchanged logger warning", args, stderr)
		}
	}
}

// TestExecutingCommandsCarryTheRouterLogger pins R3-01 where it happens: the
// command map that executes is built after the router assigns opts.Logger, so
// a command's runtime inherits the logger of the resolved mode instead of
// finding none and rebuilding a handler over stderr. The scan map precedes
// the assignment and carries no logger, which is all it needs.
func TestExecutingCommandsCarryTheRouterLogger(t *testing.T) {
	command := &observedCommand{fs: flag.NewFlagSet("status", flag.ContinueOnError)}
	var built []app.ProcessOptions
	build := func(_ git.Engine, opts app.ProcessOptions) map[string]cmd.Command {
		built = append(built, opts)
		command.opts = opts
		return map[string]cmd.Command{"status": command}
	}
	var errOut strings.Builder
	code := runWith(context.Background(), []string{"slivingdoc", "-json", "status"}, &stubEngine{}, app.ProcessOptions{
		Env: nil, Cwd: t.TempDir(), Stdout: io.Discard, Stderr: &errOut,
	}, build)
	if code != 0 || !command.run {
		t.Fatalf("runWith = %d, run %v; want the status command to run", code, command.run)
	}
	if last := built[len(built)-1]; last.Logger == nil {
		t.Fatal("the executing command map was built with a nil logger, so the command rebuilds one over stderr")
	}
	if command.opts.Logger == nil {
		t.Fatal("the command was handed a nil logger, so its runtime logs over stderr")
	}
	app.Module(command.opts.Logger, app.ModuleApp).Info("must not reach the stream")
	if errOut.Len() != 0 {
		t.Fatalf("stderr = %q, want the inherited logger to write nothing in JSONL mode", errOut.String())
	}
}

// TestJSONQueryStreamsCarryOnlyJSONL pins J1 at the router for the two query
// commands phase 2 lands: `-json status` and `-json log` write one result
// record on stdout and nothing at all on stderr, on every logger path — the
// logger the router builds from the environment, the logger the executing
// command inherits, and the runtime logger a logging flag or
// SLIVINGDOC_LOG_TIMESTAMP rebuilds during setup. A command map built before
// the router assigned its logger used to hand the command a nil logger that
// app.setup rebuilt over stderr (review 3, R3-01), and the rebuild ignored
// the mode's sink (R3-02).
func TestJSONQueryStreamsCarryOnlyJSONL(t *testing.T) {
	for _, tc := range []struct {
		name   string
		query  string
		record string
		flags  []string
		env    []string
	}{
		{name: "status", query: "status", record: `"type":"status"`},
		{name: "log", query: "log", record: `"type":"log"`},
		{name: "status with a log level flag", query: "status", record: `"type":"status"`, flags: []string{"--log-level=debug"}},
		{name: "log with a timestamp flag", query: "log", record: `"type":"log"`, flags: []string{"--log-timestamp"}},
		{name: "status with a timestamp variable", query: "status", record: `"type":"status"`, env: []string{"SLIVINGDOC_LOG_TIMESTAMP=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			var out, errOut strings.Builder
			opts := app.ProcessOptions{
				Env: tc.env, Cwd: root, CacheDir: t.TempDir(),
				Stdout: &out, Stderr: &errOut, Signals: make(chan os.Signal, 1),
				StoreFactory: func(context.Context, app.ServiceConfig) (storage.ObjectStore, error) {
					return fake.New("p"), nil
				},
			}
			args := []string{
				"slivingdoc", "-json", tc.query,
				"--bucket", "b", "--prefix", "p",
				"--workspace-root", root, "--private-root", t.TempDir(),
			}
			args = append(args, tc.flags...)
			if code := Run(context.Background(), args, git2.New(), opts); code != 0 {
				t.Fatalf("Run = %d, want success; stderr %q", code, errOut.String())
			}
			if errOut.Len() != 0 {
				t.Fatalf("stderr = %q, want an empty stream: JSONL mode sends no raw line", errOut.String())
			}
			lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
			if len(lines) != 1 || !strings.Contains(lines[0], tc.record) {
				t.Fatalf("stdout = %q, want exactly one %s record", out.String(), tc.record)
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
				t.Fatalf("stdout line %q is not one JSON record: %v", lines[0], err)
			}
			if version, _ := record["schema_version"].(float64); version != 1 {
				t.Fatalf("record = %v, want schema_version 1", record)
			}
		})
	}
}

// TestQueryJSONDoesNotMarshalSecrets proves the JSON query error path is an
// allowlist: a credential a wrapped cause carries never reaches either
// stream, a cause-free domain refusal keeps its stable code and reason, and a
// domain failure that carries a cause keeps the placeholder (J8).
func TestQueryJSONDoesNotMarshalSecrets(t *testing.T) {
	const sentinel = "AKIA-SENTINEL-CREDENTIAL"
	domain := &notebook.Error{
		Code:    notebook.CodeInvalidRequest,
		Reason:  notebook.ReasonMalformedInput,
		Message: "the notebook refused the request",
	}
	causeCarrying := &notebook.Error{
		Code:    notebook.CodeInvalidRequest,
		Reason:  notebook.ReasonMalformedInput,
		Message: "the notebook refused the request",
		Cause:   errors.New("store credential " + sentinel + " refused"),
	}
	for _, tc := range []struct {
		name        string
		err         error
		placeholder bool
	}{
		{name: "domain refusal", err: domain},
		{name: "domain failure with a cause", err: causeCarrying, placeholder: true},
		{name: "plain failure", err: errors.New("credential " + sentinel + " refused")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut strings.Builder
			command := refusedJSONCommand{fs: flag.NewFlagSet("status", flag.ContinueOnError), err: tc.err}
			r := newRouter(map[string]cmd.Command{"status": command}, app.ProcessOptions{Stdout: &out, Stderr: &errOut})
			r.mode = OutputJSON
			if code := r.run(context.Background(), []string{"slivingdoc", "status"}); code != 1 {
				t.Fatalf("exit = %d, want 1", code)
			}
			if out.Len() != 0 {
				t.Fatalf("stdout = %q, want no success record after a refusal", out.String())
			}
			if strings.Contains(errOut.String(), sentinel) {
				t.Fatalf("stderr = %q, want the credential to stay out of the record", errOut.String())
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(errOut.String())), &record); err != nil {
				t.Fatalf("stderr %q is not one JSON record: %v", errOut.String(), err)
			}
			if tc.placeholder {
				if record["message"] != "command could not be completed" {
					t.Fatalf("stderr = %q, want the placeholder beside no cause", errOut.String())
				}
			}
			if tc.err == domain {
				if record["message"] == "" || !strings.Contains(errOut.String(), string(notebook.CodeInvalidRequest)) || !strings.Contains(errOut.String(), string(notebook.ReasonMalformedInput)) {
					t.Fatalf("stderr = %q, want the stable code and reason", errOut.String())
				}
			}
		})
	}
}

// refusedJSONCommand refuses every run with a fixed error.
type refusedJSONCommand struct {
	fs  *flag.FlagSet
	err error
}

func (c refusedJSONCommand) Setup(context.Context) error { return nil }
func (c refusedJSONCommand) Run(context.Context) error   { return c.err }
func (c refusedJSONCommand) Help() string                { return "help" }
func (c refusedJSONCommand) Describe() string            { return "test" }
func (c refusedJSONCommand) Flagset() *flag.FlagSet      { return c.fs }

// TestRunPassesOutputModeToCommands proves Run.1 at the router entry point:
// cli.Run hands the mode selected before logger construction to command
// construction and to the command that runs. Nothing here builds the expected
// options: the recorded values come from the commands the router made.
func TestRunPassesOutputModeToCommands(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want OutputMode
	}{
		{name: "json", args: []string{"slivingdoc", "-json", "version"}, want: OutputJSON},
		{name: "json after command", args: []string{"slivingdoc", "version", "--json"}, want: OutputJSON},
		{name: "json false", args: []string{"slivingdoc", "version", "-json=false"}, want: OutputText},
		{name: "text", args: []string{"slivingdoc", "version"}, want: OutputText},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := &observedCommand{fs: flag.NewFlagSet("version", flag.ContinueOnError)}
			var built []app.ProcessOptions
			build := func(_ git.Engine, opts app.ProcessOptions) map[string]cmd.Command {
				built = append(built, opts)
				command.opts = opts
				return map[string]cmd.Command{"version": command}
			}
			code := runWith(context.Background(), tc.args, &stubEngine{}, app.ProcessOptions{
				Env: nil, Cwd: t.TempDir(), Stdout: io.Discard, Stderr: io.Discard,
			}, build)
			if code != 0 || !command.setup || !command.run {
				t.Fatalf("runWith = %d, setup %v, run %v; want the version command to run", code, command.setup, command.run)
			}
			if len(built) < 2 {
				t.Fatalf("cli.Run built the command map %d times, want a scan map and an execution map", len(built))
			}
			// The first map only supplies flag metadata, before the mode is
			// known; the map that executes must carry the selected mode.
			if got := built[len(built)-1].Output; got != int(tc.want) {
				t.Fatalf("the executing command map was built with Output %d, want %d", got, tc.want)
			}
			if command.opts.Output != int(tc.want) {
				t.Fatalf("the command was handed Output %d, want %d", command.opts.Output, tc.want)
			}
		})
	}
}
