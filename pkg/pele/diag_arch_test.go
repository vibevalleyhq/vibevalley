package pele

import (
	"bytes"
	"encoding/xml"
	"image/png"
	"strings"
	"testing"
)

func assertArchValidSVGAndPNG(t *testing.T, name string, res *RenderResult) {
	t.Helper()
	if res == nil {
		t.Fatalf("%s: nil RenderResult", name)
	}
	if res.Width <= 0 || res.Height <= 0 {
		t.Fatalf("%s: invalid dimensions %vx%v", name, res.Width, res.Height)
	}
	if !strings.HasPrefix(res.SVG, "<svg ") || !strings.HasSuffix(res.SVG, "</svg>") {
		t.Fatalf("%s: SVG missing <svg>...</svg> envelope", name)
	}
	dec := xml.NewDecoder(strings.NewReader(res.SVG))
	for {
		if _, err := dec.Token(); err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("%s: invalid XML in SVG: %v\nSVG: %s", name, err, res.SVG)
		}
	}
	if res.Theme == nil || res.Theme.IsResolved() {
		data, err := res.PNG(1.0)
		if err != nil {
			t.Fatalf("%s: PNG rasterization failed: %v", name, err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: PNG decode failed: %v", name, err)
		}
		if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
			t.Fatalf("%s: invalid PNG bounds %v", name, img.Bounds())
		}
	}
}

func assertArchHitMapBounds(t *testing.T, name string, hm DiagramHitMap, wantNodes []string, minEdges int) {
	t.Helper()
	if len(hm.Nodes) < len(wantNodes) {
		t.Fatalf("%s: expected at least %d HitMap nodes, got %d (%+v)", name, len(wantNodes), len(hm.Nodes), hm.Nodes)
	}
	if len(hm.Edges) < minEdges {
		t.Fatalf("%s: expected at least %d HitMap edges, got %d (%+v)", name, minEdges, len(hm.Edges), hm.Edges)
	}
	byID := make(map[string]DiagramNodeHit, len(hm.Nodes))
	for _, n := range hm.Nodes {
		byID[n.ID] = n
		if n.W <= 0 || n.H <= 0 || n.X < -0.01 || n.Y < -0.01 || n.X+n.W > 1.01 || n.Y+n.H > 1.01 {
			t.Errorf("%s: node %q has out-of-range normalized box: (%v,%v,%v,%v)", name, n.ID, n.X, n.Y, n.W, n.H)
		}
		cx, cy := n.X+n.W/2.0, n.Y+n.H/2.0
		idx, ok := hm.HitTestNode(cx, cy)
		if !ok || idx < 0 {
			t.Errorf("%s: HitTestNode(%v,%v) missed center of node %q", name, cx, cy, n.ID)
		}
	}
	for _, want := range wantNodes {
		if _, ok := byID[want]; !ok {
			t.Errorf("%s: expected node %q in HitMap, got keys from %+v", name, want, hm.Nodes)
		}
	}
	for _, e := range hm.Edges {
		if e.FromID == "" || e.ToID == "" {
			t.Errorf("%s: edge %q missing FromID/ToID (%q -> %q)", name, e.ID, e.FromID, e.ToID)
		}
	}
}

func TestDiagArchArchitecture(t *testing.T) {
	src := `architecture-beta
    group api(cloud)[API]

    service db(database)[Database] in api
    service disk1(disk)[Storage] in api
    service disk2(disk)[Storage] in api
    service server(server)[Server] in api

    db:L -- R:server
    disk1:T -- B:server
    disk2:T -- B:db
`
	for _, mode := range []ThemeMode{ThemeModeLight(), ThemeModeCSSVars()} {
		opts := DefaultRenderOptions()
		opts.ThemeMode = mode
		res, err := Render(src, opts)
		if err != nil {
			t.Fatalf("architecture render failed: %v", err)
		}
		if res.DiagramType != DiagramArchitecture {
			t.Fatalf("expected DiagramArchitecture, got %v", res.DiagramType)
		}
		assertArchValidSVGAndPNG(t, "architecture", res)
		assertArchHitMapBounds(t, "architecture", res.HitMap, []string{"db", "disk1", "disk2", "server"}, 3)
		conn := res.HitMap.DirectConnected("db")
		if len(conn.DownstreamNodes)+len(conn.UpstreamNodes) < 2 {
			t.Fatalf("architecture: expected db to connect to server and disk2, got %+v", conn)
		}
	}
}

