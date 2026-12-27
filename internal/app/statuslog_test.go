package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/baalimago/slivingdoc/internal/git"
	"github.com/baalimago/slivingdoc/internal/notebook"
)

// TestReportStatusJSON proves ReportStatusJSON.1: one versioned status
// record carries every machine-readable status fact, with explicit fields,
// and changes is an array even when the directory has none.
func TestReportStatusJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		st     notebook.Status
		target string
		want   string
	}{
		{
			name: "changes", target: "hosted space=notes",
			st: notebook.Status{Generation: 7, Pulled: true, Changes: []notebook.Change{
				{Path: "README.md", Kind: notebook.ChangeModified, Insertions: 2, Deletions: 1},
				{Path: "new.md", Kind: notebook.ChangeAdded, Insertions: 4},
				{Path: "old.md", Kind: notebook.ChangeDeleted, Deletions: 3},
			}},
			want: `{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":false,"changes":[{"path":"README.md","kind":"modified","insertions":2,"deletions":1},{"path":"new.md","kind":"added","insertions":4,"deletions":0},{"path":"old.md","kind":"deleted","insertions":0,"deletions":3}]}` + "\n",
		},
		{
			name: "clean", target: "hosted space=notes",
			st:   notebook.Status{Generation: 7, Pulled: true},
			want: `{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":false,"changes":[]}` + "\n",
		},
		{
			name: "recovery", target: "hosted space=notes",
			st:   notebook.Status{Generation: 7, Pulled: true, RecoveryRequired: true},
			want: `{"type":"status","schema_version":1,"path":"/work/notes","target":"hosted space=notes","generation":7,"pulled":true,"recovery_required":true,"changes":[]}` + "\n",
		},
		{
			name: "not pulled", target: "bucket b",
			st:   notebook.Status{},
			want: `{"type":"status","schema_version":1,"path":"/work/notes","target":"bucket b","generation":0,"pulled":false,"recovery_required":false,"changes":[]}` + "\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if err := ReportStatusJSON(&out, tc.st, "/work/notes", tc.target); err != nil {
				t.Fatalf("ReportStatusJSON() = %v", err)
			}
			if got := out.String(); got != tc.want {
				t.Fatalf("status JSON = %q, want %q", got, tc.want)
			}
			assertOneJSONRecord(t, out.Bytes(), []string{
				"type", "schema_version", "path", "target", "generation", "pulled", "recovery_required", "changes",
			})
		})
	}
}

// TestReportLogJSON proves ReportLogJSON.1: one versioned log record keeps
// the newest-first order of the history and reports truncation as has_more,
// with an array of sanitized entries.
func TestReportLogJSON(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		h    notebook.History
		want string
	}{
		{
			name: "entry",
			h: notebook.History{Entries: []notebook.LogEntry{{
				Author: "slivingdoc", Created: created, Message: "Minutes: planning",
				Changed: &notebook.LogChange{Files: 2, Insertions: 3, Deletions: 1},
			}}},
			want: `{"type":"log","schema_version":1,"path":"/work/notes","entries":[{"author":"slivingdoc","created":"2026-08-09T12:00:00Z","message":"Minutes: planning","files_changed":2,"insertions":3,"deletions":1}],"has_more":false}` + "\n",
		},
		{
			name: "empty",
			h:    notebook.History{},
			want: `{"type":"log","schema_version":1,"path":"/work/notes","entries":[],"has_more":false}` + "\n",
		},
		{
			name: "multiline and control characters",
			h: notebook.History{
				Entries: []notebook.LogEntry{
					{Author: "slivingdoc", Created: created, Message: "Minutes: planning\n\nbody"},
					{Author: "slivingdoc", Created: created, Message: "old\x1b[2J\rspoof", Changed: &notebook.LogChange{Files: 1}},
				},
				More: true,
			},
			want: `{"type":"log","schema_version":1,"path":"/work/notes","entries":[{"author":"slivingdoc","created":"2026-08-09T12:00:00Z","message":"Minutes: planning\n\nbody","files_changed":null,"insertions":null,"deletions":null},{"author":"slivingdoc","created":"2026-08-09T12:00:00Z","message":"old [2J spoof","files_changed":1,"insertions":0,"deletions":0}],"has_more":true}` + "\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if err := ReportLogJSON(&out, tc.h, "/work/notes"); err != nil {
				t.Fatalf("ReportLogJSON() = %v", err)
			}
			if got := out.String(); got != tc.want {
				t.Fatalf("log JSON = %q, want %q", got, tc.want)
			}
			assertOneJSONRecord(t, out.Bytes(), []string{"type", "schema_version", "path", "entries", "has_more"})
		})
	}
}

