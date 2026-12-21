package pele

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestUtilAndPreprocess(t *testing.T) {
	if !IsSpace(' ') || !IsSpace('\u00a0') || IsSpace('a') {
		t.Fatal("IsSpace mismatch")
	}
	if !IsUnicodeLetter('中') || !IsUnicodeLetter('é') || IsUnicodeLetter('a') {
		t.Fatal("IsUnicodeLetter mismatch")
	}
	if got := DecodeEntities("A &amp; B #35; &#65; &#x42;"); got != "A & B #35; A B" {
		t.Fatalf("DecodeEntities got %q", got)
	}
	enc := EncodeEntities("A #quot;hello#35; world", nil)
	if got := DecodeEntities(enc); got != `A "hello# world` {
		t.Fatalf("Encode/Decode entities got %q", got)
	}
	if got := WrittenCodes(enc); got != "A #quot;hello#35; world" {
		t.Fatalf("WrittenCodes got %q", got)
	}
	if SanitizeURL("javascript:alert(1)") != "about:blank" {
		t.Fatal("SanitizeURL did not reject javascript:")
	}
	if SanitizeURL("https://vibevalley.dev/docs") != "https://vibevalley.dev/docs" {
		t.Fatalf("SanitizeURL unexpectedly changed valid URL: %q", SanitizeURL("https://vibevalley.dev/docs"))
	}

	src := "---\ntitle: Demo Title\nconfig:\n  flowchart:\n    nodeSpacing: 60\n---\n%% comment\nflowchart LR\n  A --> B\n"
	pre, err := Preprocess(src)
	if err != nil {
		t.Fatalf("Preprocess failed: %v", err)
	}
	if pre.Title == nil || *pre.Title != "Demo Title" {
		t.Fatalf("expected title Demo Title, got %v", pre.Title)
	}
	if pre.Config.Flowchart.NodeSpacing == nil || *pre.Config.Flowchart.NodeSpacing != 60 {
		t.Fatalf("expected nodeSpacing 60, got %v", pre.Config.Flowchart.NodeSpacing)
	}
	if strings.Contains(pre.Text, "%% comment") {
		t.Fatalf("comment was not stripped: %q", pre.Text)
	}
}

func TestDetectAllDiagramTypes(t *testing.T) {
	cases := []struct {
		src  string
		want DiagramType
	}{
		{"flowchart LR\nA-->B", DiagramFlowchart},
		{"graph TD\nA-->B", DiagramFlowchart},
		{"sequenceDiagram\nA->>B: hi", DiagramSequence},
		{"classDiagram\nclass A", DiagramClass},
		{"stateDiagram-v2\n[*]-->A", DiagramState},
		{"erDiagram\nA ||--o{ B : has", DiagramEr},
		{"pie\n\"A\": 1", DiagramPie},
		{"gantt\ntitle G", DiagramGantt},
		{"gitGraph\ncommit", DiagramGitGraph},
		{"mindmap\n  root", DiagramMindmap},
		{"timeline\ntitle T", DiagramTimeline},
		{"journey\ntitle J", DiagramJourney},
		{"xychart-beta\nx-axis [a,b]", DiagramXyChart},
		{"quadrantChart\ntitle Q", DiagramQuadrantChart},
		{"requirementDiagram\nrequirement r {}", DiagramRequirement},
		{"C4Context\nPerson(u, \"U\")", DiagramC4},
		{"sankey-beta\na,b,1", DiagramSankey},
		{"block-beta\na", DiagramBlock},
		{"packet-beta\n0-7: A", DiagramPacket},
		{"kanban\ncol", DiagramKanban},
		{"architecture-beta\nservice s[S]", DiagramArchitecture},
		{"radar-beta\naxis a,b,c", DiagramRadar},
		{"treemap-beta\n\"A\": 1", DiagramTreemap},
		{"info", DiagramInfo},
		{"agentflow-beta\nA-->B", DiagramAgentflow},
		{"usecase-beta\nactor A", DiagramUsecase},
		{"railroad-beta\nA = 'x'", DiagramRailroad},
		{"treeView-beta\n\"root\"", DiagramTreeView},
		{"venn-beta\nset A", DiagramVenn},
		{"cynefin-beta\nclear\n  item", DiagramCynefin},
		{"wardley-beta\ntitle W", DiagramWardley},
		{"swimlane-beta\nsubgraph L\nA\nend", DiagramSwimlane},
		{"ishikawa-beta\nEffect", DiagramIshikawa},
		{"eventmodeling\ntf 01 Trigger", DiagramEventModeling},
	}
	for _, tc := range cases {
		got, ok := Detect(tc.src)
		if !ok || got != tc.want {
			t.Errorf("Detect(%q) = (%v, %v), want (%v, true)", tc.src, got, ok, tc.want)
		}
	}
}

