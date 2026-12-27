package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/tui"
)

func logLayoutEntries() []notebook.LogEntry {
	return []notebook.LogEntry{{
		Author:  "slivingdoc",
		Created: time.Date(2026, 8, 9, 12, 0, 0, 0, time.UTC),
		Message: "a deliberately long publication message that runs past the terminal edge",
		Changed: &notebook.LogChange{Files: 12, Insertions: 34, Deletions: 56},
	}}
}

func TestLogLayoutDropsColumnsAsTheWidthNarrows(t *testing.T) {
	t.Parallel()
	entries := logLayoutEntries()
	for _, tc := range []struct {
		width int
		want  []string
	}{
		{width: 0, want: []string{"AUTHOR", "CREATED", "FILES", "LINES"}},
		{width: 80, want: []string{"AUTHOR", "CREATED", "FILES", "LINES"}},
		{width: 70, want: []string{"AUTHOR", "CREATED", "FILES"}},
		{width: 60, want: []string{"AUTHOR", "CREATED"}},
		{width: 50, want: []string{"CREATED"}},
		{width: 20, want: nil},
	} {
		t.Run(fmt.Sprintf("width %d", tc.width), func(t *testing.T) {
			t.Parallel()
			layout := newLogLayout(entries, tc.width)
			p := tui.New(tui.Styled, tui.Basic)
			header := layout.header(p)
			for _, col := range []string{"AUTHOR", "FILES", "LINES"} {
				if got, want := strings.Contains(header, col), slices.Contains(tc.want, col); got != want {
					t.Fatalf("width %d header = %q, want %s = %v", tc.width, header, col, want)
				}
			}
			if got := strings.Contains(header, "CREATED"); got != slices.Contains(tc.want, "CREATED") {
				t.Fatalf("width %d header = %q, want CREATED = %v", tc.width, header, slices.Contains(tc.want, "CREATED"))
			}
			if !strings.Contains(header, "MESSAGE") {
				t.Fatalf("width %d header = %q, want MESSAGE", tc.width, header)
			}
			if tc.width == 0 {
				return
			}
			row := layout.row(p, entries[0])
			for _, line := range []string{header, row} {
				plain := escape.ReplaceAllString(line, "")
				if n := utf8.RuneCountInString(strings.TrimSuffix(plain, "\n")); n > tc.width {
					t.Fatalf("width %d line is %d columns: %q", tc.width, n, plain)
				}
			}
		})
	}
}

func TestLogLayoutCutsTheMessageAtTheTerminalEdge(t *testing.T) {
	t.Parallel()
	entries := logLayoutEntries()
	layout := newLogLayout(entries, 80)
	row := layout.row(tui.Style{}, entries[0])
	if !strings.HasSuffix(strings.TrimSuffix(row, "\n"), "…") {
		t.Fatalf("row = %q, want the cut message to end with an ellipsis", row)
	}
	if got := utf8.RuneCountInString(strings.TrimSuffix(row, "\n")); got > 80 {
		t.Fatalf("row is %d columns, want at most 80", got)
	}
}

func TestLogLayoutShowsUnknownChangeSummaryAsDash(t *testing.T) {
	t.Parallel()
	entries := []notebook.LogEntry{{Author: "slivingdoc", Message: "knot of history"}}
	row := newLogLayout(entries, 0).row(tui.Style{}, entries[0])
	if !strings.Contains(row, "  -") {
		t.Fatalf("row = %q, want a dash for unknown publication changes", row)
	}
}

func TestLogLayoutColoursLineCounts(t *testing.T) {
	t.Parallel()
	entry := logLayoutEntries()[0]
	layout := newLogLayout([]notebook.LogEntry{entry}, 0)
	row := layout.row(tui.New(tui.Styled, tui.Basic), entry)
	for _, want := range []string{"\x1b[32m+34\x1b[0m", "\x1b[31m-56\x1b[0m"} {
		if !strings.Contains(row, want) {
			t.Fatalf("styled row = %q, want %q", row, want)
		}
	}
	if got := layout.row(tui.Style{}, entry); strings.Contains(got, "\x1b") {
		t.Fatalf("plain row = %q, want no escape sequence", got)
	}
}