// TestQueryJSONWriteFailure proves no presenter claims success after a failed
// write or an encoding it cannot produce.
func TestQueryJSONWriteFailure(t *testing.T) {
	t.Parallel()
	want := io.ErrClosedPipe
	if err := ReportStatusJSON(refusedWriter{}, notebook.Status{}, "/n", "bucket b"); !errors.Is(err, want) {
		t.Fatalf("ReportStatusJSON(failing writer) = %v, want %v", err, want)
	}
	if err := ReportLogJSON(refusedWriter{}, notebook.History{}, "/n"); !errors.Is(err, want) {
		t.Fatalf("ReportLogJSON(failing writer) = %v, want %v", err, want)
	}
}

func TestReportOperationJSONCarriesTheMCPShapeUnderItsHeader(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	result := notebook.Result{Generation: 7, Stat: git.DiffStat{
		Files:      []git.FileStat{{Path: "README.md", Insertions: 2, Deletions: 1}},
		Insertions: 2,
		Deletions:  1,
	}}
	if err := ReportOperationJSON(&out, OperationCommit, result, "/work/notes", []string{"docs"}, []string{"src"}); err != nil {
		t.Fatalf("ReportOperationJSON() = %v", err)
	}
	want := `{"type":"commit","schema_version":1,"code":"OK","path":"/work/notes","generation":7,"materialized":false,"filesChanged":1,"insertions":2,"deletions":1,"files":[{"path":"README.md","insertions":2,"deletions":1}],"readOnly":["docs"],"writable":["src"]}` + "\n"
	if out.String() != want {
		t.Fatalf("operation JSON = %q, want %q", out.String(), want)
	}
}

type refusedWriter struct{}

func (refusedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// assertOneJSONRecord proves the bytes are exactly one JSON object and one
// newline, with no raw control character or escape sequence, carrying exactly
// the documented field names.
func assertOneJSONRecord(t *testing.T, data []byte, fields []string) {
	t.Helper()
	if bytes.Count(data, []byte("\n")) != 1 || len(data) == 0 || data[len(data)-1] != '\n' {
		t.Fatalf("record = %q, want one line ending in one newline", data)
	}
	for _, b := range data[:len(data)-1] {
		if b < 0x20 {
			t.Fatalf("record %q holds the raw control byte %#x", data, b)
		}
	}
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("record %q is not one JSON object: %v", data, err)
	}
	got := make([]string, 0, len(record))
	for name := range record {
		got = append(got, name)
	}
	sort.Strings(got)
	want := append([]string(nil), fields...)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("record fields = %v, want %v", got, want)
	}
}

func TestReportStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		st   notebook.Status
		want []string
	}{
		{"not pulled", notebook.Status{}, []string{"/n  space s\n", "not pulled yet"}},
		{"clean", notebook.Status{Generation: 3, Pulled: true}, []string{"generation 3\n", "no local changes\n"}},
		{"recovery", notebook.Status{Generation: 3, Pulled: true, RecoveryRequired: true}, []string{"recovery required"}},
		{"changes", notebook.Status{Generation: 1, Pulled: true, Changes: []notebook.Change{
			{Path: "a.md", Kind: notebook.ChangeModified, Insertions: 2, Deletions: 1},
			{Path: "b.md", Kind: notebook.ChangeAdded, Insertions: 1},
		}}, []string{"  modified  a.md  +2 -1\n", "  added     b.md  +1\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if err := ReportStatus(&out, tt.st, nil, "/n", "space s", "--space", nil, []string{"docs"}, nil); err != nil {
				t.Fatalf("ReportStatus() = %v", err)
			}
			for _, want := range append(tt.want, "read-only: docs") {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("output = %q, want %q", out.String(), want)
				}
			}
		})
	}
}

func TestReportStatusAndLogErrors(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := ReportStatus(&out, notebook.Status{}, context.Canceled, "/n", "", "", nil, nil, nil); err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("ReportStatus(non-domain) = %v, want the error unchanged", err)
	}
	if err := ReportLog(&out, notebook.History{}, context.Canceled, "/n", nil); err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("ReportLog(non-domain) = %v, want the error unchanged", err)
	}
}

