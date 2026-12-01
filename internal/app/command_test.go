package app

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baalimago/slivingdoc/internal/git"
	"github.com/baalimago/slivingdoc/internal/mcp"
	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/tui"
)

// parsedFlagSet mimics the command router: it binds the shared flags and
// parses the command line up to the first positional argument.
func parsedFlagSet(t *testing.T, args []string) (*Flags, *flag.FlagSet) {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	f := NewFlags()
	f.Bind(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("Parse(%v) = %v", args, err)
	}
	return f, fs
}

// TestOperationPath proves the pull/commit argument contract: at most one
// path, resolved against the working directory, with flags accepted on
// either side of it. No path is the empty string, which the runtime
// resolves to the workspace root.
func TestOperationPath(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	abs := filepath.Join(cwd, "elsewhere")
	for _, row := range []struct {
		name    string
		args    []string
		want    string
		wantErr string
	}{
		{name: "relative path resolves against cwd", args: []string{"notes"}, want: filepath.Join(cwd, "notes")},
		{name: "absolute path is cleaned", args: []string{abs + "/./sub"}, want: filepath.Join(abs, "sub")},
		{name: "flags after the path are parsed", args: []string{"notes", "--bucket", "b"}, want: filepath.Join(cwd, "notes")},
		{name: "no path defers to the workspace root", args: nil, want: ""},
		{name: "two paths", args: []string{"a", "b"}, wantErr: "at most one notebook path"},
		{name: "unknown flag after the path", args: []string{"notes", "--frobnicate"}, wantErr: "frobnicate"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			_, fs := parsedFlagSet(t, row.args)
			got, err := OperationPath(fs, cwd)
			if row.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), row.wantErr) {
					t.Fatalf("OperationPath(%v) = %q, %v; want an error containing %q", row.args, got, err, row.wantErr)
				}
				return
			}
			if err != nil || got != row.want {
				t.Fatalf("OperationPath(%v) = %q, %v; want %q", row.args, got, err, row.want)
			}
		})
	}
}

func TestOperationPathExpandsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, fs := parsedFlagSet(t, []string{"~/notes"})
	got, err := OperationPath(fs, t.TempDir())
	if err != nil {
		t.Fatalf("OperationPath() = %v", err)
	}
	if want := filepath.Join(home, "notes"); got != want {
		t.Fatalf("OperationPath() = %q, want %q", got, want)
	}
}

// TestOperationPathParsesTrailingFlags proves a flag placed after the
// positional path really lands in the shared holder, which is what lets a
// human write "slivingdoc commit notes -m msg" in the documented order.
func TestOperationPathParsesTrailingFlags(t *testing.T) {
	t.Parallel()
	cwd := t.TempDir()
	flags, fs := parsedFlagSet(t, []string{"notes", "--bucket", "after-path"})
	if _, err := OperationPath(fs, cwd); err != nil {
		t.Fatalf("OperationPath() = %v", err)
	}
	cfg, err := flags.resolve(nil, cwd, t.TempDir(), false, nil, settingsAssociation{}, false)
	if err != nil {
		t.Fatalf("resolve() = %v", err)
	}
	if cfg.bucket != "after-path" {
		t.Fatalf("bucket = %q, want the trailing flag value", cfg.bucket)
	}
}

// successResult is the documented success summary of the worklog envelope
// example: generation 18 and the three-file diffstat, in the sorted-by-path
// order DiffSnapshots produces.
func successResult() notebook.Result {
	return notebook.Result{
		Generation: 18,
		Stat: git.DiffStat{
			Files: []git.FileStat{
				{Path: "archive/old.md", Insertions: 0, Deletions: 3},
				{Path: "notes/a.md", Insertions: 1, Deletions: 1},
				{Path: "notes/c.md", Insertions: 2, Deletions: 0},
			},
			Insertions: 3,
			Deletions:  4,
		},
	}
}

