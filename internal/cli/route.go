package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/baalimago/go_away_boilerplate/pkg/cmd"

	"github.com/baalimago/slivingdoc/internal/app"
	"github.com/baalimago/slivingdoc/internal/tui"
)

// router routes one command line over the command map and owns every line
// it prints itself: the home screen, the usage, a command's help, and the
// one-line error of a refused or failed command (architecture/tui.md).
type router struct {
	commands map[string]cmd.Command
	opts     app.ProcessOptions
	stdout   io.Writer
	stderr   io.Writer
	// out and err are the styles of stdout and stderr.
	out          tui.Style
	err          tui.Style
	mode         OutputMode
	outputFailed *bool
}

type jsonError struct {
	Type          string `json:"type"`
	SchemaVersion int    `json:"schema_version"`
	Code          string `json:"code"`
	Message       string `json:"message"`
	ExitCode      int    `json:"exit_code"`
}

func newJSONError(code, message string, exitCode int) jsonError {
	return jsonError{Type: "error", SchemaVersion: 1, Code: code, Message: strings.ReplaceAll(message, "\n", " "), ExitCode: exitCode}
}

// commandPlaceholder is the record message of a failure that carries a cause
// or is otherwise unclassified: it says the command failed and nothing the
// cause held (J8).
const commandPlaceholder = "command could not be completed"

// collectValueFlags adds every flag of fs that consumes a following value;
// a boolean flag never does.
func collectValueFlags(values map[string]bool, fs *flag.FlagSet) {
	if fs == nil {
		return
	}
	fs.VisitAll(func(f *flag.Flag) {
		if boolFlag, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && boolFlag.IsBoolFlag() {
			return
		}
		values[f.Name] = true
	})
}

