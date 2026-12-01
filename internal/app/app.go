// Package app wires configuration, dependency construction, startup, and
// shutdown for the slivingdoc process body: it parses flags and the
// environment, opens the pinned native engine, runs the startup store check
// (the S3 compatibility probe or the hosted access check), and serves the
// two MCP tools over stdio until the client
// disconnects or a termination signal starts the bounded shutdown
// (architecture/cli.md, product-contract.md, config.md, and security.md).
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/baalimago/slivingdoc/internal/crypt"
	"github.com/baalimago/slivingdoc/internal/git"
	"github.com/baalimago/slivingdoc/internal/httpstore"
	"github.com/baalimago/slivingdoc/internal/mcp"
	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/s3store"
	"github.com/baalimago/slivingdoc/internal/settings"
	"github.com/baalimago/slivingdoc/internal/sitelogin"
	"github.com/baalimago/slivingdoc/internal/storage"
	"github.com/baalimago/slivingdoc/internal/tui"
)

// Version is the slivingdoc release version. Release builds override it
// with the tag-derived version through the linker (-X
// github.com/baalimago/slivingdoc/internal/app.Version); development
// builds keep the -dev suffix.
var Version = "0.1.0-dev"

// probeTimeout bounds the startup store check: the S3 compatibility probe
// or the hosted access check.
const probeTimeout = 30 * time.Second

// StoreFactory builds the semantic object-store boundary from a resolved
// service configuration. The default is realStoreFactory; the integration
// harness and process scenarios inject deterministic or fault-injecting
// factories.
type StoreFactory func(ctx context.Context, cfg ServiceConfig) (storage.ObjectStore, error)

// ProcessOptions is the injectable environment of the process body. The
// zero value substitutes the operating-system defaults: os.Args, the
// environment, the working directory, the user cache directory, the real
// store factory, and OS termination signals. Stdout carries only MCP
// protocol messages and --help/--version output; logs go to Stderr.
type ProcessOptions struct {
	Args []string
	// Output is the router-selected output mode (0 for text, 1 for JSONL).
	// It is resolved before command construction so commands can choose their
	// presenter without rescanning process arguments.
	Output           int
	Env              []string
	Cwd              string
	CacheDir         string
	Stdout           io.Writer
	Stderr           io.Writer
	Signals          <-chan os.Signal
	StoreFactory     StoreFactory
	ShutdownDeadline time.Duration

	// newS3Admin builds the administration client of one S3 identity and its
	// effective values. Nil builds the real one (s3store.Resolve and
	// s3store.NewAdmin); the space tests inject a fake so no AWS
	// configuration is read (architecture/login.md, The space command).
	newS3Admin s3AdminFactory

	// Ephemeral asks for process-owned temporary roots when neither the
	// workspace root nor the private root is configured
	// (architecture/config.md). The serve command sets it; the one-shot
	// subcommands address a real directory and leave it false.
	Ephemeral bool

	// NotebookPath is the positional notebook path a path-taking command
	// resolved, empty when it gave none and its notebook directory is the
	// workspace root. With Load it forms the association of that directory.
	NotebookPath string

	// Load reads the scoped settings of every directory, so the target this
	// directory remembers can name its store (architecture/config.md, The
	// scoped settings store). Nil consults no association, which is what a
	// scratch serve and every in-process test use.
	Load func() (settings.Set, error)

	// Record stores the target a successful pull or commit of this process
	// proved its directory holds (architecture/config.md, The remembered
	// target of a directory). Nil records nothing, which is what a scratch
	// serve and every in-process test use.
	Record func(context.Context, settings.Entry) error

	// NewSessionDir creates the ephemeral session directory. Nil uses the
	// operating-system temporary directory.
	NewSessionDir func() (string, error)

	// Logger is the process logger. Nil builds one from the environment
	// (LOG_LEVEL and NO_COLOR) over Stderr.
	Logger *slog.Logger

	// KDFParams is the Argon2id cost the encrypt commands write for a new
	// door. Nil is crypt.DefaultKDFParams; a test injects a cheaper accepted
	// cost, because the canonical cost is deliberately expensive.
	KDFParams *crypt.KDFParams

	// OpenBrowser opens the login approval page. Nil starts the platform
	// opener (xdg-open, open, or the Windows URL handler); tests inject one
	// so no browser ever starts (architecture/login.md).
	OpenBrowser func(url string) error

	// SiteClient sends the site's login, space, mint and revoke requests.
	// Nil uses a client that never follows a redirect; the integration
	// helper routes the default site to a reference site through it.
	SiteClient sitelogin.Doer

	// Sleep waits between two login polls. Nil waits on a timer.
	Sleep func(ctx context.Context, d time.Duration) error

	// Hostname labels a login's token. Nil is os.Hostname.
	Hostname func() (string, error)

	// Stdin is where login reads the answer to its confirmation prompt,
	// where the space and logout pickers read theirs, and where pull and
	// commit read a passphrase the process did not resolve itself. Nil is
	// the process stdin.
	Stdin io.Reader

	// Style chooses how login, space and logout render on a stream. Nil
	// is tui.Detect: styled on a terminal without NO_COLOR, plain
	// elsewhere; tests inject a styled one.
	Style func(out io.Writer) tui.Style

	// Terminal says whether a person can answer a prompt. Nil checks that
	// the process stdin and stderr are both terminals.
	Terminal func() TerminalState

	// SignIn lets a process without a credential for hosted storage start
	// and sign in on first use, unless --login never (architecture/login.md,
	// Sign in on first use). The serve command sets it; the one-shot
	// commands keep the startup refusal.
	SignIn bool
}

