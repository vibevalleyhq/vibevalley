package board_test

import (
	"reflect"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func dmStrPtr(s string) *string { return &s }
func dmIntPtr(n int64) *int64   { return &n }

func dmRef(kind protocol.GitHubRefKind, origin protocol.GitHubRefOrigin, url string, n int64) protocol.GitHubRef {
	return protocol.GitHubRef{Kind: kind, Origin: origin, Url: url, Repo: "o/r", Number: n, Title: dmStrPtr("T" + url)}
}

func dmPRReceipt(url string, n *int64, summary string) *protocol.DeliveryReceipt {
	return &protocol.DeliveryReceipt{
		Kind:        protocol.DeliveryReceiptKindPullRequest,
		PullRequest: &protocol.DeliveryReceiptPullRequest{Url: url, Number: n, Branch: dmStrPtr("feat/x"), Summary: dmStrPtr(summary)},
	}
}

func dmFinish(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestDeliveryGroupGitHubRefs(t *testing.T) {
	prMade := dmRef(protocol.GitHubRefKindPullRequest, protocol.GitHubRefOriginDelivery, "https://gh/o/r/pull/7", 7)
	issueMention := dmRef(protocol.GitHubRefKindIssue, protocol.GitHubRefOriginMention, "https://gh/o/r/issues/3", 3)
	prMention := dmRef(protocol.GitHubRefKindPullRequest, protocol.GitHubRefOriginMention, "https://gh/o/r/pull/9", 9)
	refs := []protocol.GitHubRef{prMade, issueMention, prMade, prMention, issueMention}

	t.Run("splits by origin and dedupes by url", func(t *testing.T) {
		g := bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Refs: refs, Loaded: true})
		if len(g.Made) != 1 || g.Made[0].Number != 7 {
			t.Fatalf("made = %+v", g.Made)
		}
		if len(g.Mentioned) != 2 || g.Mentioned[0].Number != 3 || g.Mentioned[1].Number != 9 {
			t.Fatalf("mentioned = %+v", g.Mentioned)
		}
		if !g.HasMade || g.ReceiptCard != nil {
			t.Fatalf("hasMade=%v receipt=%v", g.HasMade, g.ReceiptCard)
		}
	})

	t.Run("made PR covers PR receipt by url", func(t *testing.T) {
		r := dmPRReceipt(prMade.Url, nil, "words")
		g := bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Refs: refs, Loaded: true, Receipt: r})
		if g.ReceiptCard != nil || g.PRSummary != "words" {
			t.Fatalf("card=%v summary=%q", g.ReceiptCard, g.PRSummary)
		}
	})

	t.Run("made PR covers PR receipt by number", func(t *testing.T) {
		r := dmPRReceipt("https://other/url", dmIntPtr(7), "n")
		g := bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Refs: refs, Loaded: true, Receipt: r})
		if g.ReceiptCard != nil || g.PRSummary != "n" {
			t.Fatalf("card=%v summary=%q", g.ReceiptCard, g.PRSummary)
		}
	})

	t.Run("mentioned PR does not cover receipt", func(t *testing.T) {
		r := dmPRReceipt(prMention.Url, dmIntPtr(9), "w")
		g := bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Refs: refs, Loaded: true, Receipt: r})
		if g.ReceiptCard != r || g.PRSummary != "" {
			t.Fatalf("card=%v summary=%q", g.ReceiptCard, g.PRSummary)
		}
	})

	t.Run("unread list hides PR receipt, failed list shows it", func(t *testing.T) {
		r := dmPRReceipt("u", nil, "w")
		g := bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Receipt: r})
		if g.ReceiptCard != nil || g.HasMade {
			t.Fatalf("unread: card=%v hasMade=%v", g.ReceiptCard, g.HasMade)
		}
		g = bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Receipt: r, Failed: true})
		if g.ReceiptCard != r || !g.HasMade {
			t.Fatalf("failed: card=%v hasMade=%v", g.ReceiptCard, g.HasMade)
		}
	})

	t.Run("non-PR receipt and answer always count as made", func(t *testing.T) {
		c := &protocol.DeliveryReceipt{Kind: protocol.DeliveryReceiptKindCommit, Commit: &protocol.DeliveryReceiptCommit{Sha: "abc"}}
		g := bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Receipt: c})
		if g.ReceiptCard != c || !g.HasMade {
			t.Fatalf("commit: %+v", g)
		}
		g = bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{HasAnswer: true})
		if !g.HasMade || len(g.Made) != 0 {
			t.Fatalf("answer: %+v", g)
		}
		g = bizboard.GroupGitHubRefs(bizboard.GitHubSectionsInput{Refs: []protocol.GitHubRef{issueMention}, Loaded: true})
		if g.HasMade {
			t.Fatalf("mention only should not be made: %+v", g)
		}
	})
}