func TestStreamingPrefixRepair(t *testing.T) {
	if _, ok := RepairStreamingPrefix("flowchart LR\n"); ok {
		t.Fatal("expected none for header-only flowchart")
	}
	if _, ok := RepairStreamingPrefix("---\ntitle: Demo\n"); ok {
		t.Fatal("expected none for unclosed frontmatter")
	}
	okPref, ok := RepairStreamingPrefix("---\ntitle: Demo\n---\nflowchart LR\n  A --> B\n")
	if !ok || okPref.SyntheticClosures != 0 {
		t.Fatalf("unexpected frontmatter repair: %+v, %v", okPref, ok)
	}

	fullFlow := "flowchart LR\n  subgraph Before[\"Before\"]\n    IP1[\"IssuesPage\"] --> CD[\"CloseDialog\"]\n    CD --> CH[\"changes.ts\"]\n  end\n  subgraph After[\"After\"]\n    IP2[\"Pulse Radar\"] --> SM[\"sendMove\"]\n  end\n"
	frames := 0
	for i := 0; i < len(fullFlow); i++ {
		if fullFlow[i] == '\n' {
			if rep, ok := RepairStreamingPrefix(fullFlow[:i+1]); ok {
				res, err := Render(rep.Source, DefaultRenderOptions())
				if err != nil {
					t.Fatalf("repaired flowchart failed to render: %v\nsource:\n%s", err, rep.Source)
				}
				if res.Width <= 10 || res.Height <= 10 {
					t.Fatalf("invalid dimensions: %vx%v", res.Width, res.Height)
				}
				frames++
			}
		}
	}
	if frames < 4 {
		t.Fatalf("expected >=4 progressive flowchart frames, got %d", frames)
	}

	fullSeq := "sequenceDiagram\n  participant A as Client\n  participant B as Server\n  A->>B: start\n  loop Poll\n    B-->>A: delta\n    alt Open\n      A->>A: repair\n    else Closed\n      A->>A: freeze\n    end\n  end\n"
	seqFrames := 0
	for i := 0; i < len(fullSeq); i++ {
		if fullSeq[i] == '\n' {
			if rep, ok := RepairStreamingPrefix(fullSeq[:i+1]); ok {
				res, err := Render(rep.Source, DefaultRenderOptions())
				if err != nil {
					t.Fatalf("repaired sequence failed: %v", err)
				}
				if res.Width <= 10 || res.Height <= 10 {
					t.Fatalf("invalid sequence dims: %vx%v", res.Width, res.Height)
				}
				seqFrames++
			}
		}
	}
	if seqFrames < 5 {
		t.Fatalf("expected >=5 progressive sequence frames, got %d", seqFrames)
	}

	clsRep, ok := RepairStreamingPrefix("classDiagram\n  class StreamEngine {\n    +usize cursor\n")
	if !ok || clsRep.SyntheticClosures != 1 || !strings.HasSuffix(clsRep.Source, "\n}") {
		t.Fatalf("unexpected class repair: %+v", clsRep)
	}
	if _, err := Render(clsRep.Source, DefaultRenderOptions()); err != nil {
		t.Fatalf("repaired classDiagram failed: %v", err)
	}
}

