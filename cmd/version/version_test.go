package version

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/storage"
)

// TestVersionJSON proves ReportVersionJSON.1: the JSON version command writes
// one version record and nothing else, without setup or storage access.
func TestVersionJSON(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	opts := app.ProcessOptions{
		Output: 1, Stdout: &out, Env: []string{}, Cwd: "/nonexistent/slivingdoc",
		StoreFactory: func(context.Context, app.ServiceConfig) (storage.ObjectStore, error) {
			t.Error("the version command built a store")
			return nil, errors.New("no store")
		},
	}
	c := Command(opts)
	if err := c.Setup(context.Background()); err != nil {
		t.Fatalf("Setup() = %v", err)
	}
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	want := `{"type":"version","schema_version":1,"version":"` + app.Version + `"}` + "\n"
	if out.String() != want {
		t.Fatalf("JSON version = %q, want %q", out.String(), want)
	}
}

// TestVersionText proves J7: without JSON mode the command prints exactly the
// one line the npm launcher and the release smoke test read.
func TestVersionText(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	c := Command(app.ProcessOptions{Stdout: &out})
	if err := c.Run(context.Background()); err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if want := "slivingdoc " + app.Version + "\n"; out.String() != want {
		t.Fatalf("text version = %q, want %q", out.String(), want)
	}
}

// TestReportVersionJSONWriteFailure proves the presenter returns the write
// error instead of claiming the record was written.
func TestReportVersionJSONWriteFailure(t *testing.T) {
	t.Parallel()
	if err := ReportVersionJSON(closedWriter{}, "1.2.3"); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("ReportVersionJSON() = %v, want %v", err, io.ErrClosedPipe)
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
