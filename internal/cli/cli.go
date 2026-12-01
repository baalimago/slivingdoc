// Package cli is the slivingdoc command surface: the command map, the
// usage text, and the router entry point. It exists so the process body and
// the black-box process scenarios route through exactly the same commands;
// a second copy of the map in either place can drift from the other.
package cli

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/baalimago/go_away_boilerplate/pkg/cmd"

	"github.com/baalimago/slivingdoc/cmd/commit"
	"github.com/baalimago/slivingdoc/cmd/encrypt"
	logcmd "github.com/baalimago/slivingdoc/cmd/log"
	"github.com/baalimago/slivingdoc/cmd/login"
	"github.com/baalimago/slivingdoc/cmd/pull"
	"github.com/baalimago/slivingdoc/cmd/serve"
	"github.com/baalimago/slivingdoc/cmd/status"
	"github.com/baalimago/slivingdoc/cmd/version"
	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/git"
	"github.com/baalimago/slivingdoc/internal/tui"
)

// OutputMode is the process-wide output format selected by the router.
type OutputMode int

const (
	OutputText OutputMode = iota
	OutputJSON
)

// Usage is the router help. The %v is the command description table.
const Usage = `slivingdoc - shared UTF-8 text notebook over MCP stdio

Many agents edit one notebook directory; slivingdoc merges concurrent
changes and resolves conflicts with visible text markers, over an
S3-compatible bucket.

Commands:
%v
Run 'slivingdoc serve -h' for the full flag and environment reference.

Humans sync the shared directory directly with 'slivingdoc pull <path>'
and 'slivingdoc commit <path> -m <message>'; 'slivingdoc status' shows what
changed locally and 'slivingdoc log' the recent publications.

For hosted storage, 'slivingdoc login' logs in to your account through the
browser, so serve, pull and commit need no SLIVINGDOC_TOKEN; 'slivingdoc
space' lists the login's spaces, 'slivingdoc space <name>' sets the default
one, and 'slivingdoc space new <name>' creates one; --storage
auto|hosted|s3 chooses between a login and S3 explicitly. 'slivingdoc
logout' revokes the login.

Machine-readable output: -json, --json and -json=<bool> turn a supported
command into
JSONL: one JSON object per line, results on stdout and diagnostics on
stderr, each record naming its type and schema_version 1, with no colour,
table, prompt or log record. The queries that take -json are status, log,
version and a space listing (--page N, --page-size N: one-based, 50 rows by
default), which writes one space.list record. pull and commit also write one
pull or commit record, carrying the MCP operation success object's fields,
including generation, materialization and diffstat. serve, login, logout and encrypt refuse -json, because they
speak MCP or ask a person. A failure is one error record whose message is
the one line the command prints without -json, or "command could not be
completed" when the failure carries a cause.

'slivingdoc encrypt init|status|passwd|recovery|rekey' manages the
encryption of a notebook's stored objects; the visible directory, private
state and pack cache stay plaintext.

Logging is configured by the environment; serve, pull, commit, status and log
also take --log-level and --log-timestamp, which override it:
  LOG_LEVEL   per-module levels, for example "cli=warn,mcp=debug,info".
              A bare level is the default; modules are cli, app, mcp, notebook.
  NO_COLOR    any non-empty value disables colour: of log levels and
              of the terminal output (marks, spinners, the home screen).
  DEBUG_PERF  capture CPU, heap, and execution-trace profiles across the
              whole command: 1 writes under the system temporary
              directory, any other value is the base directory itself.`

// Commands is the complete command surface over the given native engine and
// process environment. The engine and the options are injected because the
// process scenarios substitute a deterministic store factory and their own
// streams for the same commands the released binary runs.
func Commands(engine git.Engine, opts app.ProcessOptions) map[string]cmd.Command {
	return map[string]cmd.Command{
		"serve|s":   serve.Command(engine, opts),
		"pull|p":    pull.Command(engine, opts),
		"commit|c":  commit.Command(engine, opts),
		"status":    status.Command(engine, opts),
		"log":       logcmd.Command(engine, opts),
		"login":     login.Command(opts),
		"logout":    login.LogoutCommand(opts),
		"space":     login.SpaceCommand(opts),
		"encrypt":   encrypt.Command(engine, opts),
		"version|v": version.Command(opts),
	}
}