func TestHitMapAndLinkTargets(t *testing.T) {
	if lt := ParseLinkTarget("Fix #188"); lt == nil || lt.Kind != LinkTargetIssue || lt.Issue != 188 {
		t.Fatalf("unexpected issue target: %+v", lt)
	}
	if lt := ParseLinkTarget("See [[note:doc_123|Spec Doc]]"); lt == nil || lt.Kind != LinkTargetNote || lt.NoteID != "doc_123" || lt.Alias != "Spec Doc" {
		t.Fatalf("unexpected note target: %+v", lt)
	}
	if lt := ParseLinkTarget("https://vibevalley.dev/docs"); lt == nil || lt.Kind != LinkTargetURL || lt.URL != "https://vibevalley.dev/docs" {
		t.Fatalf("unexpected url target: %+v", lt)
	}

	src := "flowchart LR\n  A[\"Ingest #188\"] --> B[Analyze]\n  B --> C[\"Deliver [[note:n_42|Release Note]]\"]\n  click B \"https://vibevalley.dev\"\n"
	res, err := Render(src, DefaultRenderOptions())
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if len(res.HitMap.Nodes) < 3 {
		t.Fatalf("expected >=3 nodes in hitmap, got %d", len(res.HitMap.Nodes))
	}
	if len(res.HitMap.Edges) != 2 {
		t.Fatalf("expected 2 edges in hitmap, got %d", len(res.HitMap.Edges))
	}

	var bIdx int = -1
	for i, n := range res.HitMap.Nodes {
		switch n.ID {
		case "B":
			bIdx = i
			if n.LinkTarget == nil || n.LinkTarget.Kind != LinkTargetURL {
				t.Fatalf("expected URL target on B, got %+v", n.LinkTarget)
			}
		case "A":
			if n.LinkTarget == nil || n.LinkTarget.Kind != LinkTargetIssue || n.LinkTarget.Issue != 188 {
				t.Fatalf("expected issue #188 on A, got %+v", n.LinkTarget)
			}
		case "C":
			if n.LinkTarget == nil || n.LinkTarget.Kind != LinkTargetNote || n.LinkTarget.NoteID != "n_42" {
				t.Fatalf("expected note n_42 on C, got %+v", n.LinkTarget)
			}
		}
	}
	if bIdx < 0 {
		t.Fatal("node B not found in hit map")
	}
	bn := res.HitMap.Nodes[bIdx]
	hitIdx, ok := res.HitMap.HitTestNode(bn.X+bn.W*0.5, bn.Y+bn.H*0.5)
	if !ok || hitIdx != bIdx {
		t.Fatalf("HitTestNode expected %d, got (%d, %v)", bIdx, hitIdx, ok)
	}
	conn := res.HitMap.TransitiveConnected("B")
	if len(conn.UpstreamNodes) != 1 || len(conn.DownstreamNodes) != 1 || len(conn.UpstreamEdges) != 1 || len(conn.DownstreamEdges) != 1 {
		t.Fatalf("unexpected transitive connectivity for B: %+v", conn)
	}
}