func TestDeliveryReceiptHelpers(t *testing.T) {
	if bizboard.DeliveryShortSha("0123456789abcdef") != "0123456789ab" || bizboard.DeliveryShortSha(" abc ") != "abc" {
		t.Fatal("short sha")
	}
	if !bizboard.DeliveryHasCompare("intro\n```compare\nA|B\n```") || bizboard.DeliveryHasCompare("plain ```code``` text") {
		t.Fatal("compare detection")
	}
	m := bizboard.DeliveryReceiptKindMeta(protocol.DeliveryReceiptKindAnswer)
	if m.Icon != "chat" || m.Label != "Answer" {
		t.Fatalf("meta = %+v", m)
	}
	r := dmPRReceipt("u", nil, "sum")
	if bizboard.DeliveryReceiptSummary(*r) != "sum" || bizboard.DeliveryReceiptBranch(*r) != "feat/x" {
		t.Fatal("summary/branch")
	}
	if !reflect.DeepEqual(bizboard.DeliveryReceiptSummary(protocol.DeliveryReceipt{Kind: protocol.DeliveryReceiptKindNote}), "") {
		t.Fatal("empty note summary")
	}
}

func TestDeliveryDeliverPropertyPicker(t *testing.T) {
	var got []protocol.Deliverable
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueDeliverProperty(design.LightPalette, bizboard.IssueDeliverPropertyProps{
				Value:         protocol.DeliverableChange,
				OnSetDelivery: func(next protocol.Deliverable) { got = append(got, next) },
			})
		})
	}, 720, 120)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"issue-deliver-change", "issue-deliver-answer", "issue-deliver-pull_request"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("missing %s", id)
		}
	}
	if err := tt.Click("issue-deliver-change"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("issue-deliver-answer"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("issue-deliver-pull_request"); err != nil {
		t.Fatal(err)
	}
	want := []protocol.Deliverable{protocol.DeliverableAnswer, protocol.DeliverablePullRequest}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v (current value must not fire)", got, want)
	}
	dmFinish(t, tt)
}

func TestDeliveryDeliverPropertyDisabled(t *testing.T) {
	fired := false
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueDeliverProperty(design.LightPalette, bizboard.IssueDeliverPropertyProps{
				Value:         protocol.DeliverableAnswer,
				Disabled:      true,
				OnSetDelivery: func(protocol.Deliverable) { fired = true },
			})
		})
	}, 720, 120)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("issue-deliver-branch"); err != nil {
		t.Fatal(err)
	}
	if fired {
		t.Fatal("disabled picker fired")
	}
	dmFinish(t, tt)
}

func TestDeliveryReceiptCardCommit(t *testing.T) {
	var copied string
	var openedImgs []bizboard.DeliveryImage
	openedIdx := -1
	imgs := []bizboard.DeliveryImage{{ID: "a", Name: "shot-a.png"}, {ID: "b", Name: "shot-b.png"}}
	sha := "0123456789abcdef0123456789abcdef01234567"
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.DeliveryReceiptCard(design.LightPalette, bizboard.DeliveryReceiptCardProps{
				Receipt: protocol.DeliveryReceipt{
					Kind: protocol.DeliveryReceiptKindCommit,
					Commit: &protocol.DeliveryReceiptCommit{
						Sha: sha, Branch: dmStrPtr("main"), Summary: dmStrPtr("Fixed it\n\n```compare\nx\n```"),
					},
				},
				Images:         imgs,
				OnCopy:         func(s string) { copied = s },
				OnOpenLightbox: func(i []bizboard.DeliveryImage, idx int) { openedImgs, openedIdx = i, idx },
			})
		})
	}, 720, 640)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"delivery-receipt", "delivery-receipt-commit-sha", "delivery-receipt-visual-diff-badge", "delivery-receipt-gallery", "delivery-receipt-branch"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("missing %s", id)
		}
	}
	if err := tt.Click(locales.WebBaseRichCopy()); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if copied != sha {
		t.Fatalf("copied %q", copied)
	}
	if err := tt.Click("delivery-receipt-gallery-item-b"); err != nil {
		t.Fatalf("gallery: %v", err)
	}
	if openedIdx != 1 || len(openedImgs) != 2 {
		t.Fatalf("lightbox idx=%d n=%d", openedIdx, len(openedImgs))
	}
	dmFinish(t, tt)
}

