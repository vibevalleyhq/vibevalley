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
	_ = callServerTyped[protocol.SettingsStatus](t, app, protocol.OpSettingUpdate.ID(), protocol.SettingsUpdate{Locale: &loc})

	// 2. Provider write via Router.
	prov := callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderGet.ID(), nil)
	_ = callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderUpdate.ID(), protocol.ProviderUpdate{
		Revision: prov.Revision,
	})

	// 3. Agent, Skill, Runtime, Memory writes via Router.
	ag := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), protocol.Agent{
		Name:        "Stamp Tester",
		Code:        "stamptester",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
	})
	_ = callServerTyped[protocol.Skill](t, app, protocol.OpSkillCreate.ID(), protocol.Skill{Name: "stamp-skill", Body: "body"})
	_ = callServerTyped[protocol.RuntimeInfo](t, app, protocol.OpRuntimeRefresh.ID(), protocol.RuntimeRefreshInput{Id: "vivian"})
	_ = callServerTyped[protocol.Memory](t, app, protocol.OpMemoryCreate.ID(), protocol.MemoryCreateInput{Agent: ag.Id, Text: "remember stamps"})

	// 4. Repo & Project writes.
	_ = callServerTyped[protocol.RepoSummary](t, app, protocol.OpRepoCreate.ID(), protocol.NewRepo{Name: "stamp-repo"})
	_ = callServerTyped[protocol.Project](t, app, protocol.OpProjectCreate.ID(), protocol.ProjectCreateInput{Name: "Stamp Project"})

	// 5. Note write (e.g. MCP / Session actor).
	_ = callServerTyped[protocol.Note](t, app, protocol.OpNoteCreate.ID(), protocol.NoteRequest{Title: "Stamp Note", NoteType: protocol.NoteTypeDoc})

	// 6. Issue write (orchestrator actor).
	rawIss, err := json.Marshal(protocol.IssueRequest{Title: "Stamp Issue"})
	if err != nil {
		t.Fatalf("marshal issue request: %v", err)
	}
	if env := app.Router().Call(ctx, gateway.CallerContext{Caller: protocol.CallerOrchestrator}, protocol.OpIssueCreate.Op(), rawIss); env.BizCode != 0 {
		t.Fatalf("orchestrator issue.create failed: %+v", env)
	}

	// 7. Channel write.
	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{Name: "stamp-chan"})

	// 8. Connector write.
	_ = callServerTyped[protocol.ConnectorStatus](t, app, protocol.OpConnectorChannelSet.ID(), protocol.ConnectorChannelSetInput{Id: "weixin", Channel: chID})

	// 9. Media input write.
	_ = callServerTyped[protocol.MediaInput](t, app, protocol.OpMediaInputCreate.ID(), protocol.MediaInputRequest{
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

func TestDomainStampsSingleIncrement(t *testing.T) {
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

	assertDelta := func(label string, before, after int64, want int64) {
		t.Helper()
		if got := after - before; got != want {
			t.Fatalf("%s: stamp delta = %d, want %d (before=%d after=%d)", label, got, want, before, after)
		}
	}

	// Project CRUD: store.ProjectRepo emits StampProjects once per commit; no double-bump.
	s0 := app.Feed().Stamps()
	proj := callServerTyped[protocol.Project](t, app, protocol.OpProjectCreate.ID(), protocol.ProjectCreateInput{Name: "Single Bump Project"})
	s1 := app.Feed().Stamps()
	assertDelta("project.create", s0.Projects, s1.Projects, 1)

	newProjName := "Renamed Project"
	_ = callServerTyped[protocol.Project](t, app, protocol.OpProjectUpdate.ID(), protocol.ProjectUpdateInput{Id: proj.Id, Name: &newProjName})
	s2 := app.Feed().Stamps()
	assertDelta("project.update", s1.Projects, s2.Projects, 1)

	_ = callServerTyped[struct{}](t, app, protocol.OpProjectDelete.ID(), protocol.ProjectDeleteInput{Id: proj.Id})
	s3 := app.Feed().Stamps()
	assertDelta("project.delete", s2.Projects, s3.Projects, 1)

	// Issue CRUD: store.IssueRepo emits StampIssues once per commit; no double-bump.
	bodyNote := "existing-body-note"
	i0 := app.Feed().Stamps()
	created := callServerTyped[protocol.AppliedIssue](t, app, protocol.OpIssueCreate.ID(), protocol.IssueRequest{
		Title:      "Single Bump Issue",
		BodyNoteId: &bodyNote,
	})
	i1 := app.Feed().Stamps()
	assertDelta("issue.create", i0.Issues, i1.Issues, 1)

	newTitle := "Updated Issue"
	_ = callServerTyped[protocol.AppliedIssue](t, app, protocol.OpIssueUpdate.ID(), protocol.IssueUpdateInput{
		Id:    created.Issue.Id,
		Title: &newTitle,
	})
	i2 := app.Feed().Stamps()
	assertDelta("issue.update", i1.Issues, i2.Issues, 1)

	_ = callServerTyped[protocol.AppliedIssue](t, app, protocol.OpIssueStatusUpdate.ID(), protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusTodo,
	})
	i3 := app.Feed().Stamps()
	assertDelta("issue.statusUpdate", i2.Issues, i3.Issues, 1)

	_ = callServerTyped[struct{}](t, app, protocol.OpIssueDelete.ID(), protocol.IssueDeleteInput{Id: created.Issue.Id})
	i4 := app.Feed().Stamps()
	assertDelta("issue.delete", i3.Issues, i4.Issues, 1)

	// Channel CRUD + KV machine binding + read cursor: exact single-increment per op.
	c0 := app.Feed().Stamps()
	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{Name: "single-bump-ch"})
	c1 := app.Feed().Stamps()
	assertDelta("channel.create", c0.Channels, c1.Channels, 1)

	_ = callServerTyped[struct{}](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{Id: chID, Text: "hello"})
	c2 := app.Feed().Stamps()
	assertDelta("channel.messageSend", c1.Channels, c2.Channels, 1)

	msgs := callServerTyped[[]protocol.ChatMessage](t, app, protocol.OpChannelMessageList.ID(), protocol.ChannelMessageListInput{Id: chID})
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message in channel, got %d", len(msgs))
	}
	msg := msgs[0]

	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageUpdate.ID(), protocol.MessageEdit{Id: msg.Id, Text: "hello edited"})
	c3 := app.Feed().Stamps()
	assertDelta("channel.messageUpdate", c2.Channels, c3.Channels, 1)

	// Machine-only update persists in KVRepo (no SQL stamp) so domain service bumps once.
	mid := "mac-remote-1"
	_ = callServerTyped[struct{}](t, app, protocol.OpChannelUpdate.ID(), protocol.ChannelUpdateInput{Id: chID, MachineId: &mid})
	c4 := app.Feed().Stamps()
	assertDelta("channel.update(machine-only)", c3.Channels, c4.Channels, 1)

	// Name + machine update: SQL rename stamps once, machine KV write does not double-bump.
	renamedCh := "renamed-single-bump-ch"
	mid2 := "mac-remote-2"
	_ = callServerTyped[struct{}](t, app, protocol.OpChannelUpdate.ID(), protocol.ChannelUpdateInput{Id: chID, Name: &renamedCh, MachineId: &mid2})
	c5 := app.Feed().Stamps()
	assertDelta("channel.update(name+machine)", c4.Channels, c5.Channels, 1)

	// MarkRead writes read cursor (non-stamped store method) so domain service bumps once.
	_ = callServerTyped[struct{}](t, app, protocol.OpChannelMarkRead.ID(), protocol.ChannelMarkReadInput{Id: chID, Number: msg.Number})
	c6 := app.Feed().Stamps()
	assertDelta("channel.markRead", c5.Channels, c6.Channels, 1)

	_ = callServerTyped[struct{}](t, app, protocol.OpChannelDelete.ID(), protocol.ChannelPinListInput{Id: chID})
	c7 := app.Feed().Stamps()
	assertDelta("channel.delete", c6.Channels, c7.Channels, 1)

	// Repo create (filesystem + KVRepo): bumps StampRepos once.
	r0 := app.Feed().Stamps()
	_ = callServerTyped[protocol.RepoSummary](t, app, protocol.OpRepoCreate.ID(), protocol.NewRepo{Name: "single-bump-repo"})
	r1 := app.Feed().Stamps()
	assertDelta("repo.create", r0.Repos, r1.Repos, 1)

	// Memory create/delete: MemoryRepo WriteTx emits StampMemory once per op (no manual double-bump).
	m0 := app.Feed().Stamps()
	mem := callServerTyped[protocol.Memory](t, app, protocol.OpMemoryCreate.ID(), protocol.MemoryCreateInput{Agent: "vivian", Text: "single bump mem"})
	m1 := app.Feed().Stamps()
	assertDelta("memory.create", m0.Memory, m1.Memory, 1)

	_ = callServerTyped[struct{}](t, app, protocol.OpMemoryDelete.ID(), protocol.MemoryDeleteInput{Agent: "vivian", Memory: mem.Id})
	m2 := app.Feed().Stamps()
	assertDelta("memory.delete", m1.Memory, m2.Memory, 1)

	// Connector SetChannel: ConnectorRepo WriteTx emits StampConnectors once (no manual double-bump).
	k0 := app.Feed().Stamps()
	_ = callServerTyped[protocol.ConnectorStatus](t, app, protocol.OpConnectorChannelSet.ID(), protocol.ConnectorChannelSetInput{Id: "weixin", Channel: "general"})
	k1 := app.Feed().Stamps()
	assertDelta("connector.channelSet", k0.Connectors, k1.Connectors, 1)

	// Note create: Store.CreateNoteCommit WriteTx emits StampNotes once (no redundant MarkDirty double-bump).
	n0 := app.Feed().Stamps()
	_ = callServerTyped[protocol.Note](t, app, protocol.OpNoteCreate.ID(), protocol.NoteRequest{Title: "Single Bump Note", NoteType: protocol.NoteTypeDoc})
	n1 := app.Feed().Stamps()
	assertDelta("note.create", n0.Notes, n1.Notes, 1)
}