func TestCoreDiagramsSVGAndPNGAndMyGoPainter(t *testing.T) {
	diagrams := []struct {
		name string
		src  string
		want DiagramType
	}{
		{
			name: "flowchart",
			want: DiagramFlowchart,
			src: `flowchart TD
  subgraph Core["Core Pipeline"]
    A([Start]) --> B{Valid?}
    B -->|Yes| C[(Database)]
    B -.->|No| D[/Error Log/]
    C ==> E(((Done)))
  end
  style A fill:#4c78a8,color:#fff
  click C "https://vibevalley.dev" "Open DB"`,
		},
		{
			name: "swimlane",
			want: DiagramSwimlane,
			src: `swimlane-beta LR
  subgraph Client
    A[Submit Request]
    D[Show Result]
  end
  subgraph Server
    B[Validate] --> C[Compute]
  end
  A --> B
  C --> D`,
		},
		{
			name: "sequence",
			want: DiagramSequence,
			src: `sequenceDiagram
  autonumber
  box rgb(230,240,255) Frontend
    actor User
    participant App as Desktop UI
  end
  participant API as Go Server
  User->>+App: Click Run
  App->>+API: POST /api/v1/run
  Note over App,API: In-process zero-copy call
  alt Success
    API-->>-App: 200 OK
  else Error
    API--xApp: 500 Fail
  end
  App-->>-User: Render result`,
		},
		{
			name: "state",
			want: DiagramState,
			src: `stateDiagram-v2
  [*] --> Idle
  state Active {
    [*] --> Running
    Running --> Paused : pause
    Paused --> Running : resume
  }
  Idle --> Active : start
  Active --> [*] : stop
  note right of Idle : Waiting for input`,
		},
		{
			name: "class",
			want: DiagramClass,
			src: `classDiagram
  namespace Domain {
    class Entity {
      <<abstract>>
      +string id
      +validate() bool
    }
    class Task {
      +string title
      +List~string~ tags
      +complete() void
    }
  }
  Entity <|-- Task : extends`,
		},
		{
			name: "er",
			want: DiagramEr,
			src: `erDiagram
  PROJECT ||--o{ ISSUE : contains
  ISSUE }o..|| USER : assigned_to
  PROJECT {
    string id PK
    string name
  }
  ISSUE {
    int number PK
    string title
    string project_id FK
  }`,
		},
		{
			name: "agentflow",
			want: DiagramAgentflow,
			src: `agentflow-beta LR
  agent Planner["Planner Agent"]
    input Req["User Prompt"]
    task Plan["Break Down Steps"]
    tool Search["Code Search"]
    decision Check{Ready?}
    Req --> Plan --> Search --> Check
  end
  action Exec["Execute Patch"]
  Check -->|Yes| Exec`,
		},
	}

	for _, tc := range diagrams {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Render(tc.src, DefaultRenderOptions())
			if err != nil {
				t.Fatalf("Render(%s) failed: %v", tc.name, err)
			}
			if res.DiagramType != tc.want {
				t.Fatalf("DiagramType = %v, want %v", res.DiagramType, tc.want)
			}
			if !strings.HasPrefix(res.SVG, "<svg ") || !strings.HasSuffix(res.SVG, "</svg>") {
				t.Fatalf("invalid SVG envelope for %s", tc.name)
			}
			if res.Width <= 0 || res.Height <= 0 {
				t.Fatalf("non-positive dimensions %vx%v", res.Width, res.Height)
			}

			// Verify PNG raster export via oksvg & rasterx
			pngBytes, pngErr := res.PNG(1.0)
			if pngErr != nil {
				t.Fatalf("PNG(%s) failed: %v", tc.name, pngErr)
			}
			img, decErr := png.Decode(bytes.NewReader(pngBytes))
			if decErr != nil {
				t.Fatalf("png.Decode(%s) failed: %v", tc.name, decErr)
			}
			if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
				t.Fatalf("empty PNG image for %s", tc.name)
			}

			// Verify Scene IR round-trip via SVGTarget
			scene := res.Scene()
			if len(scene.Ops) == 0 {
				t.Fatalf("Scene(%s) produced zero draw ops", tc.name)
			}
			svgTarget := NewSVGTarget()
			scene.Replay(svgTarget)
			if !strings.Contains(svgTarget.SVG(), "<svg ") {
				t.Fatalf("SVGTarget replay failed for %s", tc.name)
			}

			// Verify direct GPU mygo/ui Painter adapter via headless ui.NewTester
			tester := ui.NewTester(func() {
				ui.Box().Style(style.Width(480), style.Height(320)).Draw(func(p *ui.Painter, r ui.Rect) {
					res.Paint(p, r, PaintOptions{HoverNodeID: "A"})
				})
			}, 480, 320)
			tester.Frame()
			frameImg := tester.Image()
			if frameImg == nil || frameImg.Bounds().Dx() != 480 || frameImg.Bounds().Dy() != 320 {
				t.Fatalf("mygo/ui Painter tester produced invalid frame for %s", tc.name)
			}
		})
	}
}
