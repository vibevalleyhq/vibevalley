package cli

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/oar"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func runRuntimeMcp(ctx context.Context, client *Client, cmd RuntimeMcpCmd) *Failure {
	handler := oar.NewMCPHandler(oar.MCPOptions{
		AllowedRuntimes: cmd.Runtimes,
		Crew: oar.CrewOptions{
			MaxRunning:     cmd.MaxRunning,
			MaxDepth:       cmd.MaxDepth,
			Cwd:            cmd.Cwd,
			LogDir:         cmd.RecordDir,
			PermissionMode: core.PermissionMode(cmd.PermissionMode),
		},
	})
	if err := oar.ServeMCPStdio(ctx, client.Stdin, client.Output.Out, handler); err != nil {
		return NewFailure(ExitOther, "OarMcp", err.Error())
	}
	return nil
}
