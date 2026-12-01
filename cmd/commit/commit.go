// Package commit is the slivingdoc commit command: one direct human-facing
// invocation of the notes_commit operation. It resolves the same
// configuration as serve, performs the same startup refusals (pinned
// engine, S3 compatibility probe), publishes the caller's changes at the
// requested directory, and prints the candid result.
package commit

import (
	"context"
	"errors"
	"flag"
	"io"

	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/git"
	"github.com/baalimago/slivingdoc/internal/notebook"
)

type command struct {
	engine     git.Engine
	opts       app.ProcessOptions
	flags      *app.Flags
	flagset    *flag.FlagSet
	path       string
	message    string
	messageSet bool
	runtime    *app.Runtime
}

// Command returns the commit command over the given native engine and
// process environment. Nil option fields take the production defaults.
func Command(engine git.Engine, opts app.ProcessOptions) *command {
	fs := flag.NewFlagSet("commit", flag.ContinueOnError)
	// Diagnostics are formatted by this process, not by the flag package.
	fs.SetOutput(io.Discard)
	flags := app.NewFlags()
	flags.Bind(fs)
	c := &command{engine: engine, opts: opts, flags: flags, flagset: fs}
	setMessage := func(s string) error {
		c.message = s
		c.messageSet = true
		return nil
	}
	fs.Func("m", "commit message (required)", setMessage)
	fs.Func("message", "commit message (required)", setMessage)
	return c
}

func (c *command) Flagset() *flag.FlagSet { return c.flagset }

func (c *command) Describe() string {
	return "publish the changes at a notebook directory"
}

func (c *command) Help() string { return helpText }

// Setup resolves the notebook path and message arguments, then performs
// the same startup refusal surface as serve: configuration resolution, the
// pinned-version engine check, and the S3 compatibility probe. The
// argument refusals come first, so a bad command line touches no
// dependency.
func (c *command) Setup(context.Context) error {
	path, err := app.OperationPath(c.flagset, c.opts.Cwd)
	if err != nil {
		return app.Prefixed("commit", err)
	}
	if !c.messageSet {
		return app.Refuse("commit: a message is required: -m <message>")
	}
	runtime, err := app.Setup(c.engine, c.flags, c.opts.WithAssociation(path))
	if err != nil {
		return err
	}
	c.path = path
	c.runtime = runtime
	return nil
}

// Run commits the notebook once and prints the unified result report: the
// OK-prefixed success report with the generation and the published-increment
// diffstat on success, the coloured category report otherwise. A domain
// error returns its terse category, so the router exits nonzero.
func (c *command) Run(ctx context.Context) error {
	if c.runtime == nil {
		return errors.New("commit: Setup must run before Run")
	}
	defer c.runtime.Close()
	path := c.path
	if path == "" {
		path = c.runtime.NotebookDirectory()
	}
	if err := c.runtime.AskForSecret(ctx); err != nil {
		if app.JSONOutput(c.opts) {
			return err
		}
		return app.Report(c.opts.Out(), notebook.Result{}, err, path, c.opts.Env, c.runtime.ReadOnlyPaths(), c.runtime.WritablePaths())
	}
	if app.JSONOutput(c.opts) {
		result, err := c.runtime.Commit(ctx, path, c.message)
		if err != nil {
			return err
		}
		return app.ReportOperationJSON(c.opts.Out(), app.OperationCommit, result, path, c.runtime.ReadOnlyPaths(), c.runtime.WritablePaths())
	}
	result, err := c.runtime.WithProgress("Publishing", path, func() (notebook.Result, error) {
		return c.runtime.Commit(ctx, path, c.message)
	})
	return app.Report(c.opts.Out(), result, err, path, c.opts.Env, c.runtime.ReadOnlyPaths(), c.runtime.WritablePaths())
}

const helpText = `slivingdoc commit - publish the changes at a notebook directory

Usage:
  slivingdoc commit [flags] -m <message> [path]

[path] is the notebook directory of an earlier 'slivingdoc pull' and
defaults to the workspace root, which is the working directory unless
--workspace-root says otherwise. A bare command standing inside a notebook
uses the nearest directory above it that remembers one, so running it
anywhere in the notebook is enough; the home directory and the filesystem
root are only used when they are named. A relative path resolves against the
working directory; the resolved path must stay at or below the workspace
root. Concurrent non-conflicting
changes are incorporated; a conflict rewrites the files with visible
markers and reports every conflicted range.

  -m, --message string          commit message (required): non-blank UTF-8
                                without U+0000, at most 16,384 bytes

Prints the unified result report on stdout. Success shows the OK status
token, the accepted remote generation, one line per changed file with its
insertion and deletion counts, and the totals trailer, plus a
'writable: <entries>' trailer naming this process's configured
--writable-paths set and a 'read-only: <entries>' trailer naming its
--read-only-paths set, each when it is non-empty, followed by a
'path-rule: longest match decides' trailer when both sets are configured,
and exits zero. A domain
error shows the status line (the code, a middle dot, and the reason token),
the message, one line per file with its reason and one-based inclusive line
ranges when present, a 'next:' line naming the caller's next step, the
retryable verdict, and the same trailers when configured, and
exits nonzero. With -json, success writes the commit record as one JSONL
object, carrying the MCP operation result under its own type and
schema_version; no passphrase prompt and no progress line are written, and
failures write the normalized JSON error record. Colour is presentation-only: it
appears only on a real terminal, and any non-empty NO_COLOR disables it.

An encrypted notebook resolves its passphrase or recovery code from
SLIVINGDOC_PASSPHRASE, the envfile named by SLIVINGDOC_PASSPHRASE_FILE, or the
stored key record; when none of those supplies one, this command asks on the
terminal, and the answer stays in memory for this run.

Flags take precedence over environment variables, which override defaults.
An explicitly empty flag value does not fall back to an environment value.
A notebook directory that already pulled a notebook remembers its target,
hosted or S3, so committing there needs no target flag; a flag or a
slivingdoc variable still wins for one run and changes nothing recorded.

` + app.FlagReference
