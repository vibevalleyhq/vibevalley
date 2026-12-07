package memory

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

//go:embed golden/golden.json
var goldenBytes []byte

type goldenFile struct {
	Cuts []struct {
		Text   string   `json:"text"`
		Search []string `json:"search"`
		All    []string `json:"all"`
		Terms  []string `json:"terms"`
	} `json:"cuts"`
	Memories []MemoryRow `json:"memories"`
	Cue      struct {
		Session *string            `json:"session"`
		Repo    string             `json:"repo"`
		Text    string             `json:"text"`
		Skip    []string           `json:"skip"`
		Now     int64              `json:"now"`
		Matches map[string]float64 `json:"matches"`
	} `json:"cue"`
	Picked    []string `json:"picked"`
	Lines     []string `json:"lines"`
	Likeness  float64  `json:"likeness"`
	IsNew     []bool   `json:"isNew"`
	IssueText string   `json:"issueText"`
	Secrets   []string `json:"secrets"`
	Redacted  []string `json:"redacted"`
}

func loadGolden(t *testing.T) goldenFile {
	t.Helper()
	var g goldenFile
	if err := json.Unmarshal(goldenBytes, &g); err != nil {
		t.Fatalf("unmarshal golden.json: %v", err)
	}
	return g
}

func TestCutsAndTermsMatchGolden(t *testing.T) {
	g := loadGolden(t)
	for _, c := range g.Cuts {
		if got := CutSearch(c.Text); !reflect.DeepEqual(got, c.Search) {
			t.Fatalf("CutSearch(%q):\n got: %v\nwant: %v", c.Text, got, c.Search)
		}
		if got := CutAll(c.Text); !reflect.DeepEqual(got, c.All) {
			t.Fatalf("CutAll(%q):\n got: %v\nwant: %v", c.Text, got, c.All)
		}
		if got := TermsList(c.Text); !reflect.DeepEqual(got, c.Terms) {
			t.Fatalf("TermsList(%q):\n got: %v\nwant: %v", c.Text, got, c.Terms)
		}
	}
}

func TestRecallMatchesGolden(t *testing.T) {
	g := loadGolden(t)
	skip := make(map[string]struct{}, len(g.Cue.Skip))
	for _, id := range g.Cue.Skip {
		skip[id] = struct{}{}
	}
	cue := &Cue{
		Session: g.Cue.Session,
		Repo:    g.Cue.Repo,
		Text:    g.Cue.Text,
		Skip:    skip,
		Now:     g.Cue.Now,
		Matches: g.Cue.Matches,
	}
	pickedRows := Pick(g.Memories, cue)
	picked := make([]string, len(pickedRows))
	for i, r := range pickedRows {
		picked[i] = r.ID
	}
	if !reflect.DeepEqual(picked, g.Picked) {
		t.Fatalf("Pick:\n got: %v\nwant: %v", picked, g.Picked)
	}

	lines := make([]string, len(g.Memories))
	for i := range g.Memories {
		lines[i] = LineOf(&g.Memories[i], "web")
	}
	if !reflect.DeepEqual(lines, g.Lines) {
		t.Fatalf("LineOf:\n got: %v\nwant: %v", lines, g.Lines)
	}

	text := g.Cuts[0].Text
	l := Likeness(TermsOf(text), TermsOf("修好登录页的时钟，时区按用户设置"))
	if math.Abs(l-g.Likeness) >= 1e-12 {
		t.Fatalf("Likeness: got %v, want %v", l, g.Likeness)
	}

	candidates := []string{"用户喜欢简短回答", "用户喜欢简短的回答", "完全不同的一句话"}
	isNew := make([]bool, len(candidates))
	for i, c := range candidates {
		isNew[i] = IsNewNote(g.Memories, c, nil)
	}
	if !reflect.DeepEqual(isNew, g.IsNew) {
		t.Fatalf("IsNewNote: got %v, want %v", isNew, g.IsNew)
	}

	issueTxt := IssueMemoryText(strings.Repeat("修好登录页的时钟显示", 12), "改成按用户时区", true)
	if issueTxt != g.IssueText {
		t.Fatalf("IssueMemoryText:\n got: %q\nwant: %q", issueTxt, g.IssueText)
	}
}

func TestRedactionMatchesGolden(t *testing.T) {
	g := loadGolden(t)
	for i, input := range g.Secrets {
		got := Redact(input)
		want := g.Redacted[i]
		if got != want {
			t.Fatalf("Redact(%q):\n got: %q\nwant: %q", input, got, want)
		}
	}
}

func TestEvictionAndSearch(t *testing.T) {
	all := make([]MemoryRow, MemoryKeep)
	for i := 0; i < MemoryKeep; i++ {
		var recalledAt *int64
		if i == 0 {
			v := int64(1000)
			recalledAt = &v
		}
		all[i] = MemoryRow{
			ID:         fmt.Sprintf("m%d", i),
			Agent:      "a",
			Kind:       MemoryKindNote,
			Text:       fmt.Sprintf("第%d条 数据库 迁移", i),
			Author:     ActorKindAgent,
			At:         int64(i),
			RecalledAt: recalledAt,
		}
	}
	if got := NextForgotten(all[:10], 1); len(got) != 0 {
		t.Fatalf("expected no eviction, got %v", got)
	}
	if got := NextForgotten(all, 2); !reflect.DeepEqual(got, []string{"m1", "m2"}) {
		t.Fatalf("expected [m1 m2], got %v", got)
	}
	if got := Search(all[:5], "", "数据库迁移", nil, 3, nil); len(got) != 3 {
		t.Fatalf("expected 3 results, got %d", len(got))
	}
	if got := Search(all[:5], "", "没有这个词", nil, 0, nil); len(got) != 0 {
		t.Fatalf("expected 0 results, got %d", len(got))
	}
	if got := Search(all[:5], "", "", nil, 0, nil); len(got) != 5 {
		t.Fatalf("expected 5 results, got %d", len(got))
	}
}

func TestSourcesInterleaveAndMerge(t *testing.T) {
	local := []RecalledLine{
		{ID: "1", Line: "- 登录页的时钟用用户时区", Score: 1.0},
		{ID: "2", Line: "- 迁移放在 db/migrations", Score: 1.0},
	}
	other := []RecalledLine{
		{ID: "n:a", Line: "- 登录页的时钟用用户时区", Score: 1.0},
		{ID: "n:b", Line: "- 用户喜欢简短回答", Score: 1.0},
	}
	merged := MergeRecalled([][]RecalledLine{local, other})
	ids := make([]string, len(merged))
	for i, l := range merged {
		ids[i] = l.ID
	}
	if !reflect.DeepEqual(ids, []string{"1", "2", "n:b"}) {
		t.Fatalf("MergeRecalled ids: got %v", ids)
	}
	if got := MergeRecalled([][]RecalledLine{local, nil}); !reflect.DeepEqual(got, local) {
		t.Fatalf("single non-empty group mismatch")
	}
	if SourceID(LocalSource, "7") != "7" || SourceID("nowledge", "7") != "nowledge:7" {
		t.Fatal("SourceID mismatch")
	}
	src, rest := SplitSourceID([]string{"local", "nowledge"}, "nowledge:7")
	if src != "nowledge" || rest != "7" {
		t.Fatalf("SplitSourceID mismatch: %q %q", src, rest)
	}
	src, rest = SplitSourceID([]string{"local", "nowledge"}, "other:7")
	if src != "local" || rest != "other:7" {
		t.Fatalf("SplitSourceID fallback mismatch: %q %q", src, rest)
	}
}