// scanOutputMode mirrors clai's flag scan: -json is recognized before the
// command and among command flags before the first positional argument. The
// original location of every other argument is retained.
func scanOutputMode(args []string, commands map[string]cmd.Command) (OutputMode, []string, error) {
	valueFlags := map[string]bool{}
	for _, command := range commands {
		collectValueFlags(valueFlags, command.Flagset())
	}

	mode := OutputText
	filtered := make([]string, 0, len(args))
	commandSeen := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || arg == "-" || !strings.HasPrefix(arg, "-") {
			if commandSeen || arg == "--" || arg == "-" {
				return mode, append(filtered, args[i:]...), nil
			}
			commandSeen = true
			filtered = append(filtered, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if name == "-json" || name == "--json" {
			if !hasValue {
				mode = OutputJSON
			} else {
				on, err := strconv.ParseBool(value)
				if err != nil {
					return OutputJSON, filtered, errors.New("invalid boolean value for -json")
				}
				if on {
					mode = OutputJSON
				} else {
					mode = OutputText
				}
			}
			continue
		}
		filtered = append(filtered, arg)
		flagName := strings.TrimLeft(name, "-")
		if !hasValue && valueFlags[flagName] && i+1 < len(args) {
			i++
			filtered = append(filtered, args[i])
		}
	}
	return mode, filtered, nil
}

func newRouter(commands map[string]cmd.Command, opts app.ProcessOptions) router {
	stderr := opts.ErrOut()
	getenv := app.EnvLookup(opts.Env)
	return router{
		commands: commands, opts: opts, stdout: opts.Out(), stderr: stderr,
		out: tui.Detect(opts.Out(), getenv), err: tui.Detect(stderr, getenv), outputFailed: new(bool),
	}
}

// run parses args (the program name first), then calls the command's
// Setup and Run, and returns the exit code: 0 on success and for help, 1
// for everything else.
func (r router) run(ctx context.Context, args []string) int {
	rest := args[1:]
	idx := slices.IndexFunc(rest, func(a string) bool { return !strings.HasPrefix(a, "-") })
	if idx < 0 {
		if len(rest) > 0 && slices.ContainsFunc(rest, isHelpFlag) {
			if r.mode == OutputJSON {
				r.jsonHelp("", fmt.Sprintf(Usage, r.commandTable(tui.New(tui.Plain, tui.Basic))))
			} else {
				r.usage()
			}
			return 0
		}
		if len(rest) == 1 && rest[0] == "--version" {
			command, _ := r.lookup("version")
			if command == nil {
				r.routingFail("COMMAND_UNAVAILABLE", "version command is unavailable", errors.New("--version: the version command is missing"))
				return 1
			}
			if err := command.Run(ctx); err != nil {
				r.commandFail(err)
				return 1
			}
			return 0
		}
		if len(rest) > 0 {
			r.routingFail("INVALID_ARGUMENT", "a command is required before flags", fmt.Errorf("give a command before %s", rest[0]))
		}
		if r.mode == OutputJSON {
			r.jsonHelp("", fmt.Sprintf(Usage, r.commandTable(tui.New(tui.Plain, tui.Basic))))
		} else {
			r.home()
		}
		return 1
	}
	name := rest[idx]
	if name == "help" {
		// "help <command>" is that command's help; "help" alone the usage.
		if len(rest) > idx+1 {
			command, canonical := r.lookup(rest[idx+1])
			if command == nil {
				r.routingFail("UNKNOWN_COMMAND", "unknown command", fmt.Errorf("%q is not a slivingdoc command", rest[idx+1]))
				if r.mode != OutputJSON {
					r.usage()
				}
				return 1
			}
			if r.mode == OutputJSON {
				r.jsonHelp(canonical, command.Help())
			} else {
				r.help(canonical, command.Help())
			}
			return 0
		}
		if r.mode == OutputJSON {
			r.jsonHelp("", fmt.Sprintf(Usage, r.commandTable(tui.New(tui.Plain, tui.Basic))))
		} else {
			r.usage()
		}
		return 0
	}
	command, canonical := r.lookup(name)
	if command == nil {
		r.routingFail("UNKNOWN_COMMAND", "unknown command", fmt.Errorf("%q is not a slivingdoc command", name))
		if r.mode != OutputJSON {
			r.usage()
		}
		return 1
	}
	flags := append(slices.Clone(rest[:idx]), rest[idx+1:]...)
	if r.mode == OutputJSON && !r.jsonCommandAllowed(canonical, flags) {
		r.jsonFailure("UNSUPPORTED_OUTPUT", "-json is supported for query commands and pull or commit", 1)
		return 1
	}
	if err := command.Flagset().Parse(flags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if r.mode == OutputJSON {
				r.jsonHelp(canonical, command.Help())
			} else {
				r.help(canonical, command.Help())
			}
			return 0
		}
		// The parser's text echoes the rejected value and the `-h` hint, which
		// a record never carries; a flag that declared its own rule is named
		// instead (J8).
		message := "invalid command flags"
		if rule, declared := flagRefusal(command.Flagset()); declared {
			message = rule
		}
		r.routingFail("INVALID_ARGUMENT", message, fmt.Errorf("%s: %w; run 'slivingdoc %s -h' for its flags", canonical, err, canonical))
		return 1
	}
	if err := command.Setup(context.Background()); err != nil {
		r.commandFail(err)
		return 1
	}
	if err := command.Run(ctx); err != nil {
		r.commandFail(err)
		return 1
	}
	return 0
}

// rejectUnsupported performs the JSON allowlist check before logger setup or
// command setup, so a refused command cannot emit startup output.
func (r router) rejectUnsupported(args []string) bool {
	if r.mode != OutputJSON || len(args) < 2 {
		return false
	}
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--version" {
		return false
	}
	idx := slices.IndexFunc(rest, func(arg string) bool { return !strings.HasPrefix(arg, "-") })
	if idx < 0 || rest[idx] == "help" {
		return false
	}
	command, canonical := r.lookup(rest[idx])
	if command == nil {
		return false
	}
	flags := append(slices.Clone(rest[:idx]), rest[idx+1:]...)
	if r.jsonCommandAllowed(canonical, flags) {
		return false
	}
	r.jsonFailure("UNSUPPORTED_OUTPUT", "-json is supported for query commands and pull or commit", 1)
	return true
}

