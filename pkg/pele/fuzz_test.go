package pele

import (
	"math"
	"testing"
)

func peleFuzzSeeds() []string {
	return []string{
		// Core diagram families
		"flowchart TD\n  subgraph sg1[Cluster One]\n    direction LR\n    A[Start] -->|label| B{Decision}\n    B ==>|yes| C[(Database)]:::hot\n    B -.->|no| D((Stop))\n    C ~~~ D\n  end\n  classDef hot fill:#f96,stroke:#333,stroke-width:2px\n  click A \"https://example.com\" \"tip\" _blank",
		"flowchart LR\n  A & B -- inline --> C & D\n  E@{ shape: cyl, label: \"Asset\", w: 120, h: 60 } --> E",
		"sequenceDiagram\n  autonumber\n  box rgb(200,220,240) Backend\n    participant A as Gateway\n    actor B as Worker\n  end\n  A->>+B: Dispatch\n  loop Retry\n    B-->>B: Poll\n  end\n  Note over A,B: Shared state\n  B-->>-A: Done",
		"stateDiagram-v2\n  [*] --> Active\n  state Active {\n    [*] --> Idle\n    Idle --> Running : start\n    -- \n    [*] --> Watching\n  }\n  Active --> [*]",
		"classDiagram\n  namespace Core {\n    class Repo~T~ {\n      +String name\n      +save(item T) bool*\n    }\n  }\n  Repo~T~ <|-- SqlRepo : implements",
		"erDiagram\n  CUSTOMER ||--o{ ORDER : places\n  CUSTOMER {\n    string id PK\n    string email UK \"primary\"\n  }\n  ORDER ||--|{ LINE_ITEM : contains",
		"xychart-beta\n  title \"Throughput\"\n  x-axis [\"Q1\", \"Q2\", \"Q3\", \"Q4\"]\n  y-axis \"req/s\" 0 --> 5000\n  bar [1200, 2400, 3100, 4800]\n  line [1000, 2100, 2900, 4600]",
		"gantt\n  title Release Plan\n  dateFormat YYYY-MM-DD\n  excludes weekends\n  section Phase 1\n    Spec      :done, t1, 2026-01-01, 3d\n    Build     :active, crit, t2, after t1, 5d\n    Ship      :milestone, m1, after t2, 0d",
		"mindmap\n  root((VibeValley))\n    Engine\n      LowPoly\n      Shaders\n    Workspace\n      [Agents]\n      )Cloud(",
		// Additional supported diagram headers
		"gitGraph\n  commit\n  branch feat\n  checkout feat\n  commit id: \"c2\"\n  checkout main\n  merge feat",
		"pie showData\n  title Pets\n  \"Dogs\" : 42.5\n  \"Cats\" : 57.5",
		"timeline\n  title History\n  2025 : Prototype\n  2026 : Public Beta : v1.0",
		"journey\n  title Onboarding\n  section Signup\n    Open app: 5: User\n    Verify: 3: User, System",
		"kanban\n  Todo\n    id1[Write fuzzers]@{ ticket: 42 }\n  Done\n    id2[Split files]",
		"quadrantChart\n  x-axis Low --> High\n  y-axis Slow --> Fast\n  ItemA: [0.25, 0.80]",
		"sankey-beta\nSource,Target,12.5\nTarget,Sink,8.0",
		"C4Context\n  Person(u, \"User\", \"Developer\")\n  System(s, \"VibeValley\", \"Workbench\")\n  Rel(u, s, \"Uses\")",
		"architecture-beta\n  group api(cloud)[API]\n  service gw(server)[Gateway] in api\n  service db(database)[DB] in api\n  gw:R --> L:db",
		"block-beta\n  columns 2\n  A[\"Left\"] B[\"Right\"]\n  A --> B",
		"swimlane\n  subgraph LaneA[Frontend]\n    A[Click] --> B[Fetch]\n  end\n  subgraph LaneB[Backend]\n    B --> C[Query]\n  end",
		"usecase\n  actor User\n  systemBoundary App {\n    uc1(Sign In)\n    uc2(Verify MFA)\n  }\n  User --> uc1\n  uc1 ..> : include uc2",
		"railroad-ebnf\n  expr ::= term { (\"+\" | \"-\") term } ;",
		// Malformed LLM / adversarial seeds: unclosed fences/frontmatter, deep nesting, invalid UTF-8, huge numbers, empty, control chars
		"",
		"   \n\t\r\n  ",
		"---\ntitle: \"unclosed frontmatter\nconfig:\n  theme: dark\nflowchart TD\n  A --> B",
		"%%{init: {\"theme\": \"dark\", \"flowchart\": {\"nodeSpacing\": 999999999999999999999999999999999999}}}%%\nflowchart TD\nA-->B",
		"```mermaid\nflowchart TD\n  A[\"unclosed fence and quote] --> B(((((((((deep\n",
		"flowchart TD\n  subgraph s1\n  subgraph s2\n  subgraph s3\n  subgraph s4\n  A[[[[{{{(((\"unclosed",
		"flowchart LR\n  A[\"`**unclosed _markdown_ ` $$x^2\"`] -->|\"unclosed pipe| B@{ shape: cyl, w: 1e309, h: -999999999999 }",
		"xychart-beta\n  x-axis [1, 2]\n  bar [9999999999999999999999999999999999999999, -1e309, 0, 1e-320]",
		"gantt\n  dateFormat YYYY-MM-DD\n  BadTask : 999999999-99-99, 9999999999999999999d",
		"flowchart TD\n  A[\xff\xfe\xfd\x80\x81\xc3\x28] --> B[\x00\x01\x07\x08\x1b[31m\x7f]",
		"sequenceDiagram\n  A->>+B: hi\n  loop unclosed\n  alt branch\n  else\n  Note over Unknown1,Unknown2: \x00\xff",
	}
}

