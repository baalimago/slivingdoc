package status

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

// TestStatusJSONRecord proves the JSON status query end to end: one compact
// status record with an empty changes array, never the text report.
func TestStatusJSONRecord(t *testing.T) {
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
		Target        string          `json:"target"`
		Generation    uint64          `json:"generation"`
		Pulled        bool            `json:"pulled"`
		Recovery      bool            `json:"recovery_required"`
		Changes       json.RawMessage `json:"changes"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("stdout %q is not one status record: %v", data, err)
	}
	if record.Type != "status" || record.SchemaVersion != 1 || record.Target == "" {
		t.Fatalf("record = %+v, want a versioned status record", record)
	}
	if !strings.HasSuffix(record.Path, "/notes") {
		t.Fatalf("path = %q, want the addressed directory", record.Path)
	}
	if record.Pulled || record.Generation != 0 || record.Recovery {
		t.Fatalf("record = %+v, want an unpulled, clean, non-recovery status", record)
	}
	if string(record.Changes) != "[]" {
		t.Fatalf("changes = %s, want the empty array", record.Changes)
	}
}

// TestStatusJSONRefusal proves a domain refusal keeps the phase-1 normalized
// error projection: the command returns the domain error and writes no
// record, so no wrapped cause can be marshalled.
func TestStatusJSONRefusal(t *testing.T) {
	t.Parallel()
	opts, out, args := options(t)
	opts.Output = 1
	c := Command(git2.New(), opts)
	if err := c.Flagset().Parse(append(args, "notes")); err != nil {
		t.Fatal(err)
	}
	if err := c.Setup(context.Background()); err != nil {
		t.Fatalf("Setup() = %v", err)
	}
	// A visible file that is not UTF-8 text is a domain refusal of the
	// snapshot, not a startup failure.
	dir := filepath.Join(opts.Cwd, "notes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.md")
	if err := os.WriteFile(bad, []byte("bad \xff\xfe text"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := c.Run(context.Background())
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