// TerminalState says whether a prompt can ask the person at the keyboard.
type TerminalState int

const (
	// NoTerminal is a script, a pipe or a service: nobody can answer.
	NoTerminal TerminalState = iota
	// OnTerminal is stdin and stderr both on a terminal.
	OnTerminal
)

// process is the resolved environment of the process body. Setup fills
// every field from the options and the operating system; tests
// substitute fields directly through run.
type process struct {
	args     []string
	env      []string
	cwd      string
	cacheDir string

	// flags carries the already-parsed serve flags when the command router
	// owns the command line. When nil, args is parsed instead.
	flags *Flags

	engine git.Engine
	stdout io.Writer
	stderr io.Writer
	// jsonOutput is ProcessOptions.Output resolved to a bool: the router
	// selected JSONL, whose stderr carries normalized records only, so the
	// process logger writes nowhere (logOutput, README J1).
	jsonOutput bool

	// stdin and terminal answer the encrypt command's secret prompt and the
	// passphrase ask of pull and commit. A process off a terminal never asks
	// (architecture/encryption.md, The process keyring).
	stdin    io.Reader
	terminal TerminalState

	logger           *slog.Logger
	kdfParams        *crypt.KDFParams
	signals          <-chan os.Signal
	transport        sdk.Transport
	storeFactory     func(ctx context.Context, cfg config) (storage.ObjectStore, error)
	hooks            *ServiceHooks
	shutdownDeadline time.Duration

	ephemeral     bool
	newSessionDir func() (string, error)
	// association is the resolved association of this process: the
	// notebook path whose record is read, and the reader.
	association settingsAssociation

	// siteClient sends a stored login's mint requests to its site; nil
	// uses the default client. now is the clock that schedules a minted
	// token's renewal; nil is time.Now.
	siteClient sitelogin.Doer
	now        func() time.Time

	// signIn is ProcessOptions.SignIn. login is the environment of the
	// first-use sign-in: the process options with stdout replaced by
	// stderr, which the MCP protocol owns, and no terminal, because stdin
	// is the protocol's too. A tool call waits up to signInWait for the
	// approval, checking every signInPoll.
	signIn     bool
	login      ProcessOptions
	signInWait time.Duration
	signInPoll time.Duration
}

// logOutput is where the process logger writes. Text mode logs on stderr,
// shared with every other stderr writer through the router's guard; JSONL
// mode keeps stderr for normalized diagnostic records, so the logger writes
// nowhere and no raw record can break the stream (README J1,
// architecture/logging.md).
func (p process) logOutput() io.Writer {
	if p.jsonOutput {
		return io.Discard
	}
	return p.stderr
}