// TestReport proves the CLI result contract: success writes the unified
// OK-prefixed report and returns nil, a domain error writes the unified
// category report and returns the terse category, and a non-domain error
// passes through unprinted. The captured writers are not terminals, so
// every output here is plain text.
func TestReport(t *testing.T) {
	t.Parallel()

	t.Run("success writes the OK-prefixed report", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := Report(&out, successResult(), nil, "/tmp/nb", nil, nil, nil); err != nil {
			t.Fatalf("Report(nil) = %v", err)
		}
		want := "OK  generation 18  /tmp/nb\n" +
			"  archive/old.md  -3\n" +
			"  notes/a.md  +1 -1\n" +
			"  notes/c.md  +2\n" +
			"3 files changed, 3 insertions(+), 4 deletions(-)\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("success trailer names the read-only set", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := Report(&out, successResult(), nil, "/tmp/nb", nil, []string{"docs", "faq.md"}, nil); err != nil {
			t.Fatalf("Report(nil) = %v", err)
		}
		want := "OK  generation 18  /tmp/nb\n" +
			"  archive/old.md  -3\n" +
			"  notes/a.md  +1 -1\n" +
			"  notes/c.md  +2\n" +
			"3 files changed, 3 insertions(+), 4 deletions(-)\n" +
			"read-only: docs, faq.md\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("domain error writes the category report and returns the terse category", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := Report(&out, notebook.Result{}, &notebook.Error{
			Code:    notebook.CodeContentConflict,
			Reason:  notebook.ReasonMergeConflict,
			Action:  notebook.ActionEditFiles,
			Message: "resolve the conflict blocks",
			Files: []notebook.ErrorFile{
				{Path: "a.md", Reason: notebook.FileReasonTextConflict, Ranges: []git.MarkerRange{{Start: 1, End: 5}}},
				{Path: "dir/b.md", Reason: notebook.FileReasonPathConflict, Ranges: nil},
			},
		}, "/tmp/nb", nil, nil, nil)
		if err == nil || err.Error() != "CONTENT_CONFLICT" {
			t.Fatalf("Report() = %v, want the terse category", err)
		}
		want := "CONTENT_CONFLICT · MERGE_CONFLICT\n" +
			"resolve the conflict blocks\n" +
			"  a.md      conflict  lines 1-5\n" +
			"  dir/b.md  path conflict\n" +
			"next: edit the files, then commit\n" +
			"retryable: false\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("error with no files skips straight to the trailer", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := Report(&out, notebook.Result{}, &notebook.Error{
			Code:    notebook.CodeInvalidRequest,
			Reason:  notebook.ReasonPullRequired,
			Action:  notebook.ActionPull,
			Message: "a managed pull must run before commit",
		}, "/tmp/nb", nil, nil, nil)
		if err == nil || err.Error() != "INVALID_REQUEST" {
			t.Fatalf("Report() = %v, want the terse category", err)
		}
		want := "INVALID_REQUEST · PULL_REQUIRED\n" +
			"a managed pull must run before commit\n" +
			"next: pull, then continue\n" +
			"retryable: false\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("RECOVERY_FAILURE trailer order is recovery then read-only", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := Report(&out, notebook.Result{}, &notebook.Error{
			Code:    notebook.CodeRecoveryFailure,
			Reason:  notebook.ReasonLocalMutationFailed,
			Action:  notebook.ActionRetry,
			Message: "unexpected failure after local mutation started; recovery ran",
			Recovery: &notebook.RecoveryReport{
				Stage: "publish", RemoteAccepted: notebook.RemoteAcceptedUnknown, Resynchronized: false,
			},
		}, "/tmp/nb", nil, []string{"docs"}, nil)
		if err == nil || err.Error() != "RECOVERY_FAILURE" {
			t.Fatalf("Report() = %v, want the terse category", err)
		}
		want := "RECOVERY_FAILURE · LOCAL_MUTATION_FAILED\n" +
			"unexpected failure after local mutation started; recovery ran\n" +
			"next: retry the same call\n" +
			"retryable: true\n" +
			"recovery: stage=publish remoteAccepted=unknown resynchronized=false\n" +
			"read-only: docs\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("non-domain error passes through unprinted", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := Report(&out, notebook.Result{}, context.Canceled, "/tmp/nb", nil, nil, nil); err != context.Canceled {
			t.Fatalf("Report(context.Canceled) = %v, want the unchanged error", err)
		}
		if out.Len() != 0 {
			t.Fatalf("output = %q, want none for a non-domain error", out.String())
		}
	})

	t.Run("piped output stays plain", func(t *testing.T) {
		t.Parallel()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("Pipe() = %v", err)
		}
		defer r.Close()
		defer w.Close()
		got := make(chan string, 1)
		go func() {
			var b bytes.Buffer
			_, _ = io.Copy(&b, r)
			got <- b.String()
		}()
		if err := Report(w, successResult(), nil, "/tmp/nb", nil, nil, nil); err != nil {
			t.Fatalf("Report() = %v", err)
		}
		w.Close()
		if out := <-got; strings.Contains(out, "\x1b[") || !strings.HasPrefix(out, "OK  generation ") {
			t.Fatalf("piped output = %q, want a plain OK-prefixed report", out)
		}
	})

	t.Run("NO_COLOR keeps the report plain", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := Report(&out, successResult(), nil, "/tmp/nb", []string{"NO_COLOR=1"}, nil, nil); err != nil {
			t.Fatalf("Report() = %v", err)
		}
		if strings.Contains(out.String(), "\x1b[") {
			t.Fatalf("NO_COLOR output %q contains ANSI escapes", out.String())
		}
	})
}

