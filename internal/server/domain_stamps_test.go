package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestProjectorPublishOpsStampsWithoutCronOrMedia(t *testing.T) {
	f := feed.NewStateFeed()
	defer f.Close()

	env := &serverEnv{
		SQL:  nil,
		Feed: f,
	}
	// Flush requires env.SQL != nil, so verify publishOps directly AND verify Flush
	// with empty serverServices (cron == nil && media == nil).
	f.BumpDomain(protocol.StampSettings, protocol.StampNotes)
	p := newProjector(env, &serverServices{})
	p.publishOps(context.Background())

	ops := f.Ops().Load().Data
	if ops.Stamps.Settings != 1 || ops.Stamps.Notes != 1 {
		t.Fatalf("expected OpsSlice.Stamps settings=1 notes=1, got %+v", ops.Stamps)
	}
}

func TestDomainStampsMultiActorInvalidationPropagatesToOpsSlice(t *testing.T) {
	ctx := context.Background()
	cfg := ConfigForTest(t.TempDir())
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(ctx, cfg, TestOverrides{
		Clock:        kitcore.NewManualClock(1765503000000),
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(closeCtx)
	})

	opsCh, unsubOps, ok := app.Feed().SubscribeKind(protocol.SliceKindOps)
	if !ok {
		t.Fatalf("SubscribeKind(ops) failed")
	}
	defer unsubOps()

	before := app.Feed().Stamps()

	// 1. Settings write via Router (e.g. Desktop UI / CLI).
	loc := protocol.LocaleEn
	_ = callServerTyped[protocol.SettingsStatus](t, app, protocol.EndpointSettingUpdate, protocol.SettingsUpdate{Locale: &loc})

	// 2. Provider write via Router.
	prov := callServerTyped[protocol.ProviderStatus](t, app, protocol.EndpointProviderGet, nil)
	_ = callServerTyped[protocol.ProviderStatus](t, app, protocol.EndpointProviderUpdate, protocol.ProviderUpdate{
		Revision: prov.Revision,
	})

	// 3. Agent, Skill, Runtime, Memory writes via Router.
	ag := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "Stamp Tester",
		Code:        "stamptester",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
	})
	_ = callServerTyped[protocol.Skill](t, app, protocol.EndpointSkillCreate, protocol.Skill{Name: "stamp-skill", Body: "body"})
	_ = callServerTyped[protocol.RuntimeInfo](t, app, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: "vivian"})
	_ = callServerTyped[protocol.Memory](t, app, protocol.EndpointMemoryCreate, protocol.MemoryCreateInput{Agent: ag.Id, Text: "remember stamps"})

	// 4. Repo & Project writes.
	_ = callServerTyped[protocol.RepoSummary](t, app, protocol.EndpointRepoCreate, protocol.NewRepo{Name: "stamp-repo"})
	_ = callServerTyped[protocol.Project](t, app, protocol.EndpointProjectCreate, protocol.ProjectCreateInput{Name: "Stamp Project"})

	// 5. Note write (e.g. MCP / Session actor).
	_ = callServerTyped[protocol.Note](t, app, protocol.EndpointNoteCreate, protocol.NoteRequest{Title: "Stamp Note", NoteType: protocol.NoteTypeDoc})

	// 6. Issue write (orchestrator actor).
	rawIss, err := json.Marshal(protocol.IssueRequest{Title: "Stamp Issue"})
	if err != nil {
		t.Fatalf("marshal issue request: %v", err)
	}
	if env := app.Router().Call(ctx, gateway.CallerContext{Caller: protocol.CallerOrchestrator}, protocol.EndpointIssueCreate.Op(), rawIss); env.BizCode != 0 {
		t.Fatalf("orchestrator issue.create failed: %+v", env)
	}

	// 7. Channel write.
	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{Name: "stamp-chan"})

	// 8. Connector write.
	_ = callServerTyped[protocol.ConnectorStatus](t, app, protocol.EndpointConnectorChannelSet, protocol.ConnectorChannelSetInput{Id: "weixin", Channel: chID})

	// 9. Media input write.
	_ = callServerTyped[protocol.MediaInput](t, app, protocol.EndpointMediaInputCreate, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindImage,
		Name: "stamp.png",
		Mime: "image/png",
		Size: 64,
	})

	// Wait for the debounced OpsSlice flush to publish the bumped stamps (or flush synchronously as fallback).
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	var published protocol.DomainStamps
	for {
		published = app.Feed().Ops().Load().Data.Stamps
		if published.Settings > before.Settings &&
			published.Providers > before.Providers &&
			published.Agents > before.Agents &&
			published.Skills > before.Skills &&
			published.Runtimes > before.Runtimes &&
			published.Memory > before.Memory &&
			published.Repos > before.Repos &&
			published.Projects > before.Projects &&
			published.Notes > before.Notes &&
			published.Issues > before.Issues &&
			published.Channels > before.Channels &&
			published.Connectors > before.Connectors &&
			published.Media > before.Media {
			break
		}
		select {
		case <-opsCh:
		case <-deadline.C:
			t.Fatalf("timed out waiting for OpsSlice.Stamps propagation:\nbefore:    %+v\npublished: %+v\nfeed:      %+v", before, published, app.Feed().Stamps())
		}
	}
}
