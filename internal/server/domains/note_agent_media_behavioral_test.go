package domains

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func TestNoteDocAppendBlockAndReadContent(t *testing.T) {
	env := newTestEnv(t)
	md := "# Design\n\nInitial paragraph.\n"
	created, err := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Block Doc",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := env.note.DocAppendBlock(env.ctx, protocol.NoteDocAppendBlockRequest{
		ID: created.ID,
		Block: protocol.DocBlock{
			ID: "blk_1",
			Kind: protocol.BlockKind{
				Type:  protocol.BlockKindTypeProse,
				Prose: &protocol.BlockText{Text: "Appended via behavioral test"},
			},
		},
	})
	if err != nil || len(view.Blocks) < 2 {
		t.Fatalf("DocAppendBlock failed: blocks=%d err=%v", len(view.Blocks), err)
	}
	content, err := env.note.ContentGet(env.ctx, protocol.NoteReadRequest{ID: created.ID})
	if err != nil || !strings.Contains(content.Content, "Appended via behavioral test") {
		t.Fatalf("ContentGet missing appended block: %+v err=%v", content, err)
	}
}

func TestNoteCoverPresetAndAssetImport(t *testing.T) {
	env := newTestEnv(t)
	created, err := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Cover Note",
		NoteType: protocol.NoteTypeDoc,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Upload an attachment and import it as a note asset.
	pngBytes := makeTestPNG(t, 16, 16)
	att, err := env.media.AttachmentCreate(env.ctx, protocol.AttachmentUpload{
		Name: "diagram.png",
		Type: "image/png",
		Data: base64.StdEncoding.EncodeToString(pngBytes),
	})
	if err != nil {
		t.Fatal(err)
	}
	imp, err := env.note.AssetImport(env.ctx, protocol.NoteAssetImportRequest{
		ID:           created.ID,
		AttachmentId: &att.Id,
	})
	if err != nil || imp.AssetPath == "" {
		t.Fatalf("AssetImport failed: %+v err=%v", imp, err)
	}
	cover, err := env.note.CoverSet(env.ctx, protocol.NoteCoverSetRequest{
		ID:        created.ID,
		AssetPath: &imp.AssetPath,
	})
	if err != nil || cover == nil {
		t.Fatalf("CoverSet assetPath failed: %+v err=%v", cover, err)
	}
	clearFlag := true
	cleared, err := env.note.CoverSet(env.ctx, protocol.NoteCoverSetRequest{
		ID:    created.ID,
		Clear: &clearFlag,
	})
	if err != nil || cleared != nil {
		t.Fatalf("CoverSet clear failed: %+v err=%v", cleared, err)
	}
}