func TestReportLog(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := ReportLog(&out, notebook.History{}, nil, "/n", nil); err != nil || !strings.Contains(out.String(), "no publications yet") {
		t.Fatalf("empty log = %q, %v", out.String(), err)
	}
	out.Reset()
	created := time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC)
	h := notebook.History{Entries: []notebook.LogEntry{
		{Author: "slivingdoc", Created: created, Message: "new\n\nbody", Changed: &notebook.LogChange{Files: 2, Insertions: 5, Deletions: 1}},
		{Author: "slivingdoc", Created: created, Message: "old\x1b[2J\rspoof", Changed: &notebook.LogChange{Files: 1}},
	}, More: true}
	if err := ReportLog(&out, h, nil, "/n", nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  AUTHOR", "  CREATED", "  FILES", "  LINES", "  MESSAGE\n",
		"slivingdoc  2026-08-09 12:00:00Z  2      +5 -1  new …\n",
		"slivingdoc  2026-08-09 12:00:00Z  1      0      old [2J spoof\n",
		"raise --limit",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("log = %q, want %q", out.String(), want)
		}
	}
}

// TestStatusNamesRememberedSource proves the one kind of source the status
// report explains: a target the directory itself remembered gets a trailer
// naming where it came from, so an operator who moved a directory reads why it
// talks to that space or bucket.
func TestStatusNamesRememberedSource(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, target, source, want string
	}{
		{name: "a hosted record", target: "space notes", source: rememberedSource, want: "space: " + rememberedSource},
		{name: "an S3 record", target: "bucket notes", source: rememberedBucketSource, want: "bucket: " + rememberedBucketSource},
	} {
		t.Run(row.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := ReportStatus(&out, notebook.Status{Generation: 2, Pulled: true}, nil, "/n", row.target, row.source, nil, nil, nil); err != nil {
				t.Fatalf("ReportStatus() = %v", err)
			}
			want := "/n  " + row.target + "\n" + row.want + "\ngeneration 2\n"
			if !strings.HasPrefix(out.String(), want) {
				t.Fatalf("status = %q, want it to start with %q", out.String(), want)
			}
		})
	}
}

// TestStatusOmitsSourceForExplicitChoices proves every other source keeps
// today's report: a source the operator set by hand needs no explanation,
// and an S3 process that named no bucket has none to name.
func TestStatusOmitsSourceForExplicitChoices(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"--space", "--bucket", bucketEnv, spaceEnv, "default space", "token", defaultBucketSource, bucketNone.String()} {
		var out bytes.Buffer
		if err := ReportStatus(&out, notebook.Status{Generation: 1, Pulled: true}, nil, "/n", "bucket b", source, nil, nil, nil); err != nil {
			t.Fatalf("ReportStatus(%s) = %v", source, err)
		}
		if strings.Contains(out.String(), "space: ") || strings.Contains(out.String(), "bucket: ") {
			t.Fatalf("status with the %s source = %q, want no source trailer", source, out.String())
		}
	}
}

// TestStatusTrailerIsPlainOffATTY proves the trailer obeys the colour rule
// of every other line of the report: a pipe sees the words alone, so no
// escape sequence reaches a script. The style is chosen once from the
// stream, so a buffer and a NO_COLOR environment render plain alike.
func TestStatusTrailerIsPlainOffATTY(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := ReportStatus(&out, notebook.Status{}, nil, "/n", "space notes", rememberedSource, []string{"NO_COLOR=1"}, nil, nil); err != nil {
		t.Fatalf("ReportStatus() = %v", err)
	}
	got := out.String()
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("status on a plain stream = %q, want no ANSI escape", got)
	}
	if !strings.Contains(got, "space: "+rememberedSource+"\n") {
		t.Fatalf("status on a plain stream = %q, want the trailer in plain words", got)
	}
}

// TestLogNeverNamesTheAssociation proves log names no source: its report
// has no line that could carry one, so neither the space nor the store
// reaches it.
func TestLogNeverNamesTheAssociation(t *testing.T) {
	t.Parallel()
	for _, h := range []notebook.History{
		{},
		{Entries: []notebook.LogEntry{{Author: "slivingdoc", Message: "the first note"}}, More: true},
	} {
		var out bytes.Buffer
		if err := ReportLog(&out, h, nil, "/n", nil); err != nil {
			t.Fatalf("ReportLog() = %v", err)
		}
		if strings.Contains(out.String(), "space") {
			t.Fatalf("log = %q, want no space named", out.String())
		}
	}
}
