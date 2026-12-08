package pele

import (
	"bytes"
	"encoding/xml"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func assertAllValidXML(t *testing.T, name, svg string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%s: invalid XML in SVG: %v\nSVG prefix: %.400s", name, err, svg)
		}
	}
}

func TestAll33DiagramTypesRegisteredAndRendered(t *testing.T) {
	allTypes := []DiagramType{
		DiagramFlowchart,
		DiagramSequence,
		DiagramClass,
		DiagramState,
		DiagramEr,
		DiagramPie,
		DiagramGantt,
		DiagramGitGraph,
		DiagramMindmap,
		DiagramTimeline,
		DiagramJourney,
		DiagramXyChart,
		DiagramQuadrantChart,
		DiagramRequirement,
		DiagramC4,
		DiagramSankey,
		DiagramBlock,
		DiagramPacket,
		DiagramKanban,
		DiagramArchitecture,
		DiagramRadar,
		DiagramTreemap,
		DiagramInfo,
		DiagramAgentflow,
		DiagramUsecase,
		DiagramRailroad,
		DiagramTreeView,
		DiagramVenn,
		DiagramCynefin,
		DiagramWardley,
		DiagramSwimlane,
		DiagramIshikawa,
		DiagramEventModeling,
	}
	reg := DefaultRegistry()
	if len(allTypes) != 33 {
		t.Fatalf("expected 33 diagram types in test list, got %d", len(allTypes))
	}
	if reg.RegisteredCount() != 33 {
		t.Fatalf("expected 33 registered diagrams, got %d", reg.RegisteredCount())
	}
	for _, dt := range allTypes {
		if !reg.Registered(dt) {
			t.Fatalf("DiagramType %s (%d) is NOT registered in DefaultRegistry", dt.String(), dt)
		}
	}

	fixedNow := int64(1704412800000) // 2024-01-05T00:00:00Z
	cases := []struct {
		name string
		want DiagramType
		src  string
	}{
		{
			name: "flowchart",
			want: DiagramFlowchart,
			src:  "flowchart LR\n  A[Start] --> B{Check}\n  B -->|OK| C([Done])\n",
		},
		{
			name: "sequence",
			want: DiagramSequence,
			src:  "sequenceDiagram\n  Alice->>Bob: Hello\n  Bob-->>Alice: Hi\n",
		},
		{
			name: "class",
			want: DiagramClass,
			src:  "classDiagram\n  class Animal {\n    +String name\n    +speak()\n  }\n  Animal <|-- Dog\n",
		},
		{
			name: "state",
			want: DiagramState,
			src:  "stateDiagram-v2\n  [*] --> Idle\n  Idle --> Running : start\n  Running --> [*]\n",
		},
		{
			name: "er",
			want: DiagramEr,
			src:  "erDiagram\n  USER ||--o{ ORDER : places\n",
		},
		{
			name: "pie",
			want: DiagramPie,
			src:  "pie showData\n  title Budget\n  \"Eng\" : 55\n  \"Design\" : 25\n  \"Ops\" : 20\n",
		},
		{
			name: "gantt",
			want: DiagramGantt,
			src: `gantt
  title Release Plan
  dateFormat YYYY-MM-DD
  axisFormat %m-%d
  excludes weekends
  section Build
  Core :done, c1, 2024-01-01, 3d
  UI :active, u1, after c1, 4d
  Launch :milestone, m1, after u1, 0d
`,
		},
		{
			name: "gitGraph",
			want: DiagramGitGraph,
			src:  "gitGraph\n  commit id: \"init\"\n  branch feat\n  checkout feat\n  commit id: \"work\"\n  checkout main\n  merge feat\n",
		},
		{
			name: "mindmap",
			want: DiagramMindmap,
			src: `mindmap
  root((VibeValley))
    Engine
      Layout
      Renderer
    UI
      MyGo
`,
		},
		{
			name: "timeline",
			want: DiagramTimeline,
			src: `timeline
  title Roadmap
  section Q1
    Jan : Architecture : Prototype
    Feb : Alpha
  section Q2
    Apr : Beta
`,
		},
		{
			name: "journey",
			want: DiagramJourney,
			src: `journey
  title Onboarding
  section Setup
    Install CLI: 5: Dev
    Run First Build: 4: Dev, CI
  section Ship
    Deploy: 5: Dev
`,
		},
		{
			name: "xychart",
			want: DiagramXyChart,
			src: `xychart-beta
  title "Throughput"
  x-axis [Mon, Tue, Wed, Thu, Fri]
  y-axis "Tasks" 0 --> 50
  bar [12, 24, 31, 28, 42]
  line [10, 20, 29, 33, 45]
`,
		},
		{
			name: "quadrantChart",
			want: DiagramQuadrantChart,
			src: `quadrantChart
  title Priority Matrix
  x-axis Low Effort --> High Effort
  y-axis Low Impact --> High Impact
  quadrant-1 Plan
  quadrant-2 Quick Wins
  quadrant-3 Defer
  quadrant-4 Avoid
  Alpha: [0.25, 0.85]
  Beta: [0.75, 0.72]
  Gamma: [0.30, 0.20]
`,
		},
		{
			name: "requirement",
			want: DiagramRequirement,
			src: `requirementDiagram
  requirement perf_req {
    id: 1
    text: Render under 16ms
    risk: low
    verifymethod: test
  }
  element renderer {
    type: module
  }
  renderer - satisfies -> perf_req
`,
		},
		{
			name: "c4",
			want: DiagramC4,
			src: `C4Context
  title System Context
  Person(user, "Developer", "Uses VibeValley")
  System(app, "VibeValley", "Native AI Workbench")
  Rel(user, app, "Uses")
`,
		},
		{
			name: "sankey",
			want: DiagramSankey,
			src:  "sankey-beta\nInput,Core,40\nInput,Cache,15\nCore,SVG,25\nCore,GPU,15\nCache,GPU,15\n",
		},
		{
			name: "block",
			want: DiagramBlock,
			src:  "block-beta\n  columns 3\n  A[\"Parser\"] B[\"Layout\"] C[\"Painter\"]\n  A --> B\n  B --> C\n",
		},
		{
			name: "packet",
			want: DiagramPacket,
			src:  "packet-beta\n  0-15: \"Source Port\"\n  16-31: \"Dest Port\"\n  32-63: \"Sequence Number\"\n",
		},
		{
			name: "kanban",
			want: DiagramKanban,
			src: `kanban
  Todo
    t1[Write docs]
  Doing
    t2[Port pele]
  Done
    t3[Ship layout]
`,
		},
		{
			name: "architecture",
			want: DiagramArchitecture,
			src: `architecture-beta
  group api(cloud)[API]
  service gw(server)[Gateway] in api
  service db(database)[SQLite] in api
  gw:R -- L:db
`,
		},
		{
			name: "radar",
			want: DiagramRadar,
			src: `radar-beta
  title Skills
  axis a["Speed"], b["Safety"], c["Clarity"], d["Coverage"], e["Polish"]
  curve c1["Go"]{90, 95, 88, 92, 85}
  max 100
  min 0
`,
		},
		{
			name: "treemap",
			want: DiagramTreemap,
			src: `treemap-beta
"Kit"
  "Pele": 45
  "Chart": 20
  "Canvas": 15
"Internal"
  "Server": 30
  "Core": 25
`,
		},
		{
			name: "info",
			want: DiagramInfo,
			src:  "info\n  showInfo\n",
		},
		{
			name: "agentflow",
			want: DiagramAgentflow,
			src:  "agentflow\n  Start@{ shape: start } --> Plan@{ shape: agent, label: \"Plan\" }\n  Plan --> Done@{ shape: end }\n",
		},
		{
			name: "usecase",
			want: DiagramUsecase,
			src:  "usecase-beta\n  actor dev(Dev)\n  uc1(Run Tests)\n  dev --> uc1\n",
		},
		{
			name: "railroad",
			want: DiagramRailroad,
			src:  "railroad-beta\n  expr = sequence(terminal(\"gantt\"), optional(nonterminal(\"title\")), zeroOrMore(nonterminal(\"task\")));\n",
		},
		{
			name: "treeview",
			want: DiagramTreeView,
			src:  "treeView-beta\n  \"kit\"\n    \"pele\"\n      \"layout\"\n",
		},
		{
			name: "venn",
			want: DiagramVenn,
			src:  "venn-beta\n  set A[\"Pure Go\"]: 10\n  set B[\"Native GPU\"]: 10\n  union A,B[\"VibeValley\"]: 4\n",
		},
		{
			name: "cynefin",
			want: DiagramCynefin,
			src: `cynefin-beta
  clear
    "Standard build"
  complicated
    "Graph layout"
  complex
    "Agent swarm"
  chaotic
    "Incident"
`,
		},
		{
			name: "wardley",
			want: DiagramWardley,
			src: `wardley-beta
  title Workbench
  anchor User [0.95, 0.50]
  component Editor [0.75, 0.65]
  component Runtime [0.30, 0.85]
  User -> Editor
  Editor -> Runtime
`,
		},
		{
			name: "swimlane",
			want: DiagramSwimlane,
			src:  "swimlane\n  lane Client\n    A[Request]\n  lane Server\n    B[Handle]\n  A --> B\n",
		},
		{
			name: "ishikawa",
			want: DiagramIshikawa,
			src: `ishikawa-beta
  Slow Build
    Cache
      Cold disk
    Graph
      Deep deps
`,
		},
		{
			name: "eventmodeling",
			want: DiagramEventModeling,
			src: `eventmodeling
  entity Orders.Cart
  tf 01 ui Orders.View
  tf 02 cmd Orders.Create ->> 01
  tf 03 evt Orders.Created ->> 02
`,
		},
	}

	if len(cases) != 33 {
		t.Fatalf("expected 33 test cases, got %d", len(cases))
	}
	seen := make(map[DiagramType]bool, 33)
	for _, tc := range cases {
		seen[tc.want] = true
	}
	for _, dt := range allTypes {
		if !seen[dt] {
			t.Fatalf("missing test case for DiagramType %s", dt.String())
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultRenderOptions()
			opts.NowMs = &fixedNow

			res, err := Render(tc.src, opts)
			if err != nil {
				t.Fatalf("Render(%s) Light failed: %v", tc.name, err)
			}
			if res.DiagramType != tc.want {
				t.Fatalf("DiagramType = %v, want %v", res.DiagramType, tc.want)
			}
			if !strings.HasPrefix(res.SVG, "<svg ") || !strings.HasSuffix(res.SVG, "</svg>") {
				t.Fatalf("invalid SVG envelope for %s", tc.name)
			}
			if res.Width <= 0 || res.Height <= 0 {
				t.Fatalf("non-positive size %vx%v", res.Width, res.Height)
			}
			assertAllValidXML(t, tc.name+"/light", res.SVG)

			// Dark mode
			darkOpts := DefaultRenderOptions()
			darkOpts.ThemeMode = ThemeModeDark()
			darkOpts.NowMs = &fixedNow
			darkRes, err := Render(tc.src, darkOpts)
			if err != nil {
				t.Fatalf("Render(%s) Dark failed: %v", tc.name, err)
			}
			assertAllValidXML(t, tc.name+"/dark", darkRes.SVG)

			// CSSVars mode
			cssOpts := DefaultRenderOptions()
			cssOpts.ThemeMode = ThemeModeCSSVars()
			cssOpts.NowMs = &fixedNow
			cssRes, err := Render(tc.src, cssOpts)
			if err != nil {
				t.Fatalf("Render(%s) CSSVars failed: %v", tc.name, err)
			}
			assertAllValidXML(t, tc.name+"/cssvars", cssRes.SVG)

			// PNG raster export via oksvg/rasterx
			pngBytes, pngErr := res.PNG(1.0)
			if pngErr != nil {
				t.Fatalf("PNG(%s) failed: %v", tc.name, pngErr)
			}
			img, decErr := png.Decode(bytes.NewReader(pngBytes))
			if decErr != nil {
				t.Fatalf("png.Decode(%s) failed: %v", tc.name, decErr)
			}
			if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
				t.Fatalf("empty PNG for %s", tc.name)
			}

			// Scene IR + SVGTarget replay
			scene := res.Scene()
			if len(scene.Ops) == 0 {
				t.Fatalf("Scene(%s) produced zero ops", tc.name)
			}
			svgTarget := NewSVGTarget()
			scene.Replay(svgTarget)
			if !strings.Contains(svgTarget.SVG(), "<svg ") {
				t.Fatalf("SVGTarget replay failed for %s", tc.name)
			}

			// Direct GPU mygo/ui v1.0.0-beta.4 Painter adapter
			tester := ui.NewTester(func() {
				ui.Box().Style(style.Width(400), style.Height(260)).Draw(func(p *ui.Painter, r ui.Rect) {
					res.Paint(p, r, PaintOptions{})
				})
			}, 400, 260)
			tester.Frame()
			frameImg := tester.Image()
			if frameImg == nil || frameImg.Bounds().Dx() != 400 || frameImg.Bounds().Dy() != 260 {
				t.Fatalf("mygo/ui Painter tester produced invalid frame for %s", tc.name)
			}
		})
	}
}