func TestDeliveryReceiptCardPRAndNote(t *testing.T) {
	var url, note string
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.DeliveryReceiptCard(design.LightPalette, bizboard.DeliveryReceiptCardProps{
				Receipt:   *dmPRReceipt("https://gh/o/r/pull/12", dmIntPtr(12), "PR words"),
				OnOpenURL: func(u string) { url = u },
			})
			bizboard.DeliveryReceiptCard(design.LightPalette, bizboard.DeliveryReceiptCardProps{
				Receipt: protocol.DeliveryReceipt{
					Kind: protocol.DeliveryReceiptKindNote,
					Note: &protocol.DeliveryReceiptNote{NoteId: "n-1", Title: dmStrPtr("Design")},
				},
				OnOpenNote: func(id string) { note = id },
			})
		})
	}, 720, 640)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("delivery-receipt-pr-link"); err != nil {
		t.Fatal(err)
	}
	if url != "https://gh/o/r/pull/12" {
		t.Fatalf("url %q", url)
	}
	if err := tt.Click("delivery-receipt-note-link"); err != nil {
		t.Fatal(err)
	}
	if note != "n-1" {
		t.Fatalf("note %q", note)
	}
	dmFinish(t, tt)
}

func TestDeliveryAnswerView(t *testing.T) {
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.AnswerView(design.LightPalette, bizboard.AnswerViewProps{Answer: protocol.IssueAnswer{
				Conclusion: "Yes, ship it.",
				Evidence:   []string{"tests pass", "bench ok"},
				Unsure:     []string{"windows"},
				Next:       nil,
			}})
		})
	}, 720, 480)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"issue-answer", "issue-answer-conclusion", "answer-evidence", "answer-unsure"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("missing %s", id)
		}
	}
	if _, ok := tt.Find("answer-next"); ok {
		t.Fatal("empty Next section should be omitted")
	}
	dmFinish(t, tt)
}

func TestDeliveryIssueGitHubSections(t *testing.T) {
	var opened string
	prMade := dmRef(protocol.GitHubRefKindPullRequest, protocol.GitHubRefOriginDelivery, "https://gh/o/r/pull/7", 7)
	mention := dmRef(protocol.GitHubRefKindIssue, protocol.GitHubRefOriginMention, "https://gh/o/r/issues/3", 3)
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueGitHubSections(design.LightPalette, bizboard.IssueGitHubSectionsProps{
				Refs:      []protocol.GitHubRef{prMade, mention},
				Loaded:    true,
				Receipt:   dmPRReceipt(prMade.Url, dmIntPtr(7), "PR words"),
				Answer:    &protocol.IssueAnswer{Conclusion: "ok"},
				OnOpenURL: func(u string) { opened = u },
			})
		})
	}, 720, 900)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{"issue-made", "issue-made-github", "issue-made-pr-summary", "issue-made-answer", "issue-mentioned", "issue-mentioned-card-0"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("missing %s", id)
		}
	}
	if _, ok := tt.Find("delivery-receipt"); ok {
		t.Fatal("PR receipt must be deduped against the Made PR card")
	}
	if err := tt.Click("issue-mentioned-card-0"); err != nil {
		t.Fatal(err)
	}
	if opened != mention.Url {
		t.Fatalf("opened %q", opened)
	}
	dmFinish(t, tt)
}

func TestDeliveryIssueGitHubSectionsEmpty(t *testing.T) {
	tt := myui.NewTester(func() {
		myui.Column().Children(func() {
			bizboard.IssueGitHubSections(design.LightPalette, bizboard.IssueGitHubSectionsProps{Loaded: true})
		})
	}, 480, 240)
	defer tt.Close()
	tt.Frame()
	if _, ok := tt.Find("issue-made"); ok {
		t.Fatal("empty Made should be omitted")
	}
	if _, ok := tt.Find("issue-mentioned"); ok {
		t.Fatal("empty Mentioned should be omitted")
	}
	dmFinish(t, tt)
}