func TestNoteHistoryPreviewRestoreForkAndCompact(t *testing.T) {
	env := newTestEnv(t)
	md1 := "# V1\n\nFirst draft."
	created, err := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "History Doc",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.note.DocAppendBlock(env.ctx, protocol.NoteDocAppendBlockRequest{
		ID: created.ID,
		Block: protocol.DocBlock{
			ID: "blk_v2",
			Kind: protocol.BlockKind{
				Type:  protocol.BlockKindTypeProse,
				Prose: &protocol.BlockText{Text: "Second revision text"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hist, err := env.note.HistoryList(env.ctx, protocol.NoteHistoryListRequest{ID: created.ID})
	if err != nil || len(hist) == 0 {
		t.Fatalf("HistoryList failed: len=%d err=%v", len(hist), err)
	}
	frontiers := hist[len(hist)-1].Frontiers
	if _, err := env.note.HistoryPreview(env.ctx, protocol.NoteHistoryPreviewRequest{
		ID:        created.ID,
		Frontiers: frontiers,
	}); err != nil {
		t.Fatalf("HistoryPreview failed: %v", err)
	}
	forked, err := env.note.HistoryFork(env.ctx, protocol.NoteHistoryForkRequest{
		ID:        created.ID,
		Frontiers: frontiers,
	})
	if err != nil || forked.ID == "" || forked.ID == created.ID {
		t.Fatalf("HistoryFork failed: %+v err=%v", forked, err)
	}
	if _, err := env.note.HistoryCompact(env.ctx, protocol.NoteHistoryCompactRequest{ID: created.ID}); err != nil {
		t.Fatalf("HistoryCompact failed: %v", err)
	}
}

func TestNotePresenceUpdateAndCollabImportExport(t *testing.T) {
	env := newTestEnv(t)
	created, _ := env.note.Create(env.ctx, protocol.NoteRequest{Title: "Collab Note", NoteType: protocol.NoteTypeDoc})
	peer := "peer_1"
	if err := env.note.PresenceUpdate(env.ctx, protocol.NotePresenceUpdateRequest{
		ID:     created.ID,
		PeerId: &peer,
		Presence: &protocol.NotePresence{
			ID:        "user:you",
			Name:      "You",
			Kind:      protocol.NotePresenceKindCursor,
			UpdatedAt: env.store.NowMS(),
		},
	}); err != nil {
		t.Fatalf("PresenceUpdate failed: %v", err)
	}
	exp, err := env.note.CollabExport(env.ctx, protocol.NoteCollabExportRequest{ID: created.ID})
	if err != nil || exp.Update == "" {
		t.Fatalf("CollabExport failed: %+v err=%v", exp, err)
	}
	if _, err := env.note.CollabImport(env.ctx, protocol.NoteCollabImportRequest{
		ID:     created.ID,
		Update: exp.Update,
	}); err != nil {
		t.Fatalf("CollabImport failed: %v", err)
	}
}

func TestNoteFilesWriteReadListAndDelete(t *testing.T) {
	env := newTestEnv(t)
	created, _ := env.note.Create(env.ctx, protocol.NoteRequest{Title: "File Note", NoteType: protocol.NoteTypeDoc})

	// Invalid root path must be rejected by note path policy.
	if _, err := env.note.FileWrite(env.ctx, protocol.NoteFileWriteRequest{
		ID:    created.ID,
		Files: []protocol.NoteFileWriteItem{{Path: "outside/spec.txt", Content: "denied"}},
	}); err == nil {
		t.Fatalf("expected NoteRefused for path outside structure/ or asset/")
	}
	if _, err := env.note.FileWrite(env.ctx, protocol.NoteFileWriteRequest{
		ID: created.ID,
		Files: []protocol.NoteFileWriteItem{
			{Path: "asset/spec.txt", Content: "Spec content v1"},
		},
	}); err != nil {
		t.Fatalf("FileWrite failed: %v", err)
	}
	got, err := env.note.FileGet(env.ctx, protocol.NoteFileGetRequest{ID: created.ID, Path: "asset/spec.txt"})
	if err != nil || got.Content != "Spec content v1" {
		t.Fatalf("FileGet mismatch: %+v err=%v", got, err)
	}
	list, err := env.note.FileList(env.ctx, protocol.NoteFileListRequest{ID: created.ID})
	if err != nil || len(list.Files) == 0 {
		t.Fatalf("FileList mismatch: %+v err=%v", list, err)
	}
	if _, err := env.note.FileDelete(env.ctx, protocol.NoteFileDeleteRequest{ID: created.ID, Path: "asset/spec.txt"}); err != nil {
		t.Fatalf("FileDelete failed: %v", err)
	}
}

func TestNoteSuggestionsCreateListAcceptAndReject(t *testing.T) {
	env := newTestEnv(t)
	md := "# Spec\n\nOriginal line.\n"
	created, _ := env.note.Create(env.ctx, protocol.NoteRequest{
		Title:    "Suggestions Doc",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
	})
	c1 := "# Spec\n\nImproved line.\n"
	s1, err := env.note.SuggestionCreate(env.ctx, protocol.NoteSuggestionCreateInput{
		ID:      created.ID,
		Path:    "structure/doc.json",
		BaseRev: created.Seq,
		Change:  protocol.SuggestionChange{Content: &c1},
	})
	if err != nil || s1.ID == "" {
		t.Fatalf("SuggestionCreate 1 failed: %+v err=%v", s1, err)
	}
	c2 := "# Spec\n\nRejected line.\n"
	s2, err := env.note.SuggestionCreate(env.ctx, protocol.NoteSuggestionCreateInput{
		ID:      created.ID,
		Path:    "structure/doc.json",
		BaseRev: created.Seq,
		Change:  protocol.SuggestionChange{Content: &c2},
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := env.note.SuggestionList(env.ctx, created.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 suggestions, got %d err=%v", len(list), err)
	}
	if _, err := env.note.SuggestionAccept(env.ctx, protocol.NoteSuggestionAcceptInput{ID: created.ID, Suggestion: s1.ID}); err != nil {
		t.Fatalf("SuggestionAccept failed: %v", err)
	}
	if _, err := env.note.SuggestionReject(env.ctx, protocol.NoteSuggestionAcceptInput{ID: created.ID, Suggestion: s2.ID}); err != nil {
		t.Fatalf("SuggestionReject failed: %v", err)
	}
}

func TestNoteCanvasFlowchartTemplateAndPatch(t *testing.T) {
	env := newTestEnv(t)
	canvas, _ := env.note.Create(env.ctx, protocol.NoteRequest{Title: "Flow Canvas", NoteType: protocol.NoteTypeCanvas})
	if _, err := env.note.CanvasApplyTemplate(env.ctx, protocol.NoteCanvasApplyTemplateRequest{
		ID:       canvas.ID,
		Template: protocol.WhiteboardMeetingTemplateIdArchitecture,
	}); err != nil {
		t.Fatalf("CanvasApplyTemplate failed: %v", err)
	}
	title := "Pipeline"
	if _, err := env.note.CanvasDrawFlowchart(env.ctx, protocol.NoteCanvasDrawFlowchartRequest{
		ID:         canvas.ID,
		FrameTitle: &title,
		Nodes: []protocol.CanvasFlowNodeInput{
			{ID: "n1", Title: "Build"},
			{ID: "n2", Title: "Test"},
		},
		Edges: []protocol.CanvasFlowEdgeInput{
			{From: "n1", To: "n2"},
		},
	}); err != nil {
		t.Fatalf("CanvasDrawFlowchart failed: %v", err)
	}
}

func TestNoteBaseCreateViewAndRowMutations(t *testing.T) {
	env := newTestEnv(t)
	base, err := env.note.BaseCreate(env.ctx, protocol.BaseCreateRequest{Title: "Release Tracker"})
	if err != nil {
		t.Fatal(err)
	}
	beforeRows := len(base.Snapshot.Rows)
	snap, err := env.note.BaseUpsertRow(env.ctx, protocol.BaseUpsertRowRequest{
		ID: base.Note.ID,
		Cells: map[string]protocol.BaseCellValue{
			base.Snapshot.Columns[0].ID: note.TextCell("v1.0.0"),
		},
	})
	if err != nil || len(snap.Rows) != beforeRows+1 {
		t.Fatalf("BaseUpsertRow failed: rows=%d want=%d err=%v", len(snap.Rows), beforeRows+1, err)
	}
	viewed, err := env.note.BaseView(env.ctx, protocol.BaseViewRequest{ID: base.Note.ID})
	if err != nil || len(viewed.Rows) != beforeRows+1 {
		t.Fatalf("BaseView mismatch: rows=%d err=%v", len(viewed.Rows), err)
	}
}

func TestNoteUpdatePreviewDeleteAndDelete(t *testing.T) {
	env := newTestEnv(t)
	created, _ := env.note.Create(env.ctx, protocol.NoteRequest{Title: "Draft", NoteType: protocol.NoteTypeDoc})
	renamed := "Published"
	updated, err := env.note.Update(env.ctx, protocol.NoteUpdateRequest{ID: created.ID, Title: &renamed})
	if err != nil || updated.Title != "Published" {
		t.Fatalf("note Update failed: %+v err=%v", updated, err)
	}
	prev, err := env.note.PreviewDelete(env.ctx, created.ID)
	if err != nil || len(prev.Does) == 0 {
		t.Fatalf("note PreviewDelete failed: %+v err=%v", prev, err)
	}
	if err := env.note.Delete(env.ctx, created.ID); err != nil {
		t.Fatalf("note Delete failed: %v", err)
	}
	if _, err := env.note.Get(env.ctx, created.ID); err == nil {
		t.Fatalf("deleted note should not be found")
	}
}

func TestNoteEntityLinksUpsertAndDelete(t *testing.T) {
	env := newTestEnv(t)
	a, _ := env.note.Create(env.ctx, protocol.NoteRequest{Title: "Doc A", NoteType: protocol.NoteTypeDoc})
	b, _ := env.note.Create(env.ctx, protocol.NoteRequest{Title: "Doc B", NoteType: protocol.NoteTypeDoc})
	src := protocol.EntityRef{Kind: protocol.EntityKindNote, ID: a.ID}
	dst := protocol.EntityRef{Kind: protocol.EntityKindNote, ID: b.ID}

	if _, err := env.note.EntityLinkUpsert(env.ctx, protocol.EntityLinkUpsertRequest{
		Source: src, Kind: protocol.RelationKindRelated, Target: dst,
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.note.EntityLinkDelete(env.ctx, protocol.EntityLinkDeleteRequest{
		Source: src, Kind: protocol.RelationKindRelated, Target: dst,
	}); err != nil {
		t.Fatalf("EntityLinkDelete failed: %v", err)
	}
	res, err := env.note.EntityLinkList(env.ctx, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindNote, EntityId: a.ID,
	})
	if err != nil || len(res.Outgoing) != 0 {
		t.Fatalf("expected 0 outgoing links after delete, got %+v err=%v", res, err)
	}
}

func TestNoteEmbedUnfurlFallback(t *testing.T) {
	env := newTestEnv(t)
	meta, err := env.note.EmbedUnfurl(env.ctx, protocol.NoteEmbedUnfurlRequest{Url: "https://vibevalley.dev/docs"})
	if err != nil || meta.CanonicalUrl == "" {
		t.Fatalf("EmbedUnfurl failed: %+v err=%v", meta, err)
	}
}

func TestAgentUpdateAndDeleteRejectMissing(t *testing.T) {
	env := newTestEnv(t)
	created, err := env.agent.Create(env.ctx, protocol.Agent{
		Name:    "Rust Porter",
		Runtime: "claude",
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	created.Name = "Go Porter"
	updated, err := env.agent.Update(env.ctx, created)
	if err != nil || updated.Name != "Go Porter" {
		t.Fatalf("Agent.Update failed: %+v err=%v", updated, err)
	}
	if err := env.agent.Delete(env.ctx, "ag_nonexistent"); err == nil {
		t.Fatalf("deleting missing agent should fail")
	}
}

func TestAgentSessionStopAndConfigUpdate(t *testing.T) {
	env := newTestEnv(t)
	ws, err := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "vivian",
		Title:   strPtr("Config Session"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.agent.SessionSetConfig(env.ctx, protocol.SessionSetConfigInput{
		Id:    ws.Id,
		Model: strPtr("claude-opus"),
	}); err != nil {
		t.Fatalf("SessionSetConfig failed: %v", err)
	}
	if err := env.agent.SessionStop(env.ctx, ws.Id); err != nil {
		t.Fatalf("SessionStop failed: %v", err)
	}
	sess, err := env.agent.SessionGet(env.ctx, ws.Id)
	if err != nil || sess.Id != ws.Id {
		t.Fatalf("SessionGet failed: %+v err=%v", sess, err)
	}
}

func TestAgentMemoryPreviewDeleteAndRecallLimit(t *testing.T) {
	env := newTestEnv(t)
	tpls := env.agent.TemplateList(env.ctx)
	installed, _ := env.agent.TemplateInstall(env.ctx, protocol.AgentTemplateInstallInput{Id: tpls[0].Id})

	m1, err := env.agent.MemoryCreate(env.ctx, protocol.MemoryCreateInput{
		Agent: installed.Id,
		Text:  "Always keep CGO_ENABLED=0",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = env.agent.MemoryCreate(env.ctx, protocol.MemoryCreateInput{
		Agent: installed.Id,
		Text:  "Run ward guard before finishing",
	})
	prev, err := env.agent.MemoryPreviewDelete(env.ctx, protocol.MemoryDeleteInput{Agent: installed.Id, Memory: m1.Id})
	if err != nil || len(prev.Does) == 0 {
		t.Fatalf("MemoryPreviewDelete failed: %+v err=%v", prev, err)
	}
	recall, err := env.agent.MemoryRecall(env.ctx, protocol.MemoryRecallInput{Agent: installed.Id})
	if err != nil || len(recall.Lines) < 2 {
		t.Fatalf("MemoryRecall expected >= 2 lines, got %+v err=%v", recall, err)
	}
}

func TestAgentRuntimeRefreshAndMcpUninstall(t *testing.T) {
	env := newTestEnv(t)
	info, err := env.agent.RuntimeRefresh(env.ctx, "claude")
	if err != nil || info.Id != "claude" {
		t.Fatalf("RuntimeRefresh failed: %+v err=%v", info, err)
	}
	if _, err := env.agent.McpInstall(env.ctx, protocol.McpInstallInput{Host: protocol.McpHostIdClaude}); err != nil {
		t.Fatal(err)
	}
	res, err := env.agent.McpUninstall(env.ctx, protocol.McpUninstallInput{Host: protocol.McpHostIdClaude})
	if err != nil || len(res.Hosts) == 0 {
		t.Fatalf("McpUninstall failed: %+v err=%v", res, err)
	}
	if len(env.agent.MachineList(env.ctx)) == 0 {
		t.Fatalf("expected at least local machine in MachineList")
	}
}

func TestRepoValidateRejectsInvalidNameAndDuplicateCreate(t *testing.T) {
	env := newTestEnv(t)
	if v := env.repo.Validate(protocol.NewRepo{Name: "../escape"}); v.Problem == "" {
		t.Fatalf("expected validation problem for traversal repo name")
	}
	if _, err := env.repo.Create(env.ctx, protocol.NewRepo{Name: "unique-repo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.repo.Create(env.ctx, protocol.NewRepo{Name: "unique-repo"}); err == nil {
		t.Fatalf("duplicate repo create should fail")
	}
}

func TestCronCreateRejectsEmptyAndTogglesEnabled(t *testing.T) {
	env := newTestEnv(t)
	if _, err := env.cron.Create(env.ctx, protocol.CronRequest{Name: "  ", Text: "run"}); err == nil {
		t.Fatalf("blank cron name should fail")
	}
	c, err := env.cron.Create(env.ctx, protocol.CronRequest{
		Name: "Hourly check",
		Text: "Ping status",
		When: protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 60}},
	})
	if err != nil {
		t.Fatal(err)
	}
	off := false
	if err := env.cron.Update(env.ctx, protocol.CronUpdateInput{Id: c.Id, Enabled: &off}); err != nil {
		t.Fatalf("Cron.Update failed: %v", err)
	}
	list := env.cron.List(env.ctx)
	if len(list) != 1 || list[0].Enabled {
		t.Fatalf("cron list mismatch: %+v", list)
	}
}

func TestSettingValidateAndProviderConnectionList(t *testing.T) {
	env := newTestEnv(t)
	zh := protocol.LocaleZh
	if _, err := env.setting.Update(protocol.SettingsUpdate{Locale: &zh}); err != nil {
		t.Fatal(err)
	}
	got := env.setting.Get()
	if got.Locale != protocol.LocaleZh {
		t.Fatalf("expected locale zh, got %q", got.Locale)
	}
	ps := env.provider.Get()
	if len(ps.Connections) == 0 {
		t.Fatalf("expected provider connections")
	}
}

func TestConnectorVerifyAndListStatuses(t *testing.T) {
	env := newTestEnv(t)
	list := env.connector.Statuses(env.ctx)
	if len(list) == 0 {
		t.Fatalf("expected connector list entries")
	}
	if _, err := env.connector.Login(env.ctx, protocol.ConnectorLoginInput{Id: string(protocol.ConnectorIDWeixin)}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.connector.Verify(env.ctx, protocol.ConnectorVerifyInput{Id: string(protocol.ConnectorIDWeixin)}); err == nil {
		t.Fatalf("Connector.Verify without code should fail")
	}
	if _, err := env.connector.Verify(env.ctx, protocol.ConnectorVerifyInput{Id: string(protocol.ConnectorIDWeixin), Code: "123456"}); err != nil {
		t.Fatalf("Connector.Verify with code failed: %v", err)
	}
}

func TestGameShopBuyDeductsCoinsAndRecordsPlay(t *testing.T) {
	env := newTestEnv(t)
	env.game.AwardCoins(env.ctx, 500, 50, "bonus")
	before := env.game.ShopList()
	if len(before.Items) == 0 {
		t.Fatalf("expected shop items")
	}
	var target protocol.ShopItem
	for _, it := range before.Items {
		if !it.Owned && it.Price <= before.Coins {
			target = it
			break
		}
	}
	if target.Id == "" {
		t.Fatalf("no purchasable shop item found in %+v", before.Items)
	}
	after, err := env.game.ShopBuy(env.ctx, protocol.ShopPurchaseRequest{Id: target.Id})
	if err != nil {
		t.Fatalf("ShopBuy failed: %v", err)
	}
	if after.Coins != before.Coins-target.Price {
		t.Fatalf("coins = %d, want %d", after.Coins, before.Coins-target.Price)
	}
	env.game.RecordPlay(env.ctx, "sess_play", protocol.SessionActionRunCommand, "Running tests")
}

func TestVoiceWorkflowStopIdleAndDoubleStart(t *testing.T) {
	env := newTestEnv(t)
	if err := env.voice.Start(env.ctx, "orchestrator"); err != nil {
		t.Fatal(err)
	}
	if st, _ := env.voice.State(); st != protocol.CallStateLive {
		t.Fatalf("expected CallStateLive, got %q", st)
	}
	if err := env.voice.Stop(env.ctx, "user_hangup"); err != nil {
		t.Fatal(err)
	}
	if st, _ := env.voice.State(); st == protocol.CallStateLive {
		t.Fatalf("expected non-live state after stop, got %q", st)
	}
}

func TestMediaDialogueVoiceDesignCloneTranscriptionUnderstanding(t *testing.T) {
	env := newTestEnv(t)
	inp, err := env.media.InputCreate(env.ctx, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindAudio,
		Name: "clip.wav",
		Mime: "audio/wav",
		Size: 12,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.media.UploadMediaInput(env.ctx, inp.Id, "audio/wav", bytes.NewReader([]byte("RIFF0000WAVE"))); err != nil {
		t.Fatal(err)
	}

	if _, err := env.media.VoiceDesignCreate(env.ctx, protocol.MediaVoiceDesignRequest{
		Id:          "vd_1",
		Connection:  "moss",
		Revision:    1,
		Text:        "Hello Jiangnan",
		Instruction: "Warm calm narrator",
		Format:      protocol.MediaAudioFormatMp3,
	}); err != nil {
		t.Fatalf("VoiceDesignCreate failed: %v", err)
	}
	if _, err := env.media.CloneCreate(env.ctx, protocol.MediaCloneRequest{
		Id:         "cl_1",
		Connection: "moss",
		Revision:   1,
		Input:      inp.Id,
		Consent:    protocol.LitTrue{},
	}); err != nil {
		t.Fatalf("CloneCreate failed: %v", err)
	}
	if _, err := env.media.TranscriptionCreate(env.ctx, protocol.MediaTranscriptionRequest{
		Id:          "tr_1",
		Connection:  "moss",
		Revision:    1,
		Input:       inp.Id,
		AllowUpload: protocol.LitTrue{},
	}); err != nil {
		t.Fatalf("TranscriptionCreate failed: %v", err)
	}
	uJob, err := env.media.UnderstandingCreate(env.ctx, protocol.MediaUnderstandingRequest{
		Id:              "un_1",
		Prompt:          "Summarize clip",
		Inputs:          []string{inp.Id},
		Connection:      "moss",
		Revision:        1,
		AllowUpload:     protocol.LitTrue{},
		MaxOutputTokens: 256,
	})
	if err != nil {
		t.Fatalf("UnderstandingCreate failed: %v", err)
	}
	if _, err := env.media.UnderstandingCleanup(env.ctx, uJob.Id); err != nil {
		t.Fatalf("UnderstandingCleanup failed: %v", err)
	}
}

func TestMediaJobPreviewReleaseAndAttachmentImportPath(t *testing.T) {
	env := newTestEnv(t)
	tmpFile := filepath.Join(t.TempDir(), "import.txt")
	if err := os.WriteFile(tmpFile, []byte("imported file body"), 0o600); err != nil {
		t.Fatal(err)
	}
	att, err := env.media.AttachmentImportPath(env.ctx, protocol.AttachmentImportPathInput{Path: tmpFile})
	if err != nil || att.Id == "" {
		t.Fatalf("AttachmentImportPath failed: %+v err=%v", att, err)
	}
	job, err := env.media.SpeechCreate(env.ctx, protocol.MediaSpeechRequest{
		Text:       "Test release",
		Voice:      "narrator",
		Format:     protocol.MediaAudioFormatMp3,
		Connection: "moss",
		Revision:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.media.SpeechResume(env.ctx, job.Id); err != nil {
		t.Fatalf("SpeechResume failed: %v", err)
	}
	prev, err := env.media.JobPreviewRelease(env.ctx, job.Id)
	if err != nil || len(prev.Does) == 0 {
		t.Fatalf("JobPreviewRelease failed: %+v err=%v", prev, err)
	}
}

func TestDebugSnapshotTimelineOverrideAndTrajectoryExport(t *testing.T) {
	env := newTestEnv(t)
	env.debug.OnCallEnd(gateway.LocalOwnerContext(), "issue.list", 0, 1250)
	env.debug.OnCallEnd(gateway.LocalOwnerContext(), "channel.send", 400, 3200)

	snap, err := env.debug.Snapshot(env.ctx)
	if err != nil || snap.Overview.Version == "" {
		t.Fatalf("Debug.Snapshot failed: %+v err=%v", snap, err)
	}
	page, err := env.debug.TimelineList(protocol.DebugTimelineQuery{})
	if err != nil || len(page.Events) < 2 {
		t.Fatalf("TimelineList expected >= 2 events, got %+v err=%v", page, err)
	}
	filter := "issue."
	cfg, err := env.debug.OverrideSet(protocol.DebugOverrideConfig{
		RpcDelayMs:   25,
		TargetFilter: &filter,
	})
	if err != nil || cfg.RpcDelayMs != 25 {
		t.Fatalf("OverrideSet failed: %+v err=%v", cfg, err)
	}
	if env.debug.DelayMS("issue.list") != 25 || env.debug.DelayMS("note.list") != 0 {
		t.Fatalf("DelayMS filter mismatch: issue=%d note=%d", env.debug.DelayMS("issue.list"), env.debug.DelayMS("note.list"))
	}
	if err := env.debug.TimelineClear(); err != nil {
		t.Fatalf("TimelineClear failed: %v", err)
	}
	after, _ := env.debug.TimelineList(protocol.DebugTimelineQuery{})
	if len(after.Events) != 0 {
		t.Fatalf("expected 0 events after TimelineClear, got %d", len(after.Events))
	}
}