// Run routes args to a command and returns the process exit code.
func Run(ctx context.Context, args []string, engine git.Engine, opts app.ProcessOptions) int {
	return runWith(ctx, args, engine, opts, Commands)
}

// runWith is Run over an injectable command builder. The builder receives the
// resolved options, so a test observes exactly the options the router hands a
// command — the output mode included — instead of rebuilding them itself.
func runWith(ctx context.Context, args []string, engine git.Engine, opts app.ProcessOptions, build func(git.Engine, app.ProcessOptions) map[string]cmd.Command) int {
	opts = withProcessEnv(opts)
	environment := opts.Env
	// The scan runs before the logger and command map used for execution are
	// constructed. A temporary map supplies command flag metadata only.
	formatCommands := build(engine, opts)
	mode, routedArgs, scanErr := scanOutputMode(args[1:], formatCommands)
	args = append([]string{firstArg(args)}, routedArgs...)
	opts.Output = int(mode)
	if scanErr != nil {
		r := newRouter(nil, opts)
		r.mode = mode
		r.jsonFailure("INVALID_ARGUMENT", scanErr.Error(), 1)
		return 1
	}
	commands := build(engine, opts)
	router := newRouter(commands, opts)
	router.mode = mode
	if router.rejectUnsupported(args) {
		return 1
	}
	// Every writer of stderr, the logger included, shares one guard, so
	// a log record never lands on the end of a progress line
	// (architecture/tui.md).
	guard := tui.NewGuard(opts.ErrOut())
	opts.Stderr = guard

	logWriter := io.Writer(guard)
	if mode == OutputJSON {
		// Slog's text records are not part of the JSONL interface. Router-owned
		// diagnostics are emitted below as normalized records instead.
		logWriter = io.Discard
	}
	logger, levelErr := app.NewLogger(environment, logWriter)
	slog.SetDefault(logger)
	opts.Logger = logger
	// The executing map is built from the resolved options, so every command
	// hands the runtime the logger and the guarded stderr of this mode. A map
	// built before the logger existed would give the command a nil logger,
	// which app.setup would rebuild over stderr, bypassing the JSON sink
	// (README J1).
	commands = build(engine, opts)

	log := app.Module(logger, app.ModuleCLI)
	if levelErr != nil {
		switch {
		case mode != OutputJSON:
			log.Warn("falling back to the default log level", "error", levelErr)
		// A successful version query is the one JSON result that carries no
		// diagnostics (README, `slivingdoc -json version`), so a malformed
		// LOG_LEVEL stays silent for it; a version invocation the router
		// refuses before the presenter, and every other query, keeps the
		// normalized warning.
		case !router.versionQuerySucceeds(args):
			if !router.warning("INVALID_LOG_LEVEL", "falling back to the default log level") {
				return 1
			}
		}
	}
	log.Debug("routing command", "args", args[1:])

	// The capture brackets the whole command — startup refusals, the
	// native engine, the operation, and shutdown — because a slow pull is
	// diagnosed end to end, not from the operation alone.
	stopPerf := app.StartPerf(environment, log)
	router = newRouter(commands, opts)
	router.mode = mode
	code := router.run(ctx, args)
	if router.outputWriteFailed() {
		code = 1
	}
	stopPerf()
	log.Debug("command finished", "exit", code)
	return code
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return "slivingdoc"
	}
	return args[0]
}

// withProcessEnv resolves a nil Env to the process environment and stores
// it in the options, so every command — and the report colour gate behind
// it, which reads NO_COLOR from Env — sees the same environment the router
// read.
func withProcessEnv(opts app.ProcessOptions) app.ProcessOptions {
	if opts.Env == nil {
		opts.Env = os.Environ()
	}
	return opts
}
