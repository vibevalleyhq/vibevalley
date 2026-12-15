package cli

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/oar"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func runRuntimeMcp(ctx context.Context, client *Client, cmd RuntimeMcpCmd) *Failure {
	handler := oar.NewOarMcpHandler(oar.OarMcpOptions{
		AllowedRuntimes: cmd.Runtimes,
		Crew: oar.CrewOptions{
			MaxRunning:     cmd.MaxRunning,
			MaxDepth:       cmd.MaxDepth,
			Cwd:            cmd.Cwd,
			LogDir:         cmd.RecordDir,
			PermissionMode: core.PermissionMode(cmd.PermissionMode),
		},
	})
	if err := oar.ServeOarMcpStdio(ctx, client.Stdin, client.Output.Out, handler); err != nil {
		return NewFailure(ExitOther, "OarMcp", err.Error())
	}
	return nil
}