// TestWriteSuccessColoured proves the success report's colour placement:
// a green check and OK token, the generation summary brand blue, insertions green,
// deletions red, a zero-count side omitted, and the read-only trailer
// label dim.
func TestWriteSuccessColoured(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	info := mcp.MapSuccess(successResult(), "/tmp/nb")
	info.ReadOnly = []string{"docs"}
	writeSuccess(&out, info, tui.New(tui.Styled, tui.Basic))
	want := "\x1b[32m✓\x1b[0m \x1b[32mOK\x1b[0m  \x1b[34mgeneration 18\x1b[0m  /tmp/nb\n" +
		"  archive/old.md  \x1b[31m-3\x1b[0m\n" +
		"  notes/a.md  \x1b[32m+1\x1b[0m \x1b[31m-1\x1b[0m\n" +
		"  notes/c.md  \x1b[32m+2\x1b[0m\n" +
		"\x1b[2m3 files changed, 3 insertions(+), 4 deletions(-)\x1b[0m\n" +
		"\x1b[2mread-only:\x1b[0m docs\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestWriteSuccessEmptyStat proves the no-op synchronization report: an
// empty diffstat renders only the status line and the zero totals trailer.
func TestWriteSuccessEmptyStat(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	writeSuccess(&out, mcp.MapSuccess(notebook.Result{Generation: 7}, "/tmp/nb"), tui.Style{})
	want := "OK  generation 7  /tmp/nb\n" +
		"0 files changed, 0 insertions(+), 0 deletions(-)\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

func TestReportMaterializationPrintsTheTree(t *testing.T) {
	t.Parallel()
	result := notebook.Result{
		Generation: 3,
		Stat: git.DiffStat{
			Files:      []git.FileStat{{Path: "docs/faq.md", Insertions: 2}, {Path: "notes/a.md", Insertions: 1}},
			Insertions: 3,
		},
		Contents: []git.FileLines{{Path: "docs/faq.md", Lines: 2}, {Path: "notes/a.md", Lines: 1}},
	}
	var out bytes.Buffer
	if err := Report(&out, result, nil, "/tmp/nb", nil, []string{"docs"}, []string{"notes"}); err != nil {
		t.Fatalf("Report() = %v", err)
	}
	want := "OK  generation 3  /tmp/nb\n" +
		"  2 files · 3 lines\n" +
		"  entry            files    % largest inside, without a row of its own\n" +
		"  docs/                1  50% faq.md\n" +
		"  notes/               1  50% a.md\n" +
		"writable: notes\n" +
		"read-only: docs\n" +
		"path-rule: longest match decides\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestWriteSuccessReadOnlyTrailer checks the trailer appears only for a
// non-empty set.
func TestWriteSuccessReadOnlyTrailer(t *testing.T) {
	t.Parallel()
	t.Run("empty set adds no trailer", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		writeSuccess(&out, mcp.MapSuccess(notebook.Result{Generation: 1}, "/tmp/nb"), tui.Style{})
		want := "OK  generation 1  /tmp/nb\n0 files changed, 0 insertions(+), 0 deletions(-)\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})
	t.Run("non-empty set trails the totals line", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		info := mcp.MapSuccess(notebook.Result{Generation: 1}, "/tmp/nb")
		info.ReadOnly = []string{"docs", "faq.md"}
		writeSuccess(&out, info, tui.Style{})
		want := "OK  generation 1  /tmp/nb\n0 files changed, 0 insertions(+), 0 deletions(-)\nread-only: docs, faq.md\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})
}

// TestWriteErrorColoured proves the error report's colour placement: the
// code red, the reason token dim, conflict paths yellow, the file reason
// word dim, the next-step label cyan, and the read-only trailer label dim.
func TestWriteErrorColoured(t *testing.T) {
	t.Parallel()
	te := &mcp.ToolError{
		Code: "RECOVERY_FAILURE", Reason: "LOCAL_MUTATION_FAILED", Action: "PULL", Retryable: true,
		Message: "unexpected failure after local mutation started; recovery ran",
		Files: []mcp.ErrorFile{
			{Path: "a.md", Reason: "TEXT_CONFLICT", Ranges: []mcp.ErrorRange{{Start: 1, End: 5}}},
			{Path: "dir/b.md", Reason: "PATH_CONFLICT", Ranges: []mcp.ErrorRange{}},
		},
		Recovery: &mcp.RecoveryInfo{Stage: "publish", RemoteAccepted: "unknown", Resynchronized: true},
		ReadOnly: []string{"docs", "faq.md"},
	}
	var out bytes.Buffer
	writeError(&out, te, tui.New(tui.Styled, tui.Basic))
	want := "\x1b[31m✗\x1b[0m \x1b[31mRECOVERY_FAILURE\x1b[0m · \x1b[2mLOCAL_MUTATION_FAILED\x1b[0m\n" +
		"unexpected failure after local mutation started; recovery ran\n" +
		"  \x1b[33ma.md\x1b[0m      \x1b[2mconflict\x1b[0m  lines 1-5\n" +
		"  \x1b[33mdir/b.md\x1b[0m  \x1b[2mpath conflict\x1b[0m\n" +
		"\x1b[34m→\x1b[0m pull, then continue\n" +
		"\x1b[2mretryable: true\x1b[0m\n" +
		"\x1b[2mrecovery: stage=publish remoteAccepted=unknown resynchronized=true\x1b[0m\n" +
		"\x1b[2mread-only:\x1b[0m docs, faq.md\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestWriteErrorReadOnly checks the plain read-only refusal report byte for
// byte (architecture/product-contract.md).
func TestWriteErrorReadOnly(t *testing.T) {
	t.Parallel()
	te := &mcp.ToolError{
		Code: "INVALID_REQUEST", Reason: "READ_ONLY_PATH", Action: "EDIT_FILES", Retryable: false,
		Message: "docs is read-only in this server. Your changes there were discarded and the files reset. " +
			"Write outside the read-only paths, then commit again.",
		Files:    []mcp.ErrorFile{{Path: "docs/faq.md", Reason: "READ_ONLY"}},
		ReadOnly: []string{"docs"},
	}
	var out bytes.Buffer
	writeError(&out, te, tui.Style{})
	want := "INVALID_REQUEST · READ_ONLY_PATH\n" +
		"docs is read-only in this server. Your changes there were discarded and the files reset. " +
		"Write outside the read-only paths, then commit again.\n" +
		"  docs/faq.md  read-only\n" +
		"next: edit the files, then commit\n" +
		"retryable: false\n" +
		"read-only: docs\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestWriteErrorAlignsPathColumn checks the reason column is padded to the
// longest path measured in runes.
func TestWriteErrorAlignsPathColumn(t *testing.T) {
	t.Parallel()
	te := &mcp.ToolError{
		Code: "CONTENT_CONFLICT", Reason: "MERGE_CONFLICT", Action: "EDIT_FILES",
		Message: "Resolve the conflict blocks before notes_commit.",
		Files: []mcp.ErrorFile{
			{Path: "notes/today.md", Reason: "TEXT_CONFLICT", Ranges: []mcp.ErrorRange{{Start: 12, End: 18}, {Start: 40, End: 42}}},
			{Path: "notes/plan.md", Reason: "PATH_CONFLICT"},
			{Path: "docs/résumé.md", Reason: "TEXT_CONFLICT"},
		},
	}
	var out bytes.Buffer
	writeError(&out, te, tui.Style{})
	want := "CONTENT_CONFLICT · MERGE_CONFLICT\n" +
		"Resolve the conflict blocks before notes_commit.\n" +
		"  notes/today.md  conflict  lines 12-18, 40-42\n" +
		"  notes/plan.md   path conflict\n" +
		"  docs/résumé.md  conflict\n" +
		"next: edit the files, then commit\n" +
		"retryable: false\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestWriteErrorFirstPullRefusal checks the refused first pull byte for
// byte: each offending file with its reason, and the reason's own next step
// in place of FIX_INPUT's "correct the request".
func TestWriteErrorFirstPullRefusal(t *testing.T) {
	t.Parallel()
	te := &mcp.ToolError{
		Code: "INVALID_REQUEST", Reason: "DIRECTORY_NOT_EMPTY", Action: "FIX_INPUT",
		Message: "the first pull into this directory found files that are not in the notebook or differ from it; " +
			"pull into an empty directory, or move those files away and pull again",
		Files: []mcp.ErrorFile{
			{Path: "a.md", Reason: "DIFFERS_FROM_NOTEBOOK"},
			{Path: "notes/x.md", Reason: "NOT_IN_NOTEBOOK"},
		},
	}
	var out bytes.Buffer
	writeError(&out, te, tui.Style{})
	want := "INVALID_REQUEST · DIRECTORY_NOT_EMPTY\n" +
		"the first pull into this directory found files that are not in the notebook or differ from it; " +
		"pull into an empty directory, or move those files away and pull again\n" +
		"  a.md        differs from the notebook\n" +
		"  notes/x.md  not in the notebook\n" +
		"next: pull into an empty directory, or move those files away, then pull again\n" +
		"retryable: false\n"
	if out.String() != want {
		t.Fatalf("output = %q, want %q", out.String(), want)
	}
}

// TestFileReasonWords checks every FileReason wording and the verbatim
// fallback.
func TestFileReasonWords(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		reason string
		want   string
	}{
		{"TEXT_CONFLICT", "conflict"},
		{"PATH_CONFLICT", "path conflict"},
		{"UNRESOLVED_MARKERS", "unresolved markers"},
		{"READ_ONLY", "read-only"},
		{"INVALID_CONTENT", "invalid content"},
		{"NOT_IN_NOTEBOOK", "not in the notebook"},
		{"DIFFERS_FROM_NOTEBOOK", "differs from the notebook"},
		{"SOME_UNKNOWN_TOKEN", "SOME_UNKNOWN_TOKEN"},
	} {
		t.Run(row.reason, func(t *testing.T) {
			t.Parallel()
			if got := fileReasonWord(row.reason); got != row.want {
				t.Fatalf("fileReasonWord(%q) = %q, want %q", row.reason, got, row.want)
			}
		})
	}
}

// TestActionWording checks every Action wording and the verbatim fallback.
func TestActionWording(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		action string
		want   string
	}{
		{"FIX_INPUT", "correct the request, then call again"},
		{"EDIT_FILES", "edit the files, then commit"},
		{"PULL", "pull, then continue"},
		{"RETRY", "retry the same call"},
		{"OPERATOR", "operator attention needed"},
		{"SOME_UNKNOWN_TOKEN", "SOME_UNKNOWN_TOKEN"},
	} {
		t.Run(row.action, func(t *testing.T) {
			t.Parallel()
			if got := actionWording(row.action); got != row.want {
				t.Fatalf("actionWording(%q) = %q, want %q", row.action, got, row.want)
			}
		})
	}
}

// writableInfo is the success envelope of the documented example with both
// path sets attached, as Report attaches them.
func writableInfo(readOnly, writable []string) *mcp.SuccessInfo {
	info := mcp.MapSuccess(notebook.Result{Generation: 1}, "/tmp/nb")
	info.ReadOnly = readOnly
	info.Writable = writable
	return info
}

// TestReportWritableTrailer proves the writable trailer on both renderers:
// it names the configured set, precedes the read-only trailer, is absent
// for an empty set, and its label is dim on a terminal like the existing
// one.
func TestReportWritableTrailer(t *testing.T) {
	t.Parallel()
	const statusAndTotals = "OK  generation 1  /tmp/nb\n0 files changed, 0 insertions(+), 0 deletions(-)\n"

	t.Run("success names the writable set", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		if err := Report(&out, notebook.Result{Generation: 1}, nil, "/tmp/nb", nil, nil, []string{"notes", "team.md"}); err != nil {
			t.Fatalf("Report() = %v", err)
		}
		if want := statusAndTotals + "writable: notes, team.md\n"; out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("success renders writable before read-only", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		writeSuccess(&out, writableInfo([]string{"docs"}, []string{"notes"}), tui.Style{})
		if want := statusAndTotals + "writable: notes\nread-only: docs\npath-rule: longest match decides\n"; out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("empty writable set adds no trailer", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		writeSuccess(&out, writableInfo(nil, nil), tui.Style{})
		if out.String() != statusAndTotals {
			t.Fatalf("output = %q, want %q", out.String(), statusAndTotals)
		}
	})

	t.Run("error names the writable set after the existing trailers", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := Report(&out, notebook.Result{}, &notebook.Error{
			Code:    notebook.CodeInvalidRequest,
			Reason:  notebook.ReasonReadOnlyPath,
			Action:  notebook.ActionEditFiles,
			Message: "Only notes is writable in this server.",
			Files:   []notebook.ErrorFile{{Path: "team/b.md", Reason: notebook.FileReasonReadOnly}},
		}, "/tmp/nb", nil, []string{"docs"}, []string{"notes"})
		if err == nil || err.Error() != "INVALID_REQUEST" {
			t.Fatalf("Report() = %v, want the terse category", err)
		}
		want := "INVALID_REQUEST · READ_ONLY_PATH\n" +
			"Only notes is writable in this server.\n" +
			"  team/b.md  read-only\n" +
			"next: edit the files, then commit\n" +
			"retryable: false\n" +
			"writable: notes\n" +
			"read-only: docs\n" +
			"path-rule: longest match decides\n"
		if out.String() != want {
			t.Fatalf("output = %q, want %q", out.String(), want)
		}
	})

	t.Run("the trailer label is dim on a terminal", func(t *testing.T) {
		t.Parallel()
		var success bytes.Buffer
		writeSuccess(&success, writableInfo(nil, []string{"notes"}), tui.New(tui.Styled, tui.Basic))
		wantSuccess := "\x1b[32m✓\x1b[0m \x1b[32mOK\x1b[0m  \x1b[34mgeneration 1\x1b[0m  /tmp/nb\n" +
			"\x1b[2m0 files changed, 0 insertions(+), 0 deletions(-)\x1b[0m\n" +
			"\x1b[2mwritable:\x1b[0m notes\n"
		if success.String() != wantSuccess {
			t.Fatalf("coloured success = %q, want %q", success.String(), wantSuccess)
		}
		var failure bytes.Buffer
		writeError(&failure, &mcp.ToolError{
			Code: "INVALID_REQUEST", Reason: "READ_ONLY_PATH", Action: "EDIT_FILES",
			Message:  "Only notes is writable in this server.",
			Files:    []mcp.ErrorFile{},
			ReadOnly: []string{"docs"}, Writable: []string{"notes"},
		}, tui.New(tui.Styled, tui.Basic))
		wantError := "\x1b[31m✗\x1b[0m \x1b[31mINVALID_REQUEST\x1b[0m · \x1b[2mREAD_ONLY_PATH\x1b[0m\n" +
			"Only notes is writable in this server.\n" +
			"\x1b[34m→\x1b[0m edit the files, then commit\n" +
			"\x1b[2mretryable: false\x1b[0m\n" +
			"\x1b[2mwritable:\x1b[0m notes\n" +
			"\x1b[2mread-only:\x1b[0m docs\n" +
			"\x1b[2mpath-rule:\x1b[0m longest match decides\n"
		if failure.String() != wantError {
			t.Fatalf("coloured error = %q, want %q", failure.String(), wantError)
		}
	})
}

// TestReportWritableTrailerUnstyledOnPipe proves the trailer renders
// without styling when the report is written to a pipe rather than a
// terminal, exactly like the existing read-only one.
func TestReportWritableTrailerUnstyledOnPipe(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("Pipe() = %v", err)
	}
	defer r.Close()
	defer w.Close()
	got := make(chan string, 1)
	go func() {
		var b bytes.Buffer
		_, _ = io.Copy(&b, r)
		got <- b.String()
	}()
	if err := Report(w, notebook.Result{Generation: 1}, nil, "/tmp/nb", nil, []string{"docs"}, []string{"notes"}); err != nil {
		t.Fatalf("Report() = %v", err)
	}
	w.Close()
	out := <-got
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("piped output = %q, want no ANSI escapes", out)
	}
	if !strings.HasSuffix(out, "writable: notes\nread-only: docs\npath-rule: longest match decides\n") {
		t.Fatalf("piped output = %q, want the plain writable and read-only trailers", out)
	}
}

// TestReportNestedSetsStateRule proves the operator report of a
// three-level configuration reconciles its two trailers: the read-only set
// names an entry above the writable one and a second below it, so the two
// lists overlap, and the report states which entry decides rather than
// leaving the operator to guess (review 2, R2-02).
func TestReportNestedSetsStateRule(t *testing.T) {
	t.Parallel()
	readOnly, writable := []string{"notes", "notes/agent-a/locked"}, []string{"notes/agent-a"}
	const wantTrailers = "writable: notes/agent-a\n" +
		"read-only: notes, notes/agent-a/locked\n" +
		"path-rule: longest match decides\n"

	var success bytes.Buffer
	if err := Report(&success, notebook.Result{Generation: 1}, nil, "/tmp/nb", nil, readOnly, writable); err != nil {
		t.Fatalf("Report() = %v", err)
	}
	wantSuccess := "OK  generation 1  /tmp/nb\n0 files changed, 0 insertions(+), 0 deletions(-)\n" + wantTrailers
	if success.String() != wantSuccess {
		t.Fatalf("success output = %q, want %q", success.String(), wantSuccess)
	}

	var failure bytes.Buffer
	err := Report(&failure, notebook.Result{}, &notebook.Error{
		Code:    notebook.CodeInvalidRequest,
		Reason:  notebook.ReasonReadOnlyPath,
		Action:  notebook.ActionEditFiles,
		Message: "Only notes/agent-a is writable in this server.",
		Files:   []notebook.ErrorFile{{Path: "notes/agent-a/locked/secret.md", Reason: notebook.FileReasonReadOnly}},
	}, "/tmp/nb", nil, readOnly, writable)
	if err == nil || err.Error() != "INVALID_REQUEST" {
		t.Fatalf("Report() = %v, want the terse category", err)
	}
	wantError := "INVALID_REQUEST · READ_ONLY_PATH\n" +
		"Only notes/agent-a is writable in this server.\n" +
		"  notes/agent-a/locked/secret.md  read-only\n" +
		"next: edit the files, then commit\n" +
		"retryable: false\n" + wantTrailers
	if failure.String() != wantError {
		t.Fatalf("error output = %q, want %q", failure.String(), wantError)
	}
}

// TestReportReadOnlyTrailerUnchanged proves the existing report lines keep
// their order and wording: a read-only-only process renders exactly what it
// renders today, and adding a writable set displaces no existing line.
func TestReportReadOnlyTrailerUnchanged(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := Report(&out, successResult(), nil, "/tmp/nb", nil, []string{"docs", "faq.md"}, nil); err != nil {
		t.Fatalf("Report() = %v", err)
	}
	wantSuccess := "OK  generation 18  /tmp/nb\n" +
		"  archive/old.md  -3\n" +
		"  notes/a.md  +1 -1\n" +
		"  notes/c.md  +2\n" +
		"3 files changed, 3 insertions(+), 4 deletions(-)\n" +
		"read-only: docs, faq.md\n"
	if out.String() != wantSuccess {
		t.Fatalf("success output = %q, want %q", out.String(), wantSuccess)
	}

	recovery := &notebook.Error{
		Code:    notebook.CodeRecoveryFailure,
		Reason:  notebook.ReasonLocalMutationFailed,
		Action:  notebook.ActionRetry,
		Message: "unexpected failure after local mutation started; recovery ran",
		Recovery: &notebook.RecoveryReport{
			Stage: "publish", RemoteAccepted: notebook.RemoteAcceptedUnknown, Resynchronized: false,
		},
	}
	const existingLines = "RECOVERY_FAILURE · LOCAL_MUTATION_FAILED\n" +
		"unexpected failure after local mutation started; recovery ran\n" +
		"next: retry the same call\n" +
		"retryable: true\n" +
		"recovery: stage=publish remoteAccepted=unknown resynchronized=false\n"

	var today bytes.Buffer
	if err := Report(&today, notebook.Result{}, recovery, "/tmp/nb", nil, []string{"docs"}, nil); err != nil &&
		err.Error() != "RECOVERY_FAILURE" {
		t.Fatalf("Report() = %v, want the terse category", err)
	}
	if want := existingLines + "read-only: docs\n"; today.String() != want {
		t.Fatalf("read-only-only error output = %q, want %q", today.String(), want)
	}

	var withWritable bytes.Buffer
	if err := Report(&withWritable, notebook.Result{}, recovery, "/tmp/nb", nil, []string{"docs"}, []string{"notes"}); err != nil &&
		err.Error() != "RECOVERY_FAILURE" {
		t.Fatalf("Report() = %v, want the terse category", err)
	}
	if want := existingLines + "writable: notes\nread-only: docs\npath-rule: longest match decides\n"; withWritable.String() != want {
		t.Fatalf("both-sets error output = %q, want %q", withWritable.String(), want)
	}
}

// TestPrefixedKeepsAuthoredRefusals proves the command prefix a wrapper adds
// keeps a refusal authored and cause-free, so a record carries the same line
// text mode prints, while any other failure stays an ordinary wrap (J8).
func TestPrefixedKeepsAuthoredRefusals(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		err      error
		want     string
		wantOk   bool
		wantLine string
	}{
		{name: "authored refusal", err: Refuse("at most one path, got %d", 2), want: "status: at most one path, got 2", wantOk: true, wantLine: "status: at most one path, got 2"},
		{name: "cause-carrying failure", err: fmt.Errorf("scan: %w", io.ErrClosedPipe), want: "status: scan: io: read/write on closed pipe", wantOk: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			prefixed := Prefixed("status", tt.err)
			if prefixed.Error() != tt.want {
				t.Fatalf("Prefixed() = %q, want %q", prefixed.Error(), tt.want)
			}
			message, ok := RefusalMessage(prefixed)
			if ok != tt.wantOk || message != tt.wantLine {
				t.Fatalf("RefusalMessage() = %q, %v; want %q, %v", message, ok, tt.wantLine, tt.wantOk)
			}
		})
	}
}