func TestGanttFeaturesAndErrors(t *testing.T) {
	fixedNow := int64(1704412800000) // 2024-01-05
	src := `---
displayMode: compact
---
gantt
  title Full Feature Gantt
  dateFormat YYYY-MM-DD
  axisFormat %Y-%m-%d
  tickInterval 2day
  weekday monday
  weekend friday
  excludes weekends, 2024-01-03
  includes 2024-01-05
  inclusiveEndDates
  topAxis
  todayMarker stroke-width:3px,stroke:#ff0000
  accTitle: Gantt Title
  accDescr: Gantt Description
  section Alpha
  Design :done, d1, 2024-01-01, 2024-01-02
  Impl :crit, active, i1, after d1, 3d
  Parallel :p1, 2024-01-01, 2d
  section Beta
  Freeze :vert, v1, 2024-01-06, 0d
  QA :q1, after i1, until m1
  Ship :milestone, m1, 2024-01-12, 0d
  click d1 href "https://vibevalley.dev/design"
`
	opts := DefaultRenderOptions()
	opts.NowMs = &fixedNow
	res, err := Render(src, opts)
	if err != nil {
		t.Fatalf("Render full gantt failed: %v", err)
	}
	assertAllValidXML(t, "gantt_full", res.SVG)
	for _, wantSub := range []string{
		`class="pele-title"`,
		`class="pele-today"`,
		`class="pele-vert"`,
		`class="pele-excluded"`,
		`pele-milestone`,
		`pele-crit`,
		`pele-clickable`,
		`https://vibevalley.dev/design`,
	} {
		if !strings.Contains(res.SVG, wantSub) {
			t.Errorf("expected gantt SVG to contain %q", wantSub)
		}
	}
	if len(res.Links) != 1 || res.Links[0].Href != "https://vibevalley.dev/design" {
		t.Fatalf("unexpected gantt links: %+v", res.Links)
	}

	// Verify semantic errors
	errCases := []struct {
		name string
		src  string
	}{
		{"missing_duration", "gantt\n  Task A :done\n"},
		{"too_many_fields", "gantt\n  Task A :a, b, c, d\n"},
		{"invalid_date", "gantt\n  dateFormat YYYY-MM-DD\n  Task A :a1, not-a-date, 3d\n"},
	}
	for _, ec := range errCases {
		t.Run(ec.name, func(t *testing.T) {
			if _, err := Render(ec.src, opts); err == nil {
				t.Fatalf("expected error for %s, got nil", ec.name)
			}
		})
	}
}
