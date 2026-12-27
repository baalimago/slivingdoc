// Package log is the slivingdoc log command: the recent publications a
// notebook directory has accepted.
package log

import (
	"context"
	"errors"
	"flag"
	"io"

	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/git"
)

// DefaultLimit is how many publications log shows unless --limit says otherwise.
const DefaultLimit = 20

type command struct {
	engine  git.Engine
	opts    app.ProcessOptions
	flags   *app.Flags
	flagset *flag.FlagSet
	limit   int
	path    string
	runtime *app.Runtime
}

// Command returns the log command over the given native engine and
// process environment.
func Command(engine git.Engine, opts app.ProcessOptions) *command {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flags := app.NewFlags()
	flags.Bind(fs)
	c := &command{engine: engine, opts: opts, flags: flags, flagset: fs}
	fs.IntVar(&c.limit, "limit", DefaultLimit, "how many publications to show")
	return c
}

func (c *command) Flagset() *flag.FlagSet { return c.flagset }

func (c *command) Describe() string { return "list the recent publications of a notebook" }

func (c *command) Help() string { return helpText }

// Setup resolves the path argument, then the same startup as pull.
func (c *command) Setup(context.Context) error {
	if c.limit < 1 {
		return app.Refuse("log: --limit must be at least 1, got %d", c.limit)
	}
	path, runtime, err := app.OperationSetup("log", c.flagset, c.engine, c.flags, c.opts)
	if err != nil {
		return err
	}
	c.path = path
	c.runtime = runtime
	return nil
}

// Run prints the publications, newest first.
func (c *command) Run(ctx context.Context) error {
	if c.runtime == nil {
		return errors.New("log: Setup must run before Run")
	}
	defer c.runtime.Close()
	path := c.path
	if path == "" {
		path = c.runtime.NotebookDirectory()
	}
	h, err := c.runtime.Log(ctx, path, c.limit)
	if app.JSONOutput(c.opts) {
		if err != nil {
			// The router projects the normalized error record; a presenter
			// never writes a partial result and never marshals a cause.
			return err
		}
		return app.ReportLogJSON(c.opts.Out(), h, path)
	}
	return app.ReportLog(c.opts.Out(), h, err, path, c.opts.Env)
}

const helpText = `slivingdoc log - list the recent publications of a notebook

Usage:
  slivingdoc log [flags] [path]

[path] is the notebook directory and defaults to the workspace root, or to
the nearest directory above the working directory that remembers a notebook.
Prints the accepted publications this machine holds, newest first, with
author, creation time (UTC), changed files, line counts and message.
Columns adapt to the terminal width. History older than a checkpoint may
not be held here; log says when older publications exist.

  --limit int    how many publications to show (default 20)

A notebook directory that already pulled a notebook remembers its target,
hosted or S3, so log there needs no target flag.

With -json, prints one {"type":"log","schema_version":1,...} record on
stdout instead of this report; 'slivingdoc -h' names every command that
takes -json.

Takes the same flags as pull.

` + app.FlagReference