// Setup resolves the configuration, opens the pinned native engine, builds
// the object store, runs the startup store check, and wires the MCP
// server. Every failure is a startup refusal: no transport runs and no tool
// call is accepted. A non-nil flags holder is an already-parsed command
// line, which is how the serve command supplies it; nil parses opts.Args.
//
// The caller owns the returned Runtime and must Close it.
func Setup(engine git.Engine, flags *Flags, opts ProcessOptions) (*Runtime, error) {
	if engine == nil {
		return nil, errors.New("app: engine is required")
	}
	args := opts.Args
	if args == nil {
		args = os.Args[1:]
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}
	sig := opts.Signals
	if sig == nil {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, terminationSignals...)
		sig = ch
	}
	cacheDir := opts.CacheDir
	if cacheDir == "" {
		var err error
		cacheDir, err = os.UserCacheDir()
		if err != nil {
			cacheDir = ""
		}
	}
	cwd := opts.Cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			cwd = ""
		}
	}
	storeFactory := opts.StoreFactory
	var wrapped func(ctx context.Context, cfg config) (storage.ObjectStore, error)
	if storeFactory != nil {
		wrapped = func(ctx context.Context, cfg config) (storage.ObjectStore, error) {
			return storeFactory(ctx, cfg.serviceConfig())
		}
	} else {
		wrapped = realStoreFactory
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	deadline := opts.ShutdownDeadline
	if deadline == 0 {
		deadline = 30 * time.Second
	}
	return setup(process{
		args:             args,
		flags:            flags,
		logger:           opts.Logger,
		jsonOutput:       JSONOutput(opts),
		env:              env,
		cwd:              cwd,
		cacheDir:         cacheDir,
		engine:           engine,
		stdout:           stdout,
		stderr:           stderr,
		stdin:            stdin,
		terminal:         opts.terminal(),
		signals:          sig,
		kdfParams:        opts.KDFParams,
		storeFactory:     wrapped,
		shutdownDeadline: deadline,
		ephemeral:        opts.Ephemeral,
		newSessionDir:    opts.NewSessionDir,
		association:      opts.association(),
		siteClient:       opts.SiteClient,
		signIn:           opts.SignIn,
		login:            opts.signInOptions(env, stderr),
		signInWait:       signInWait,
		signInPoll:       signInPoll,
	})
}

// signInOptions are the options of the first-use sign-in's login: the
// login writes everything to stderr, never asks a question, and never
// takes a termination signal from the serve process, which ends it through
// its context instead.
func (o ProcessOptions) signInOptions(env []string, stderr io.Writer) ProcessOptions {
	o.Env, o.Stdout, o.Stderr = env, stderr, stderr
	o.Signals = make(chan os.Signal)
	o.Terminal = func() TerminalState { return NoTerminal }
	return o
}

// Runtime is a constructed process body: the configuration is validated,
// the native engine is open, and the object store has passed the startup
// check (the S3 compatibility probe or the hosted access check). Serve runs
// the MCP server over it; Pull and Commit run the same notebook operations
// directly for the CLI subcommands. Close releases the service and the
// engine.
type Runtime struct {
	p      process
	svc    *Service
	cfg    config
	base   *slog.Logger // process logger; module loggers derive from it
	logger *slog.Logger
	// gate bounds Argon2id derivations process-wide: the encryption commands
	// and every keyring they build share it (phase-4-command-surface.md).
	gate *crypt.KDFGate
	// signIn is set while a serve process waits for its first sign-in;
	// svc is nil until it builds the store (signin.go).
	signIn *signIn
	// kdfParams is the cost a new door is written with.
	kdfParams crypt.KDFParams
}

// Serve runs the MCP server until the client disconnects, ctx is cancelled,
// or a termination signal starts the bounded shutdown.
func (r *Runtime) Serve(ctx context.Context) error {
	if r.signIn != nil {
		return r.serveSignIn(ctx)
	}
	r.logger.Info("serving",
		"bucket", r.cfg.bucket,
		"hosted", r.cfg.hosted(),
		"notebookRoot", r.cfg.workspaceRoot,
		"ephemeral", r.cfg.sessionDir != "")
	srv := mcp.NewServer(rememberingService{r}, Version, Module(r.base, ModuleMCP))
	// A person who starts serve in a terminal sees that it is ready and
	// where it syncs; an MCP host's stderr is not a terminal and gets
	// nothing new (architecture/tui.md). Stdout stays the protocol's.
	s := tui.Detect(r.p.stderr, EnvLookup(r.p.env))
	io.WriteString(r.p.stderr, s.Header("serve", fmt.Sprintf("%s · %s · waiting for an MCP client on stdio", r.Target(), r.cfg.workspaceRoot)))
	return serve(ctx, r.p, srv, r.logger)
}

// serveSignIn serves a process that has not signed in yet: the tools start
// the sign-in when first called (signin.go), and the background login ends
// with the server.
func (r *Runtime) serveSignIn(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.signIn.ctx = ctx
	r.logger.Info("serving",
		"signIn", "on first use",
		"notebookRoot", r.cfg.workspaceRoot,
		"ephemeral", r.cfg.sessionDir != "")
	srv := mcp.NewServer(signInService{r.signIn}, Version, Module(r.base, ModuleMCP))
	s := tui.Detect(r.p.stderr, EnvLookup(r.p.env))
	io.WriteString(r.p.stderr, s.Header("serve", fmt.Sprintf("not signed in yet; the first tool call signs in · %s · waiting for an MCP client on stdio", r.cfg.workspaceRoot)))
	return serve(ctx, r.p, srv, r.logger)
}

