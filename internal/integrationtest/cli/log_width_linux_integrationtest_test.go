//go:build linux

package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	. "github.com/baalimago/slivingdoc/internal/integrationtest/itest"
)

// TestScenarioCLILogFitsTheTerminalWidth proves the log table adapts to the
// terminal that prints it: a wide terminal shows author, date, file count
// and line changes; a narrow one drops the metadata columns and cuts the
// message to fit instead of wrapping.
func TestScenarioCLILogFitsTheTerminalWidth(t *testing.T) {
	t.Parallel()
	env, root, _ := RealCLIEnv(t, "integrationtest-log-width")
	notes := filepath.Join(root, "notes")
	RunCLIOK(t, "real", env, nil, "pull", notes)
	WriteCLIFile(t, filepath.Join(notes, "a.md"), "one\ntwo\n")
	RunCLIOK(t, "real", env, nil, "commit", notes, "-m", "a deliberately long publication message to fill the row")
	WriteCLIFile(t, filepath.Join(notes, "a.md"), "one\ntwo\nthree\n")
	WriteCLIFile(t, filepath.Join(notes, "b.md"), "b\n")
	RunCLIOK(t, "real", env, nil, "commit", notes, "-m", "second publication")

	code, wide := RunCLIOnTTYSize(t, "real", env, StdoutOnly, TtySize{Cols: 120, Rows: 24}, "log", notes)
	if code != 0 {
		t.Fatalf("log on a 120-column terminal = exit %d; output %q", code, wide)
	}
	plainWide := StripANSI(wide)
	for _, want := range []string{"AUTHOR", "CREATED", "FILES", "LINES", "MESSAGE", "slivingdoc", "+2", "second publication"} {
		if !strings.Contains(plainWide, want) {
			t.Fatalf("wide log = %q, want it to contain %q", plainWide, want)
		}
	}
	assertLogLinesFitWidth(t, plainWide, 120)

	code, narrow := RunCLIOnTTYSize(t, "real", env, StdoutOnly, TtySize{Cols: 42, Rows: 24}, "log", notes)
	if code != 0 {
		t.Fatalf("log on a 42-column terminal = exit %d; output %q", code, narrow)
	}
	plainNarrow := StripANSI(narrow)
	_, table, _ := strings.Cut(plainNarrow, "\n")
	for _, gone := range []string{"AUTHOR", "FILES", "LINES", "slivingdoc"} {
		if strings.Contains(table, gone) {
			t.Fatalf("narrow log = %q, want %q dropped at 42 columns", plainNarrow, gone)
		}
	}
	for _, want := range []string{"CREATED", "MESSAGE", "second publication", "…"} {
		if !strings.Contains(plainNarrow, want) {
			t.Fatalf("narrow log = %q, want it to contain %q", plainNarrow, want)
		}
	}
	assertLogLinesFitWidth(t, plainNarrow, 42)
}

func assertLogLinesFitWidth(t *testing.T, out string, width int) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for _, line := range lines[1:] {
		if n := utf8.RuneCountInString(line); n > width {
			t.Fatalf("log line is %d columns on a %d-column terminal: %q", n, width, line)
		}
	}
}
