package chat_test

import (
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestFormatAndExtractPathMentionsWithFoldersAndSpaces(t *testing.T) {
	dirTok := chat.FormatPathMention("gui/components/chat", true)
	if dirTok != "@gui/components/chat/" {
		t.Fatalf("expected @gui/components/chat/, got %q", dirTok)
	}
	spaceDirTok := chat.FormatPathMention("/Users/alice/My Folder/Sub Dir", true)
	if spaceDirTok != `@"/Users/alice/My Folder/Sub Dir/"` {
		t.Fatalf("expected quoted dir token, got %q", spaceDirTok)
	}
	spaceFileTok := chat.FormatPathMention("docs/Design Spec v2.sql", false)
	if spaceFileTok != `@"docs/Design Spec v2.sql"` {
		t.Fatalf("expected quoted file token, got %q", spaceFileTok)
	}

	draft := chat.AppendPathMentions("帮我检查", []string{dirTok, spaceDirTok, spaceFileTok, dirTok})
	parts := chat.ExtractDraftParts(draft)
	if len(parts) != 3 {
		t.Fatalf("expected 3 deduplicated file/folder parts, got %d: %+v (draft=%q)", len(parts), parts, draft)
	}
	if !parts[0].IsDir || parts[0].Label != "chat/" || parts[0].Path != "gui/components/chat/" {
		t.Fatalf("unexpected folder part[0]: %+v", parts[0])
	}
	if !parts[1].IsDir || parts[1].Label != "Sub Dir/" || parts[1].Path != "/Users/alice/My Folder/Sub Dir/" {
		t.Fatalf("unexpected quoted folder part[1]: %+v", parts[1])
	}
	if parts[2].IsDir || parts[2].Label != "Design Spec v2.sql" || parts[2].Path != "docs/Design Spec v2.sql" {
		t.Fatalf("unexpected quoted file part[2]: %+v", parts[2])
	}

	afterRemove := chat.RemoveDraftPart(draft, spaceDirTok)
	remParts := chat.ExtractDraftParts(afterRemove)
	if len(remParts) != 2 || remParts[0].Path != "gui/components/chat/" || remParts[1].Path != "docs/Design Spec v2.sql" {
		t.Fatalf("unexpected parts after removing quoted dir token: %+v (draft=%q)", remParts, afterRemove)
	}
}

func TestPromptInputDragOverAndDropFilesAndDocumentBadges(t *testing.T) {
	draftSig := myui.NewSignal("@gui/components/chat/ ")
	focusSig := myui.NewSignal(false)
	var dropped []string

	tt := myui.NewTester(func() {
		chat.PromptInput(design.LightPalette, chat.PromptInputProps{
			DraftSig:   draftSig,
			FocusedSig: focusSig,
			ReadSnapshot: func() chat.ComposerSnapshot {
				return chat.ComposerSnapshot{
					RuntimeDisplayName: "Antigravity",
					Attachments: []chat.AttachmentView{
						{
							ID:         "att-pdf-1",
							Name:       "architecture.pdf",
							Mime:       "application/pdf",
							Size:       1536 * 1024,
							IsDocument: true,
						},
					},
					Zh: true,
				}
			},
			OnDropPaths: func(paths []string) {
				dropped = append(dropped, paths...)
			},
		})
	}, 760, 320)
	defer tt.Close()

	tt.Frame()

	if _, ok := tt.Find("chat-att-doc-0"); !ok {
		t.Fatalf("expected document attachment card chat-att-doc-0 to render")
	}
	if !tt.HasText("architecture.pdf") {
		t.Fatalf("expected document filename architecture.pdf in composer attachment strip")
	}
	if !tt.HasText("chat/") {
		t.Fatalf("expected folder mention chip chat/ in composer attachment strip")
	}

	cardRect, ok := tt.Find("chat-composer-card")
	if !ok {
		t.Fatalf("expected chat-composer-card mounted")
	}
	center := cardRect.Center()

	if !tt.DragFiles(center) {
		t.Fatalf("expected PromptInput card to accept dragged files")
	}
	tt.Frame()
	if _, ok := tt.Find("chat-composer-drop-hint"); !ok {
		t.Fatalf("expected chat-composer-drop-hint while dragging files over composer")
	}

	tt.DragFilesOut()
	tt.Frame()
	if _, ok := tt.Find("chat-composer-drop-hint"); ok {
		t.Fatalf("expected chat-composer-drop-hint to clear after DragFilesOut")
	}

	if !tt.DropFiles(center, "/tmp/demo.go", "/tmp/my-folder") {
		t.Fatalf("expected DropFiles on composer card to succeed")
	}
	tt.Frame()
	if !slices.Equal(dropped, []string{"/tmp/demo.go", "/tmp/my-folder"}) {
		t.Fatalf("unexpected dropped paths: %+v", dropped)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