// Pull writes the current notebook into path for one CLI invocation and
// returns the operation result. An empty path is the workspace root. A
// successful pull records the hosted notebook the directory holds, so the
// next command there needs no space flag.
func (r *Runtime) Pull(ctx context.Context, path string) (notebook.Result, error) {
	ctx = notebook.WithLogger(ctx, Module(r.base, ModuleNotebook))
	res, err := r.svc.PullAt(ctx, r.resolve(path))
	r.rememberSpace(ctx, err)
	return res, err
}

// Commit publishes the caller's changes at path for one CLI invocation and
// returns the operation result. An empty path is the workspace root. A
// successful commit records the hosted notebook the directory holds, beside
// the pull that must have come first.
func (r *Runtime) Commit(ctx context.Context, path, message string) (notebook.Result, error) {
	ctx = notebook.WithLogger(ctx, Module(r.base, ModuleNotebook))
	res, err := r.svc.CommitAt(ctx, r.resolve(path), message)
	r.rememberSpace(ctx, err)
	return res, err
}

// Status reports the local state of the notebook at path. An empty path is
// the workspace root.
func (r *Runtime) Status(ctx context.Context, path string) (notebook.Status, error) {
	return r.svc.Status(notebook.WithLogger(ctx, Module(r.base, ModuleNotebook)), r.resolve(path))
}

// Log returns up to limit recent publications of the notebook at path. An
// empty path is the workspace root.
func (r *Runtime) Log(ctx context.Context, path string, limit int) (notebook.History, error) {
	return r.svc.Log(notebook.WithLogger(ctx, Module(r.base, ModuleNotebook)), r.resolve(path), limit)
}

// ReadOnlyPaths returns the service's normalized, sorted read-only entries.
func (r *Runtime) ReadOnlyPaths() []string { return r.svc.ReadOnlyPaths() }

// WritablePaths returns the service's normalized, sorted writable entries.
func (r *Runtime) WritablePaths() []string { return r.svc.WritablePaths() }

// Space is the bucket or hosted space this process talks to, empty for an
// S3 process that named none.
func (r *Runtime) Space() string { return r.cfg.bucket }

// SpaceSource names the setting that named the space, in the spelling an
// operator would change it by: --bucket, --space, SLIVINGDOC_BUCKET,
// SLIVINGDOC_SPACE, the login's default space, the token's own space, the
// remembered space or bucket, the S3 default, or "none". An S3 process names
// its bucket by the flag or variable too, so the pair is always read together.
// The record has one source word per backend, because the source itself
// carries no kind (architecture/config.md, The operator surface of the
// record).
func (r *Runtime) SpaceSource() string {
	if r.cfg.bucketFrom == bucketFromRemembered && !r.cfg.hosted() {
		return rememberedBucketSource
	}
	return r.cfg.bucketFrom.String()
}

// NotebookDirectory is the workspace root every omitted command path means,
// so a report can name the directory the process really addressed.
func (r *Runtime) NotebookDirectory() string { return r.cfg.workspaceRoot }

// resolve maps an omitted CLI path to the workspace root.
func (r *Runtime) resolve(path string) string {
	if path == "" {
		return r.cfg.workspaceRoot
	}
	return path
}

// Close releases the notebook service and the native engine, then removes
// the ephemeral session directory when the process owns one. It is safe to
// call once per successful Setup.
func (r *Runtime) Close() error {
	if r.svc != nil {
		r.svc.Close()
	}
	err := r.p.engine.Close()
	if rmErr := removeSessionDir(r.cfg.sessionDir); rmErr != nil && err == nil {
		err = fmt.Errorf("app: remove session directory: %w", rmErr)
	}
	return err
}