func TestDiagArchArchitectureErrors(t *testing.T) {
	badMissing := `architecture-beta
    service a(server)[A]
    a:R -- L:missing
`
	if _, err := Render(badMissing, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error for missing architecture node in edge")
	}

	badDup := `architecture-beta
    service a(server)[A]
    service a(disk)[B]
`
	if _, err := Render(badDup, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error for duplicate architecture service ID")
	}
}

func TestDiagArchBlock(t *testing.T) {
	src := `block-beta
columns 3
  a["Frontend"]:1
  b(("API Gateway")):1
  c[("Database")]:1
  block:infra:3
    k1["Cache"]
    k2["Queue"]
    k3["Worker"]
  end
  a --> b
  b --> c
  b --> k1
  style a fill:#f9f,stroke:#333
`
	for _, mode := range []ThemeMode{ThemeModeLight(), ThemeModeCSSVars()} {
		opts := DefaultRenderOptions()
		opts.ThemeMode = mode
		res, err := Render(src, opts)
		if err != nil {
			t.Fatalf("block render failed: %v", err)
		}
		if res.DiagramType != DiagramBlock {
			t.Fatalf("expected DiagramBlock, got %v", res.DiagramType)
		}
		assertArchValidSVGAndPNG(t, "block", res)
		assertArchHitMapBounds(t, "block", res.HitMap, []string{"a", "b", "c", "k1", "k2", "k3"}, 3)
		conn := res.HitMap.DirectConnected("b")
		if len(conn.UpstreamNodes) != 1 || len(conn.DownstreamNodes) != 2 {
			t.Fatalf("block: expected b to have 1 upstream & 2 downstream, got %+v", conn)
		}
	}
}

func TestDiagArchBlockErrors(t *testing.T) {
	badCols := `block-beta
columns 0
  a["A"]
`
	if _, err := Render(badCols, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error for invalid block columns 0")
	}
}

func TestDiagArchC4(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantNodes []string
		minEdges  int
	}{
		{
			name: "C4Context",
			src: `C4Context
  title System Context diagram for Internet Banking System
  Enterprise_Boundary(b0, "BankBoundary0") {
    Person(customerA, "Banking Customer A", "A customer of the bank.")
    System(SystemAA, "Internet Banking System", "Allows customers to view info.")
    SystemDb(SystemDB, "Ledger DB", "Stores balances")
  }
  System_Ext(SystemE, "Mainframe Banking System", "Core banking")
  Rel(customerA, SystemAA, "Uses", "HTTPS")
  Rel(SystemAA, SystemDB, "Reads/Writes", "SQL")
  BiRel(SystemAA, SystemE, "Syncs", "XML")
`,
			wantNodes: []string{"customerA", "SystemAA", "SystemDB", "SystemE"},
			minEdges:  3,
		},
		{
			name: "C4Dynamic",
			src: `C4Dynamic
  Container(c1, "Single-Page App", "JS", "UI")
  Container(c2, "API", "Go", "JSON API")
  ContainerDb(c3, "DB", "SQLite", "Data")
  Rel(c1, c2, "Submits credentials", "JSON/HTTPS")
  Rel(c2, c3, "Selects user", "SQL")
`,
			wantNodes: []string{"c1", "c2", "c3"},
			minEdges:  2,
		},
		{
			name: "C4Deployment",
			src: `C4Deployment
  Deployment_Node(dn, "AWS", "Cloud") {
    Deployment_Node(ec2, "Ubuntu", "EC2") {
      Container(api, "API", "Go", "Serves requests")
    }
  }
  ContainerDb(rds, "RDS", "Postgres", "Stores data")
  Rel(api, rds, "Queries", "TCP")
`,
			wantNodes: []string{"api", "rds"},
			minEdges:  1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Render(tc.src, DefaultRenderOptions())
			if err != nil {
				t.Fatalf("%s render failed: %v", tc.name, err)
			}
			if res.DiagramType != DiagramC4 {
				t.Fatalf("%s: expected DiagramC4, got %v", tc.name, res.DiagramType)
			}
			assertArchValidSVGAndPNG(t, tc.name, res)
			assertArchHitMapBounds(t, tc.name, res.HitMap, tc.wantNodes, tc.minEdges)
		})
	}

	badRel := `C4Context
  Person(a, "A")
  Rel(a, unknownTarget, "Calls")
`
	if _, err := Render(badRel, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error for C4 Rel to unknown target")
	}
}

