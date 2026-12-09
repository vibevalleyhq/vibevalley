package server

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/domains"
)

func (o *Orchestration) flushDirtySlicesCoordinated(ctx context.Context, mask protocol.SliceMask) {
	if mask.IsEmpty() {
		return
	}
	handled := domains.PublishSharedSlices(ctx, mask, o.store, o.issues, o.agents)
	rem := mask &^ handled

	if rem&protocol.SliceMaskBoard != 0 && o.issues != nil {
		o.issues.PublishBoard(ctx)
	}
	if rem&protocol.SliceMaskSessions != 0 && o.agents != nil {
		o.agents.PublishSessions(ctx)
	}
	if rem&protocol.SliceMaskCollab != 0 && o.channels != nil {
		o.channels.PublishCollab(ctx)
	}
	if rem&protocol.SliceMaskInbox != 0 && o.channels != nil {
		o.channels.PublishInbox(ctx)
	}
	if rem&protocol.SliceMaskOps != 0 && o.crons != nil {
		o.crons.PublishOps(ctx)
	}
	if rem&protocol.SliceMaskFarm != 0 && o.game != nil {
		o.game.PublishFarm(ctx)
	}
}