// setup is the startup half of the process body: validate the
// configuration, open the native engine (the pinned-version check), then
// build the store, run the startup store check, and wire the service.
func setup(p process) (*Runtime, error) {
	base := p.logger
	if base == nil {
		var levelErr error
		base, levelErr = NewLogger(p.env, p.logOutput())
		if levelErr != nil {
			Module(base, ModuleApp).Warn("falling back to the default log level", "error", levelErr)
		}
	}
	logger := Module(base, ModuleApp)

	cfg, err := loadConfig(p)
	if err != nil {
		return nil, fmt.Errorf("app: invalid configuration: %s", mcp.Redact(err.Error()))
	}
	if cfg.logConfigured {
		// A logging flag (or SLIVINGDOC_LOG_TIMESTAMP) resolves only after
		// the flags parse, so the runtime logger is rebuilt here; records
		// before this point follow the environment configuration. The rebuild
		// keeps the writer the router chose for the resolved output mode, so
		// a log flag cannot put a raw record on a JSONL stderr (README J1).
		rebuilt, levelErr := runtimeLogger(cfg, p.env, p.logOutput())
		if levelErr != nil {
			Module(rebuilt, ModuleApp).Warn("falling back to the default log level", "error", levelErr)
		}
		base = rebuilt
		logger = Module(base, ModuleApp)
	}
	if cfg.signIn == nil {
		logStorage(logger, cfg, environ(p.env))
	}
	if err := p.engine.Open(); err != nil {
		removeSessionDir(cfg.sessionDir)
		return nil, fmt.Errorf("app: open native engine: %w", err)
	}
	logger.Debug("native engine open", "pinned", true)
	// Logged before the store check: without a shared cache there is no
	// recorded proof, which is what explains a probe on every start — and a
	// refused check returns before this point.
	switch cfg.packCache {
	case packCacheNoUserDir:
		logger.Debug("shared pack cache unavailable", "reason", "no user cache directory")
	case packCacheBelowWorkspace:
		logger.Debug("shared pack cache unavailable", "reason", "pack cache directory is at or below the workspace root")
	}
	params := crypt.DefaultKDFParams()
	if p.kdfParams != nil {
		params = *p.kdfParams
	}
	// The gate accepts the canonical window, lowered only to the injected
	// cost, so a test can derive cheap doors while production keeps the
	// canonical floor (phase-4-command-surface.md). It exists before the
	// service, because the service resolves the notebook key through it.
	gate, err := crypt.NewKDFGateForCost(1, params)
	if err != nil {
		p.engine.Close()
		removeSessionDir(cfg.sessionDir)
		return nil, fmt.Errorf("app: create the key-derivation gate: %w", err)
	}
	if cfg.signIn != nil {
		// No credential reaches hosted storage: the process serves the
		// tools and signs in on first use (signin.go).
		logger.Info("sign-in required on first use", "reason", mcp.Redact(cfg.signIn.Error()))
		rt := &Runtime{p: p, cfg: cfg, base: base, logger: logger, gate: gate, kdfParams: params}
		rt.signIn = newSignIn(rt)
		return rt, nil
	}
	svc, resolved, check, err := buildService(p, cfg, gate)
	if err != nil {
		p.engine.Close()
		removeSessionDir(cfg.sessionDir)
		return nil, err
	}
	if resolved.hosted() {
		logger.Info("hosted space resolved", "space", resolved.bucket, "from", resolved.bucketFrom.String())
	}
	logStoreCheck(logger, check)
	return &Runtime{p: p, svc: svc, cfg: resolved, base: base, logger: logger, gate: gate, kdfParams: params}, nil
}

// run is the whole process body in one call, used where the caller does not
// need the startup and serving phases apart.
func run(p process) error {
	rt, err := setup(p)
	if err != nil {
		return err
	}
	defer rt.Close()
	return rt.Serve(context.Background())
}

// buildService resolves the hosted space, constructs the S3 or hosted
// store, runs the startup check (or reuses a recorded proof of it,
// architecture/storage.md), and wires the notebook service. It returns the
// configuration with the resolved space and how the store was checked. Any
// failure is a startup refusal: no transport runs and no operation is
// accepted.
func buildService(p process, cfg config, gate *crypt.KDFGate) (*Service, config, storeCheckReport, error) {
	storeFactory := p.storeFactory
	if storeFactory == nil {
		storeFactory = realStoreFactory
	}
	probeCtx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	switch {
	case cfg.login != nil:
		// The site checks the space when it mints, and the answer must
		// name it (mintedTokens), so no GET /v1/token is needed; the first
		// mint also binds the process to the space's id.
		tokens, err := newMintedTokens(*cfg.login, cfg.bucket, p.siteClient, p.now)
		if err != nil {
			return nil, config{}, storeCheckReport{}, fmt.Errorf("app: %s", mcp.Redact(err.Error()))
		}
		if _, err := tokens.Token(probeCtx); err != nil {
			return nil, config{}, storeCheckReport{}, mintRefusal(err, cfg)
		}
		cfg.tokens, cfg.spaceID = tokens, tokens.boundSpace()
	case cfg.hosted():
		var err error
		if cfg, err = resolveHostedSpace(probeCtx, cfg); err != nil {
			return nil, config{}, storeCheckReport{}, err
		}
	}
	store, err := storeFactory(context.Background(), cfg)
	if err != nil {
		return nil, config{}, storeCheckReport{}, err
	}
	if cfg, err = cfg.withStoreResolution(store); err != nil {
		return nil, config{}, storeCheckReport{}, err
	}
	check, err := checkStoreWithProof(probeCtx, store, cfg, cfg.probeProofs(time.Now))
	if err != nil {
		return nil, config{}, check, err
	}
	// The keyring is resolved after the store check, so a locked notebook
	// still proves the store (architecture/encryption.md). A notebook with
	// no candidate stays readable until an encrypted current is met; key
	// material that cannot be resolved at all refuses startup, because the
	// operator must fix the record before any notebook can use it.
	ring, err := keyring(cfg, EnvLookup(p.env), gate)
	if err != nil {
		return nil, config{}, check, keyMaterialInvalid(err)
	}
	svc, err := NewService(p.engine, store, cfg.serviceConfig(), p.hooks, ring)
	if err != nil {
		return nil, config{}, check, err
	}
	return svc, cfg, check, nil
}