func TestDiagArchRequirement(t *testing.T) {
	src := `requirementDiagram
    requirement test_req {
        id: 1
        text: the test text.
        risk: high
        verifymethod: test
    }

    functionalRequirement test_req2 {
        id: 1.1
        text: the second test text.
        risk: low
        verifymethod: inspection
    }

    element test_entity {
        type: simulation
        docRef: reqs/sim.md
    }

    test_entity - satisfies -> test_req2
    test_req - traces -> test_req2
    test_req - contains -> test_entity

    classDef critical fill:#fee,stroke:#c00
    class test_req critical
`
	for _, mode := range []ThemeMode{ThemeModeLight(), ThemeModeCSSVars()} {
		opts := DefaultRenderOptions()
		opts.ThemeMode = mode
		res, err := Render(src, opts)
		if err != nil {
			t.Fatalf("requirement render failed: %v", err)
		}
		if res.DiagramType != DiagramRequirement {
			t.Fatalf("expected DiagramRequirement, got %v", res.DiagramType)
		}
		assertArchValidSVGAndPNG(t, "requirement", res)
		assertArchHitMapBounds(t, "requirement", res.HitMap, []string{"test_req", "test_req2", "test_entity"}, 3)
		conn := res.HitMap.DirectConnected("test_req")
		if len(conn.DownstreamNodes) != 2 {
			t.Fatalf("requirement: expected test_req to have 2 downstream nodes, got %+v", conn)
		}
	}
}

func TestDiagArchUsecase(t *testing.T) {
	src := `usecase-beta
    direction LR
    actor user(Customer)
    actor admin(Admin)@{type: hollow}
    actor bot(Bot)@{type: awesome}

    systemBoundary shop(Online Shop)@{type: package}
        login(Sign In)
        checkout(Checkout)@{business: true}
        pay[Process Payment]
        verify(Verify Card)
    end

    json order@{
        "id": 42,
        "items": ["book", "pen"],
        "meta": {"paid": true}
    }

    user --> login
    user --> checkout
    admin --|> user
    checkout ..> include : verify
    pay ..> extend : checkout
    checkout --> order
    note for checkout "Requires active session"

    classDef highlight fill:#eef,stroke:#36c
    class checkout highlight
`
	// Note: dependency arrow syntax in usecase-beta is `..> : include` / `..> : extend`
	src = strings.ReplaceAll(src, "..> include : verify", "..> : include verify")
	src = strings.ReplaceAll(src, "..> extend : checkout", "..> : extend checkout")

	for _, mode := range []ThemeMode{ThemeModeLight(), ThemeModeCSSVars()} {
		opts := DefaultRenderOptions()
		opts.ThemeMode = mode
		res, err := Render(src, opts)
		if err != nil {
			t.Fatalf("usecase render failed: %v", err)
		}
		if res.DiagramType != DiagramUsecase {
			t.Fatalf("expected DiagramUsecase, got %v", res.DiagramType)
		}
		assertArchValidSVGAndPNG(t, "usecase", res)
		assertArchHitMapBounds(t, "usecase", res.HitMap, []string{"user", "admin", "bot", "login", "checkout", "pay", "verify", "order", "note-0"}, 7)
		conn := res.HitMap.DirectConnected("checkout")
		if len(conn.UpstreamNodes) < 2 || len(conn.DownstreamNodes) < 2 {
			t.Fatalf("usecase: expected checkout connectivity, got %+v", conn)
		}
	}
}

func TestDiagArchUsecaseErrors(t *testing.T) {
	badInclude := `usecase-beta
    actor a
    u(Use Case)
    a ..> : include u
`
	if _, err := Render(badInclude, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error when include connects actor to usecase")
	}

	badJSON := `usecase-beta
    json cfg@{ invalid }
`
	if _, err := Render(badJSON, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error for invalid JSON in usecase")
	}

	badGen := `usecase-beta
    actor a
    u(Use Case)
    a --|> u
`
	if _, err := Render(badGen, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error for actor-to-usecase generalization")
	}
}

