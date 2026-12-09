package domains

import (
	"context"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// PublishSharedSlices coordinates a single-flight multi-slice StateFeed flush across
// Board and Sessions slices, loading SQLite issues and sessions once and running
// zero-clone core.PrepareSharedContextOwned + ProjectBoardSharedOwned.
func PublishSharedSlices(
	ctx context.Context,
	mask protocol.SliceMask,
	store *Store,
	issues *IssueService,
	agents *AgentService,
) protocol.SliceMask {
	if store == nil || store.SQL == nil || store.Feed == nil {
		return 0
	}
	wantBoard := mask&protocol.SliceMaskBoard != 0 && issues != nil
	wantSessions := mask&protocol.SliceMaskSessions != 0 && agents != nil
	if !wantBoard && !wantSessions {
		return 0
	}

	var handled protocol.SliceMask
	rawSessions, _ := store.SQL.Session.All(ctx)

	if wantBoard {
		rawIssues, _ := store.SQL.Issue.ListBoardWindow(ctx, 200, nil)
		shared := core.PrepareSharedContextOwned(rawIssues, rawSessions, nil)

		var channels []protocol.Channel
		issues.mu.Lock()
		chSvc := issues.channels
		issues.mu.Unlock()
		if chSvc != nil {
			channels = chSvc.List(ctx)
		}
		now := store.NowMS()
		slice := core.ProjectBoardSharedOwned(
			&shared,
			channels,
			nil,
			issues.repoHealthInputs(ctx),
			&now,
			store.NextSliceSeq(),
		)
		store.Feed.PublishBoard(slice)
		handled |= protocol.SliceMaskBoard
		rawSessions = shared.OverlaidSessions
	}

	if wantSessions {
		views := make([]protocol.SessionView, 0, len(rawSessions))
		for _, s := range rawSessions {
			views = append(views, sessionToView(s))
		}
		store.Feed.PublishSessions(protocol.SessionsSlice{
			Seq:      store.NextSliceSeq(),
			Sessions: views,
			Machines: agents.MachineList(ctx),
		})
		handled |= protocol.SliceMaskSessions
	}

	return handled
}