// logStoreCheck records how startup satisfied itself about the store. A
// proof that could not be written is the one warning: the probe ran, so
// nothing is unproven, but the next process pays for it again.
func logStoreCheck(logger *slog.Logger, r storeCheckReport) {
	switch r.outcome {
	case storeProofReused:
		logger.Debug("store compatibility proof reused", "probedAt", r.probedAt.UTC().Format(time.RFC3339))
	case storeAccessChecked:
		logger.Debug("hosted store access checked")
	default:
		if r.proofErr != nil {
			logger.Debug("store compatibility probed", "proof", r.proofErr.Error())
		} else {
			logger.Debug("store compatibility probed")
		}
		if r.recordErr != nil {
			logger.Warn("store compatibility proof write failed", "error", r.recordErr.Error())
		}
	}
}

// resolveHostedSpace asks the hosted API which space the SLIVINGDOC_TOKEN
// token reaches, and that space's id (architecture/hosted-mode.md). With no
// bucket that space is used. A bucket that names another space is refused
// rather than either one preferred, whether it came from --space or
// --bucket, SLIVINGDOC_SPACE or SLIVINGDOC_BUCKET. A server that cannot answer keeps a given bucket,
// whose access check then proves the token; without one it is a refusal.
func resolveHostedSpace(ctx context.Context, cfg config) (config, error) {
	info, err := httpstore.DescribeToken(ctx, httpstore.Config{
		Endpoint:  cfg.endpoint,
		Token:     cfg.token,
		UserAgent: "slivingdoc/" + Version,
	})
	switch {
	case errors.Is(err, httpstore.ErrTokenLookupUnsupported) && cfg.bucket != "":
		return cfg, nil
	case errors.Is(err, httpstore.ErrTokenLookupUnsupported):
		return config{}, errors.New("app: hosted storage cannot name the token's space; pass the space name as --space or SLIVINGDOC_SPACE")
	case err != nil:
		return config{}, hostedCheckError(err, cfg)
	case cfg.bucket == "":
		cfg.bucket, cfg.bucketFrom, cfg.spaceID = info.Space, bucketFromToken, info.SpaceID
		return cfg, nil
	case cfg.bucket != info.Space:
		return config{}, spaceMismatch(cfg, info.Space)
	default:
		cfg.spaceID = info.SpaceID
		return cfg, nil
	}
}

// spaceMismatch is the refusal for a token that reaches another space than
// the bucket the configuration named, worded for the flag or variable that
// named it.
func spaceMismatch(cfg config, tokenSpace string) error {
	fix := "drop"
	if cfg.bucketFrom.kind() == kindEnv {
		fix = "unset"
	}
	return fmt.Errorf("app: the token reaches hosted space %q, not %q from %s; %s %s to use the token's space, or use a token made for %q",
		tokenSpace, cfg.bucket, cfg.bucketFrom, fix, cfg.bucketFrom, cfg.bucket)
}

// accessChecker is a store that proves itself without the write probe: a
// hosted store whose server promises the conditional-write semantics and
// whose token may be read-only.
type accessChecker interface {
	CheckAccess(ctx context.Context) error
}