// spaceListingFlags are the value-taking flags of the JSON space listing the
// README documents (`slivingdoc -json space [--page N] [--page-size N]`). The
// space command declares them; reading them here too keeps the allowlist from
// mistaking a page number for a positional space selection when the command
// map is a stub or an older flag set.
var spaceListingFlags = []string{"page", "page-size"}

// versionQuerySucceeds reports whether args is a version query that reaches
// the version presenter, the one JSON query whose *success* carries no
// diagnostics at all: `version`, its `v` shortcut and `--version` are the
// same query (README, `slivingdoc -json version`). A version invocation the
// router refuses before the presenter — an unknown flag, a help request, an
// argument list that names no command — is not that success, so it keeps the
// router's diagnostics and a malformed LOG_LEVEL still warns before its error
// record (architecture/errors.md, architecture/cli.md). Every other command
// line keeps the router's diagnostics too.
func (r router) versionQuerySucceeds(args []string) bool {
	rest := args[1:]
	idx := slices.IndexFunc(rest, func(arg string) bool { return !strings.HasPrefix(arg, "-") })
	if idx < 0 {
		if len(rest) != 1 || rest[0] != "--version" {
			return false
		}
		command, _ := r.lookup("version")
		return command != nil
	}
	command, canonical := r.lookup(rest[idx])
	if command == nil || canonical != "version" {
		return false
	}
	flags := append(slices.Clone(rest[:idx]), rest[idx+1:]...)
	if slices.ContainsFunc(flags, isHelpFlag) {
		return false
	}
	// The version command declares no flags but -json (which the scan already
	// removed), so a refused parse is the only other way it never reaches the
	// presenter. Its Flagset is a fresh set, so parsing here changes nothing.
	return command.Flagset().Parse(flags) == nil
}

// flagPositional returns the arguments of args that flag parsing treats as
// positionals. Everything after `--` is positional, as is a token without a
// leading dash, and a value-taking flag consumes the token after it.
func flagPositional(args []string, valueFlags map[string]bool) []string {
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(positionals, args[i+1:]...)
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			positionals = append(positionals, arg)
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !hasValue && valueFlags[name] && i+1 < len(args) {
			i++
		}
	}
	return positionals
}

// jsonCommandAllowed reports whether the command with the canonical name may
// run in JSON mode: the query commands, and space only as a listing, never as
// a positional selection (`space <name>`) or `space new <name>` (J3, J4).
func (r router) jsonCommandAllowed(name string, args []string) bool {
	switch name {
	case "pull", "commit", "status", "log", "version":
		return true
	case "space":
		valueFlags := map[string]bool{}
		if command, _ := r.lookup(name); command != nil {
			collectValueFlags(valueFlags, command.Flagset())
		}
		for _, listingFlag := range spaceListingFlags {
			valueFlags[listingFlag] = true
		}
		return len(flagPositional(args, valueFlags)) == 0
	default:
		return false
	}
}

func isHelpFlag(a string) bool { return a == "-h" || a == "-help" || a == "--help" }

// flagRefusal reads the rule a flag of fs declared for the value it refused,
// so the record names the flag's own rule instead of the parser's text, which
// echoes the rejected value and the `run '<command> -h'` hint (J8). Only a
// flag value that implements app.Refuser, and that reports a refusal, speaks
// for the failed parse; every other flag leaves the router's own message.
func flagRefusal(fs *flag.FlagSet) (string, bool) {
	if fs == nil {
		return "", false
	}
	var rule string
	declared := false
	fs.VisitAll(func(f *flag.Flag) {
		if declared {
			return
		}
		refuser, isRefuser := f.Value.(app.Refuser)
		if !isRefuser {
			return
		}
		message, ok := app.RefusalMessage(refuser.Refusal())
		if ok {
			rule, declared = message, true
		}
	})
	return rule, declared
}

// lookup finds a command by its name or shortcut and returns it with its
// canonical name, the part of its map key before the "|".
func (r router) lookup(name string) (cmd.Command, string) {
	for key, command := range r.commands {
		names := strings.Split(key, "|")
		if slices.Contains(names, name) {
			return command, names[0]
		}
	}
	return nil, ""
}

