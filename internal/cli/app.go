package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/alecthomas/kong"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/pkg/core"
)

// Version is overridden at link time via -ldflags.
var Version = "0.1.0-dev"

// RunOptions configures CLI I/O streams and optional home/env overrides (for testing).
type RunOptions struct {
	Home    string
	Out     io.Writer
	Err     io.Writer
	Stdin   io.Reader
	Version string
}

// DefaultRunOptions returns standard OS stdio options.
func DefaultRunOptions() RunOptions {
	return RunOptions{
		Out:     os.Stdout,
		Err:     os.Stderr,
		Stdin:   os.Stdin,
		Version: Version,
	}
}

// Run parses args via Kong, dispatches the matched command, prints structured errors on stderr,
// and returns the typed process exit code.
func Run(ctx context.Context, args []string, opts RunOptions) int {
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.Err == nil {
		opts.Err = os.Stderr
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	ver := opts.Version
	if ver == "" {
		ver = Version
	}

	var root RootCLI
	exited := false
	exitCode := ExitOK

	parser, err := kong.New(&root,
		kong.Name("vibevalley"),
		kong.Description("Pure-Go CLI for the VibeValley workbench server."),
		kong.Vars{"version": ver},
		kong.Writers(opts.Out, opts.Err),
		kong.Exit(func(code int) {
			exited = true
			exitCode = code
		}),
	)
	if err != nil {
		NewFailure(ExitOther, "CLI", err.Error()).PrintTo(opts.Err)
		return ExitOther
	}

	if len(args) == 0 {
		_, _ = parser.Parse([]string{"--help"})
		return ExitOK
	}

	kctx, parseErr := parser.Parse(args)
	if exited {
		return exitCode
	}
	if parseErr != nil {
		classifyParseError(parseErr).PrintTo(opts.Err)
		return ExitUsage
	}

	out := NewOutput(root.JSON, opts.Out, opts.Err)
	var client *Client
	if opts.Home != "" {
		envServer, _ := env.Var("VIBEVALLEY_SERVER")
		envTok, _ := env.VarTrimmed("VIBEVALLEY_REMOTE_TOKEN")
		if envTok == "" {
			envTok, _ = env.VarTrimmed("VIBEVALLEY_TOKEN")
		}
		stored, _ := LoadAuth(opts.Home)
		announced := LoadAnnouncedServer(opts.Home)
		client = NewClientFromParts(ClientParts{
			Home:            opts.Home,
			FlagServer:      root.Server,
			EnvServer:       envServer,
			FlagToken:       core.NewSecret(root.Token),
			EnvToken:        core.NewSecret(envTok),
			StoredAuth:      stored,
			AnnouncedServer: announced,
			DryRun:          root.DryRun,
			Output:          out,
			Stdin:           opts.Stdin,
		})
	} else {
		client = NewClient(root.Server, root.Token, root.DryRun, out, opts.Stdin)
	}

	cmdPath := normalizeKongCommand(kctx.Command())
	if fail := dispatchCommand(ctx, client, cmdPath, &root); fail != nil {
		fail.PrintTo(opts.Err)
		return fail.Code
	}
	return ExitOK
}

// normalizeKongCommand strips positional arg placeholders like "<id>" from Kong's command signature.
func normalizeKongCommand(sig string) string {
	fields := strings.Fields(sig)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.HasPrefix(f, "<") {
			break
		}
		out = append(out, f)
	}
	return strings.Join(out, " ")
}

func classifyParseError(err error) *Failure {
	msg := strings.TrimSpace(err.Error())
	tag := "InvalidValue"
	if parseErr, ok := errors.AsType[*kong.ParseError](err); ok {
		msg = strings.TrimSpace(parseErr.Error())
	}
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "unknown flag"):
		tag = "UnrecognizedOption"
	case strings.Contains(lower, "unexpected argument"):
		tag = "UnknownSubcommand"
	case strings.Contains(lower, "expected one of"):
		tag = "MissingSubcommand"
	case strings.Contains(lower, "missing") || strings.Contains(lower, "expected \"<"):
		tag = "MissingArgument"
	}
	return UsageFailure(tag, msg)
}