// checkStore proves the store before any request is served: the hosted
// access check when the store offers one, else the S3 compatibility probe.
// cfg names where a hosted token and its space came from, so a refused
// token points at the fix that applies (hostedCheckError).
func checkStore(ctx context.Context, store storage.ObjectStore, cfg config) error {
	checker, ok := store.(accessChecker)
	if !ok {
		if err := storage.Probe(ctx, store); err != nil {
			if errors.Is(err, storage.ErrAccessDenied) {
				return fmt.Errorf("app: S3 storage refused the credentials or the bucket: %s; check the AWS credentials, --bucket, --region and --endpoint",
					mcp.Redact(err.Error()))
			}
			// The probe names its disposable protocol key; the startup
			// diagnostic never echoes it.
			return fmt.Errorf("app: INCOMPATIBLE_STORE: S3 compatibility probe failed: %s", mcp.Redact(err.Error()))
		}
		return nil
	}
	if err := checker.CheckAccess(ctx); err != nil {
		return hostedCheckError(err, cfg)
	}
	return nil
}

// hostedCheckError is the startup refusal for a failed hosted check. A
// refused token points at the fix that applies: logging in again for a
// stored login, else the variable and the setting the space came from.
func hostedCheckError(err error, cfg config) error {
	denied := errors.Is(err, storage.ErrAccessDenied)
	switch {
	case denied && cfg.tokenOrigin == originLogin:
		return fmt.Errorf("app: hosted storage refused the token minted for space %q: %s; run 'slivingdoc space' to list the login's spaces, or 'slivingdoc login' again",
			cfg.bucket, mcp.Redact(err.Error()))
	case denied && cfg.bucketFrom == bucketFromToken:
		return fmt.Errorf("app: hosted storage refused the token: %s; check SLIVINGDOC_TOKEN: it named space %q but was then refused", mcp.Redact(err.Error()), cfg.bucket)
	case denied && cfg.bucketFrom.kind() != kindOther:
		return fmt.Errorf("app: hosted storage refused the token: %s; check SLIVINGDOC_TOKEN and %s", mcp.Redact(err.Error()), cfg.bucketFrom)
	case denied:
		return fmt.Errorf("app: hosted storage refused the token: %s; check SLIVINGDOC_TOKEN and --space", mcp.Redact(err.Error()))
	case errors.Is(err, storage.ErrIncompatible):
		return fmt.Errorf("app: INCOMPATIBLE_STORE: hosted storage check failed: %s", mcp.Redact(err.Error()))
	default:
		return fmt.Errorf("app: hosted storage check failed: %s", mcp.Redact(err.Error()))
	}
}

// serve runs the MCP server until the transport ends, the caller's context
// is cancelled, or a termination signal arrives. Either cancellation stops
// new requests, cancels in-flight request contexts, and starts the bounded
// shutdown; the server must stop within the shutdown deadline, or the
// process reports a forced shutdown (architecture/cli.md).
func serve(parent context.Context, p process, srv *mcp.Server, logger *slog.Logger) error {
	transport := p.transport
	if transport == nil {
		transport = &sdk.StdioTransport{}
	}
	closing := &closeTransport{Transport: transport}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, closing) }()

	var reason string
	select {
	case err := <-done:
		// The client closed the transport: clean shutdown.
		return err
	case <-parent.Done():
		reason = "context cancelled"
	case sig := <-p.signals:
		reason = "termination signal " + sig.String()
	}

	logger.Info("shutting down", "reason", reason)
	cancel()
	// The SDK cancels in-flight request contexts only when the transport
	// read or write fails; closing the connection makes that happen, so
	// handlers unwind promptly.
	_ = closing.Close()
	timer := time.NewTimer(p.shutdownDeadline)
	defer timer.Stop()
	select {
	case <-done:
		// The shutdown was initiated by us: the transport failure that
		// ended the session is the expected outcome.
		return nil
	case <-timer.C:
		return errors.New("app: shutdown deadline expired")
	}
}

// closeTransport wraps a transport and records the live connection, so the
// process body can terminate the session from the signal path. Closing the
// connection unblocks the SDK read loop, which cancels every in-flight
// request context (SDK behavior on transport failure).
type closeTransport struct {
	sdk.Transport
	mu   sync.Mutex
	conn sdk.Connection
}

func (t *closeTransport) Connect(ctx context.Context) (sdk.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.conn = conn
	t.mu.Unlock()
	return conn, nil
}

// SupportsProtocolVersion delegates to the wrapped transport so the SDK
// version negotiation sees the inner transport's capability.
func (t *closeTransport) SupportsProtocolVersion(version string) bool {
	if ps, ok := t.Transport.(sdk.ProtocolVersionSupporter); ok {
		return ps.SupportsProtocolVersion(version)
	}
	return true
}

// Close closes the live connection. It is safe before Connect and safe to
// call repeatedly.
func (t *closeTransport) Close() error {
	t.mu.Lock()
	conn := t.conn
	t.mu.Unlock()
	if conn == nil {
		return nil
	}
	return conn.Close()
}

