package log

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/git2"
	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/storage"
	"github.com/baalimago/slivingdoc/internal/storage/fake"
)

func options(t *testing.T) (app.ProcessOptions, *bytes.Buffer, []string) {
	t.Helper()
	root := t.TempDir()
	out := &bytes.Buffer{}
	opts := app.ProcessOptions{
		Env: []string{}, Cwd: root, CacheDir: t.TempDir(), Stdout: out, Stderr: &bytes.Buffer{},
		Signals: make(chan os.Signal, 1),
		StoreFactory: func(context.Context, app.ServiceConfig) (storage.ObjectStore, error) {
			return fake.New("p"), nil
		},
	}
	return opts, out, []string{"--bucket", "b", "--prefix", "p", "--workspace-root", root, "--private-root", t.TempDir()}
}

func TestRunWithoutSetupFails(t *testing.T) {
	t.Parallel()
	opts, _, _ := options(t)
	if err := Command(git2.New(), opts).Run(context.Background()); err == nil {
		t.Fatal("Run() before Setup = nil, want an error")
	}
}

func TestPrintsForAnUnpulledDirectory(t *testing.T) {
	t.Parallel()
	opts, out, args := options(t)
	c := Command(git2.New(), opts)
	if err := c.Flagset().Parse(append(args, "notes")); err != nil {
		t.Fatal(err)
	}
	if err := c.Setup(context.Background()); err != nil {
		t.Fatalf("Setup() = %v", err)
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if !strings.Contains(out.String(), "notes") || !strings.Contains(out.String(), "pull") {
		t.Fatalf("stdout = %q, want the path and a pointer to pull", out.String())
	}
}

func TestSetupRefusesALimitBelowOne(t *testing.T) {
	t.Parallel()
	opts, _, args := options(t)
	c := Command(git2.New(), opts)
	if err := c.Flagset().Parse(append(args, "--limit", "0")); err != nil {
		t.Fatal(err)
	}
	if err := c.Setup(context.Background()); err == nil || !strings.Contains(err.Error(), "--limit must be at least 1") {
		t.Fatalf("Setup() = %v, want a limit refusal", err)
	}
}

// TestLogJSONRecord proves the JSON log query end to end: one compact log
// record with an empty entries array, never the text report.
func TestLogJSONRecord(t *testing.T) {
	t.Parallel()
	opts, out, args := options(t)
	opts.Output = 1
	errOut := &bytes.Buffer{}
	opts.Stderr = errOut
	c := Command(git2.New(), opts)
	if err := c.Flagset().Parse(append(args, "notes")); err != nil {
		t.Fatal(err)
	}
	if err := c.Setup(context.Background()); err != nil {
		t.Fatalf("Setup() = %v", err)
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr = %q, want no raw logger line in JSONL mode", errOut.String())
	}
	data := out.Bytes()
	if bytes.Contains(data, []byte("\x1b")) || bytes.Count(data, []byte("\n")) != 1 {
		t.Fatalf("stdout = %q, want one JSON line and no escape", data)
	}
	var record struct {
		Type          string          `json:"type"`
		SchemaVersion int             `json:"schema_version"`
		Path          string          `json:"path"`
		Entries       json.RawMessage `json:"entries"`
		HasMore       bool            `json:"has_more"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("stdout %q is not one log record: %v", data, err)
	}
	if record.Type != "log" || record.SchemaVersion != 1 {
		t.Fatalf("record = %+v, want a versioned log record", record)
	}
	if !strings.HasSuffix(record.Path, "/notes") || record.HasMore {
		t.Fatalf("record = %+v, want the addressed directory and no older publications", record)
	}
	if string(record.Entries) != "[]" {
		t.Fatalf("entries = %s, want the empty array", record.Entries)
	}
}

// TestLogJSONRefusal proves a domain refusal keeps the phase-1 normalized
// error projection: the command returns the domain error and writes no
// record, so no wrapped cause can be marshalled.
func TestLogJSONRefusal(t *testing.T) {
	t.Parallel()
	opts, out, args := options(t)
	opts.Output = 1

	// The limit refusal is declared with app.Refuse, so the router writes the
	// authored line as the record's message instead of the placeholder (J8).
	refused := Command(git2.New(), opts)
	if err := refused.Flagset().Parse(append(args, "--limit", "0")); err != nil {
		t.Fatal(err)
	}
	err := refused.Setup(context.Background())
	if message, declared := app.RefusalMessage(err); !declared || message != "log: --limit must be at least 1, got 0" {
		t.Fatalf("Setup() = %v, want the declared limit refusal", err)
	}

	c := Command(git2.New(), opts)
	if err := c.Flagset().Parse(append(args, "notes")); err != nil {
		t.Fatal(err)
	}
	if err := c.Setup(context.Background()); err != nil {
		t.Fatalf("Setup() = %v", err)
	}
	// Setup refuses a limit below one first, so the domain refusal of the
	// history read is provoked after it.
	c.limit = 0
	err = c.Run(context.Background())
	if err == nil {
		t.Fatal("Run() = nil, want the domain refusal")
	}
	if _, ok := errors.AsType[*notebook.Error](err); !ok {
		t.Fatalf("Run() = %v, want a domain error the router can normalize", err)
	}
	if out.Len() != 0 {
		t.Fatalf("stdout = %q, want no record after a refusal", out.String())
	}
}