func TestDiagArchSankey(t *testing.T) {
	src := `sankey-beta
Agricultural 'waste',Bio-conversion,124.729
Bio-conversion,Liquid,0.597
Bio-conversion,Losses,26.862
Bio-conversion,Solid,280.322
Bio-conversion,Gas,81.144
`
	for _, mode := range []ThemeMode{ThemeModeLight(), ThemeModeCSSVars()} {
		opts := DefaultRenderOptions()
		opts.ThemeMode = mode
		res, err := Render(src, opts)
		if err != nil {
			t.Fatalf("sankey render failed: %v", err)
		}
		if res.DiagramType != DiagramSankey {
			t.Fatalf("expected DiagramSankey, got %v", res.DiagramType)
		}
		assertArchValidSVGAndPNG(t, "sankey", res)
		assertArchHitMapBounds(t, "sankey", res.HitMap, []string{"Agricultural 'waste'", "Bio-conversion", "Liquid", "Losses", "Solid", "Gas"}, 5)
		conn := res.HitMap.DirectConnected("Bio-conversion")
		if len(conn.UpstreamNodes) != 1 || len(conn.DownstreamNodes) != 4 {
			t.Fatalf("sankey: expected Bio-conversion 1 up / 4 down, got %+v", conn)
		}
	}

	cyclic := `sankey-beta
A,B,10
B,C,5
C,A,2
`
	if _, err := Render(cyclic, DefaultRenderOptions()); err == nil {
		t.Fatal("expected cycle error in sankey")
	}
}

func TestDiagArchGitGraph(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "LR",
			src: `gitGraph
    commit id: "init" tag: "v0.1"
    branch develop
    checkout develop
    commit id: "feat-1" type: HIGHLIGHT
    commit id: "feat-2"
    checkout main
    merge develop id: "m1" tag: "v1.0"
    branch hotfix order: 1
    commit id: "fix" type: REVERSE
    checkout main
    cherry-pick id: "fix"
`,
		},
		{
			name: "TB",
			src: `gitGraph TB:
    commit id: "c1"
    branch feat
    commit id: "c2"
    checkout main
    merge feat
`,
		},
		{
			name: "BT",
			src: `gitGraph BT:
    commit id: "c1"
    branch feat
    commit id: "c2"
    checkout main
    merge feat
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Render(tc.src, DefaultRenderOptions())
			if err != nil {
				t.Fatalf("gitGraph %s render failed: %v", tc.name, err)
			}
			if res.DiagramType != DiagramGitGraph {
				t.Fatalf("expected DiagramGitGraph, got %v", res.DiagramType)
			}
			assertArchValidSVGAndPNG(t, "gitGraph-"+tc.name, res)
		})
	}

	badMerge := `gitGraph
    commit
    merge main
`
	if _, err := Render(badMerge, DefaultRenderOptions()); err == nil {
		t.Fatal("expected error merging branch into itself")
	}
}

func TestDiagArchKanban(t *testing.T) {
	src := `---
config:
  kanban:
    ticketBaseUrl: 'https://example.com/issues/#TICKET#'
---
kanban
  todo[Todo]
    t1[Create Documentation]@{ assigned: "Alice", ticket: "VV-101", priority: "High" }
    t2[Add Unit Tests]@{ priority: "Very High" }
  doing[In Progress]
    t3[Port Diagrams]@{ assigned: "Bob", ticket: "VV-102", priority: "Low" }
  done[Done]
    t4[Initial Setup]
`
	opts := DefaultRenderOptions()
	res, err := Render(src, opts)
	if err != nil {
		t.Fatalf("kanban render failed: %v", err)
	}
	if res.DiagramType != DiagramKanban {
		t.Fatalf("expected DiagramKanban, got %v", res.DiagramType)
	}
	assertArchValidSVGAndPNG(t, "kanban", res)
	if len(res.Links) != 2 {
		t.Fatalf("kanban: expected 2 ticket links, got %d (%+v)", len(res.Links), res.Links)
	}
	if !strings.Contains(res.SVG, "https://example.com/issues/VV-101") {
		t.Fatalf("kanban: expected expanded ticket URL in SVG")
	}
}