// resolvedStore is a store that reports the values it really addresses. The
// S3 adapter reports the SDK's effective endpoint, region, profile, and path
// style, which a profile or an endpoint variable may have supplied after the
// configuration resolved; a hosted store reports none, because the selected
// login or token supplies its site (architecture/config.md).
type resolvedStore interface {
	Resolved() s3store.Resolved
}

// withStoreResolution applies the values the built store reports, so the
// notebook identity, the probe proof, and the record all name the store the
// process really uses. A store that reports none leaves the configuration as
// it resolved.
func (cfg config) withStoreResolution(store storage.ObjectStore) (config, error) {
	resolved, ok := store.(resolvedStore)
	if !ok {
		return cfg, nil
	}
	values := resolved.Resolved()
	endpoint, err := normalizeEndpoint(values.Endpoint)
	if err != nil {
		return config{}, fmt.Errorf("app: object store endpoint: %w", err)
	}
	cfg.endpoint, cfg.region, cfg.profile, cfg.pathStyle = endpoint, values.Region, values.Profile, values.PathStyle
	return cfg, nil
}

// realStoreFactory builds the object store from the resolved
// configuration. A token selects the hosted storage API; otherwise it
// builds the S3 adapter: region and base endpoint from the configuration,
// path-style addressing per --path-style, and the bucket and prefix join
// owned by the adapter. The AWS SDK stays inside internal/s3store.
func realStoreFactory(ctx context.Context, cfg config) (storage.ObjectStore, error) {
	if cfg.hosted() {
		store, err := httpstore.New(httpstore.Config{
			Endpoint:  cfg.endpoint,
			Space:     cfg.bucket,
			Prefix:    cfg.prefix,
			Token:     cfg.token,
			Tokens:    cfg.tokens,
			UserAgent: "slivingdoc/" + Version,
		})
		if err != nil {
			// %s over the redacted text, not %w: the cause can quote the
			// token, and a wrapped error would carry it past the redaction
			// to any caller that prints the chain.
			return nil, fmt.Errorf("app: create hosted store: %s", mcp.Redact(err.Error()))
		}
		return store, nil
	}
	store, err := s3store.New(ctx, s3store.Config{
		Bucket:   cfg.bucket,
		Prefix:   cfg.prefix,
		Region:   cfg.region,
		Profile:  cfg.profile,
		Endpoint: cfg.endpoint,
	}, s3store.Options{ForcePathStyle: cfg.pathStyle})
	if err != nil {
		return nil, fmt.Errorf("app: create object store: %w", err)
	}
	return store, nil
}

// endpointForLog is an endpoint URL reduced to its scheme and host, so
// neither user information nor a path reaches the log; a value without a
// host (unparsable, or "user:secret@host" with no scheme, which parses as
// an opaque URL) is logged as unparsable.
func endpointForLog(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return "an unparsable URL"
	}
	host, _, _ := strings.Cut(u.Hostname(), "%")
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		host += ":" + port
	}
	return u.Scheme + "://" + host
}

// logStorage records the store the configuration chose, so an operator
// can see at startup whether a stored login or SLIVINGDOC_TOKEN turned the
// process hosted and that S3 settings are ignored (architecture/login.md).
// It never logs the token or AWS credentials. An S3 process with no endpoint
// of its own names the variable the AWS SDK will
// read instead (AWS_ENDPOINT_URL_S3, then AWS_ENDPOINT_URL: an explicitly
// empty --endpoint does not clear them), and otherwise says the SDK may
// still take one from the environment or a shared profile.
func logStorage(logger *slog.Logger, cfg config, env map[string]string) {
	backend, source, endpoint := "s3", "none", cfg.endpoint
	if cfg.hosted() {
		backend = "hosted"
		source = "env"
		if cfg.tokenOrigin == originLogin {
			source = "login"
		}
	}
	if endpoint == "" {
		endpoint = "aws-default (SDK: env or profile)"
		for _, name := range []string{"AWS_ENDPOINT_URL_S3", "AWS_ENDPOINT_URL"} {
			if env[name] != "" {
				endpoint = endpointForLog(env[name]) + " (" + name + ")"
				break
			}
		}
	}
	space := cfg.bucket
	if space == "" && cfg.hosted() {
		// resolveHostedSpace asks the API after this record, and setup
		// logs the space it resolved.
		space = "the token's own"
	}
	attrs := []any{"backend", backend, "endpoint", endpoint, "space", space, "token", source}
	if cfg.hosted() {
		attrs = append(attrs, "s3", "ignored")
	}
	logger.Info("storage selected", attrs...)
}