func FuzzRender(f *testing.F) {
	for _, s := range peleFuzzSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		fuzzExerciseMermaid(t, src)
	})
}

func FuzzRenderMermaid(f *testing.F) {
	for _, s := range peleFuzzSeeds() {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		fuzzExerciseMermaid(t, src)
	})
}

func fuzzExerciseMermaid(t *testing.T, src string) {
	t.Helper()
	if len(src) > 16_384 {
		return
	}

	_, _ = detectType(src)
	_ = supports(src)
	_, _ = preprocess(src)
	_ = parseLinkTarget(src)

	mode := ThemeModeLight()
	if len(src)&1 == 1 {
		mode = ThemeModeDark()
	}
	opts := RenderOptions{
		ThemeMode:   mode,
		Limit:       8192,
		MaxEdges:    256,
		OutputLimit: 512_000,
	}

	if repaired, ok := repairStreamingPrefix(src); ok && len(repaired.Source) <= 16_384 {
		_, _ = Render(repaired.Source, opts)
	}

	parsed, parseErr := parse(src, parseOptions{
		Limit:    opts.Limit,
		MaxEdges: opts.MaxEdges,
	})
	if parseErr != nil || parsed == nil {
		return
	}

	res, renderErr := renderModel(parsed, opts)
	if renderErr != nil || res == nil {
		return
	}
	if res.SVG == "" {
		t.Fatalf("RenderModel succeeded with empty SVG")
	}
	if math.IsNaN(res.Width) || math.IsInf(res.Width, 0) || res.Width < 0 ||
		math.IsNaN(res.Height) || math.IsInf(res.Height, 0) || res.Height < 0 {
		t.Fatalf("invalid rendered dimensions: %v x %v", res.Width, res.Height)
	}
	_, _ = res.HitMap.HitTestNode(0.5, 0.5)
	if len(res.HitMap.Nodes) > 0 {
		firstID := res.HitMap.Nodes[0].ID
		_ = res.HitMap.DirectConnected(firstID)
		_ = res.HitMap.TransitiveConnected(firstID)
	}
}