// fail prints one error line on stderr: "error: <message>" when plain,
// a red cross before the message on a terminal. A domain error prints its
// stable code and reason instead of its text, so a startup refusal carries
// the same tokens an operation report does (architecture/errors.md). A
// refusal is always exactly one line, so scripts can read it whole. JSON mode
// never reaches this text writer: every record is written by routingFail,
// commandFail or jsonFailure, which project a message instead of copying a
// cause (J8).
func (r router) fail(err error) {
	s := r.err
	msg := strings.ReplaceAll(app.RefusalLine(err), "\n", " ")
	if s.Mode() == tui.Styled {
		fmt.Fprintf(r.stderr, "%s%s\n", s.Mark(tui.Failed), msg)
		return
	}
	fmt.Fprintf(r.stderr, "error: %s\n", msg)
}

func (r router) routingFail(code, message string, err error) {
	if r.mode == OutputJSON {
		r.jsonFailure(code, message, 1)
		return
	}
	r.fail(err)
}

func (r router) commandFail(err error) {
	if r.mode == OutputJSON {
		// The command's own refusal reaches the record as the line text mode
		// writes; every failure that carries a cause, and every unclassified
		// one, keeps the fixed placeholder (J8).
		if message, declared := app.RefusalMessage(err); declared {
			r.jsonFailure("COMMAND_FAILED", message, 1)
			return
		}
		r.jsonFailure("COMMAND_FAILED", commandPlaceholder, 1)
		return
	}
	r.fail(err)
}

func (r router) jsonFailure(code, message string, exitCode int) {
	r.writeJSON(r.stderr, newJSONError(code, message, exitCode))
}

func (r router) warning(code, message string) bool {
	return r.writeJSON(r.stderr, struct {
		Type          string `json:"type"`
		SchemaVersion int    `json:"schema_version"`
		Code          string `json:"code"`
		Message       string `json:"message"`
	}{"warning", 1, code, strings.ReplaceAll(message, "\n", " ")})
}

func (r router) jsonHelp(name, text string) {
	r.writeJSON(r.stdout, struct {
		Type          string `json:"type"`
		SchemaVersion int    `json:"schema_version"`
		Command       string `json:"command,omitempty"`
		Message       string `json:"message"`
	}{"help", 1, name, strings.TrimSpace(text)})
}

func (r router) writeJSON(w io.Writer, record any) bool {
	if err := writeJSONRecord(w, record); err != nil {
		if r.outputFailed != nil {
			*r.outputFailed = true
		}
		return false
	}
	return true
}

func (r router) outputWriteFailed() bool {
	return r.outputFailed != nil && *r.outputFailed
}

func writeJSONRecord(w io.Writer, record any) error {
	return app.WriteJSONLine(w, record)
}

// help prints a command's help on stdout. On a terminal the first line
// becomes the slivingdoc header and the section titles are painted.
func (r router) help(name, text string) {
	io.WriteString(r.stdout, styleHelp(r.out, name, text))
}

// styleHelp paints a help text: its "slivingdoc <name> - <summary>" first
// line becomes the header, and every unindented line ending in ":" (Usage:,
// Flags:, Commands:) is a section title.
func styleHelp(s tui.Style, name, text string) string {
	if s.Mode() != tui.Styled {
		return text
	}
	lines := strings.Split(text, "\n")
	if summary, ok := strings.CutPrefix(lines[0], "slivingdoc "+name+" - "); ok && name != "" {
		lines[0] = strings.TrimSuffix(s.Header(name, summary), "\n")
	} else if summary, ok := strings.CutPrefix(lines[0], "slivingdoc - "); ok {
		lines[0] = strings.TrimSuffix(s.Header("", summary), "\n")
	}
	for i, line := range lines {
		if i > 0 && strings.HasSuffix(line, ":") && !strings.HasPrefix(line, " ") && !strings.Contains(line, " ") {
			lines[i] = s.Brand(line)
		}
	}
	return strings.Join(lines, "\n")
}
