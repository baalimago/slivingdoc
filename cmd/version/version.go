// Package version prints the slivingdoc release version.
//
// It does not use the boilerplate version command: the npm launcher and the
// release smoke test read exactly one line, "slivingdoc <version>", from
// stdout, and the shared command decorates its output and reports the Go
// build info as well.
package version

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/baalimago/slivingdoc/internal/app"
)

type command struct {
	out  io.Writer
	json bool
}

// Command returns the version command over the process options, so it also
// knows whether the router selected JSONL output. A nil Stdout is os.Stdout.
func Command(opts app.ProcessOptions) *command {
	out := opts.Stdout
	if out == nil {
		out = os.Stdout
	}
	return &command{out: out, json: app.JSONOutput(opts)}
}

func (c *command) Flagset() *flag.FlagSet {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func (c *command) Describe() string { return "print the slivingdoc version" }

func (c *command) Help() string {
	return "print the slivingdoc version and exit; with -json, one version record"
}

// Setup touches no startup dependency: the version must be readable without
// a native engine, a bucket, or a reachable store.
func (c *command) Setup(context.Context) error { return nil }

func (c *command) Run(context.Context) error {
	if c.json {
		return ReportVersionJSON(c.out, app.Version)
	}
	_, err := fmt.Fprintf(c.out, "slivingdoc %s\n", app.Version)
	return err
}

// versionResult is the version query result: the one fact this command holds
// and nothing else (J2, J3).
type versionResult struct {
	Type          string `json:"type"`
	SchemaVersion int    `json:"schema_version"`
	Version       string `json:"version"`
}

// ReportVersionJSON writes the version query result, or the error of writing
// it. It reads nothing but its argument, so no setup, storage, or
// configuration is touched (J2, J3).
func ReportVersionJSON(out io.Writer, version string) error {
	return app.WriteJSONLine(out, versionResult{Type: "version", SchemaVersion: 1, Version: version})
}
