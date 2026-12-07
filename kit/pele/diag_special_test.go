package pele

import (
	"bytes"
	"encoding/xml"
	"image/png"
	"strings"
	"testing"
)

func assertValidXML(t *testing.T, name string, res *RenderResult) {
	t.Helper()
	if res == nil {
		t.Fatalf("%s: nil RenderResult", name)
	}
	if res.Width <= 0 || res.Height <= 0 {
		t.Fatalf("%s: invalid dimensions %vx%v", name, res.Width, res.Height)
	}
	if !strings.HasPrefix(res.SVG, "<svg ") || !strings.HasSuffix(res.SVG, "</svg>") {
		t.Fatalf("%s: SVG missing <svg> wrapper", name)
	}
	dec := xml.NewDecoder(strings.NewReader(res.SVG))
	for {
		if _, err := dec.Token(); err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("%s: invalid XML in SVG: %v", name, err)
		}
	}
}

func assertValidSVGAndPNG(t *testing.T, name string, res *RenderResult) {
	t.Helper()
	assertValidXML(t, name, res)
	pngBytes, err := res.PNG(1.0)
	if err != nil {
		t.Fatalf("%s: oksvg PNG rasterization failed: %v", name, err)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("%s: decoded PNG invalid: %v", name, err)
	}
}

func TestDiagSpecialAllNineTypes(t *testing.T) {
	cases := []struct {
		name     string
		wantType DiagramType
		src      string
		wantSub  []string
	}{
		{
			name:     "info_basic",
			wantType: DiagramInfo,
			src: `info
showInfo
title System Information
accTitle: Info Title
accDescr: Info Description`,
			wantSub: []string{"pele-info", "Pele v0.1.0", "System Information", "Info Title"},
		},
		{
			name:     "packet_tcp",
			wantType: DiagramPacket,
			src: `packet-beta
title TCP Header
0-15: "Source Port"
16-31: "Destination Port"
32-63: "Sequence Number"
+16: "Window"
+16: "Checksum"`,
			wantSub: []string{"pele-packet", "Source Port", "Destination Port", "Sequence Number", "TCP Header"},
		},
		{
			name:     "packet_split_row_and_descending",
			wantType: DiagramPacket,
			src: `---
config:
  packet:
    bitsPerRow: 16
    bitOrder: descending
---
packet
0-23: "Wide Field"
24-31: "Tail"`,
			wantSub: []string{"pele-packet", "Wide Field", "Tail"},
		},
		{
			name:     "treeview_indented",
			wantType: DiagramTreeView,
			src: `---
config:
  treeView:
    showIcons: true
---
treeView-beta
title Project Files
src/
    main.go ::: highlight ## Entry point
    util.go icon(file)
README.md ## Documentation`,
			wantSub: []string{"pele-treeView", "Project Files", "pele-tree-highlight", "Entry point", "README.md"},
		},
		{
			name:     "treeview_box_drawing",
			wantType: DiagramTreeView,
			src: `treeView-beta
root/
├── alpha/
│   ├── one.txt
│   └── two.txt
└── beta.rs`,
			wantSub: []string{"pele-treeView", "alpha", "one.txt", "two.txt", "beta.rs"},
		},
		{
			name:     "cynefin_full",
			wantType: DiagramCynefin,
			src: `cynefin-beta
title Incident Domains
complex
  "Emergent outage"
complicated
  "Database tuning"
clear
  "Password reset"
chaotic
  "Region failover"
confusion
  "Unknown alert 1"
  "Unknown alert 2"
  "Unknown alert 3"
  "Unknown alert 4"
chaotic --> complex : "Stabilize"
complex --> complicated : "Analyze"
clear --> chaotic : "Complacency"`,
			wantSub: []string{"pele-cynefin", "Incident Domains", "Emergent outage", "+1 more", "Stabilize", "pele-cynefin-cliff"},
		},
		{
			name:     "eventmodeling_full",
			wantType: DiagramEventModeling,
			src: `eventmodeling
title Order Flow
// Line comment
/* Block comment */
entity Orders.Cart
tf 01 ui Orders.AddToCart { item: "book" }
tf 02 cmd Orders.AddItem ->> 01 [[AddPayload]]
tf 03 evt Orders.ItemAdded ->> 02
rf 04 rmo Orders.CartView ->> 03
tf 05 pcr Orders.Mailer ->> 03
data AddPayload ` + "`json`" + ` {
  "sku": "B1",
  "qty": 1
}
note 02 {
  Validates inventory before accepting
}
gwt 02
  given evt ItemAdded
  when cmd AddItem
  then evt ItemAdded`,
			wantSub: []string{"pele-eventmodeling", "Order Flow", "AddToCart", "ItemAdded", "CartView", "Validates inventory", "Given / When / Then"},
		},
		{
			name:     "ishikawa_fishbone",
			wantType: DiagramIshikawa,
			src: `ishikawa-beta
Blurry Photo
    Process
        Out of focus
            Auto-focus failed
        Shutter speed
    Equipment
        Dirty lens
        Low battery
    Environment
        Poor lighting`,
			wantSub: []string{"pele-ishikawa", "Blurry Photo", "Process", "Out of focus", "Auto-focus failed", "Poor lighting"},
		},
		{
			name:     "railroad_ir",
			wantType: DiagramRailroad,
			src: `railroad-beta
title IR Syntax
expr = sequence(nonterminal("term"), zeroOrMore(sequence(choice(terminal("+"), terminal("-")), nonterminal("term"))));
atom = choice(optional(terminal("-")), oneOrMore(special("digit")));`,
			wantSub: []string{"pele-railroad", "IR Syntax", "expr", "term", "digit"},
		},
		{
			name:     "railroad_ebnf",
			wantType: DiagramRailroad,
			src: `railroad-ebnf-beta
title "EBNF Grammar"
(* ISO comment *)
expr ::= term, { ("+" | "-"), term } ;
factor = [ "-" ], ( ident | ? numeric literal ? ) - "reserved" ;`,
			wantSub: []string{"pele-railroad", "EBNF Grammar", "expr", "factor", "numeric literal"},
		},
		{
			name:     "railroad_abnf",
			wantType: DiagramRailroad,
			src: `railroad-abnf-beta
title ABNF Rule
; ABNF comment
ipv4 = 1*3DIGIT "." 2DIGIT [ %x30-39 / "x" ] ;`,
			wantSub: []string{"pele-railroad", "ABNF Rule", "ipv4", "DIGIT", "%x30-39", "1–3×", "2×"},
		},
		{
			name:     "railroad_peg",
			wantType: DiagramRailroad,
			src: `railroad-peg-beta
title PEG Grammar
# PEG comment
ident <- !keyword alpha+ (&"." / .?) ;`,
			wantSub: []string{"pele-railroad", "PEG Grammar", "ident", "!keyword", "alpha"},
		},
		{
			name:     "venn_3set_styled",
			wantType: DiagramVenn,
			src: `venn-beta
title Engineering Skills
set A["Frontend"]: 20
  text a1["CSS"]
set B["Backend"]: 20
  text b1["Go"]
set C["Infra"]: 15
union A,B["Fullstack"]: 6
union A,B,C["Core"]: 2
style A fill:#4c78a8, fill-opacity:0.35
style A,B fill:rgb(245, 133, 24)`,
			wantSub: []string{"pele-venn", "Engineering Skills", "Frontend", "Backend", "Fullstack", "Core", "CSS", "Go"},
		},
		{
			name:     "wardley_full",
			wantType: DiagramWardley,
			src: `---
config:
  wardley-beta:
    showGrid: true
---
wardley-beta
title Tea Shop
size [900, 600]
evolution Genesis @ 0.25 -> Custom @ 0.5 -> Product @ 0.75 -> Commodity @ 1.0
anchor Business [0.95, 0.63]
component Cup of Tea [0.79, 0.61] label [10, -5]
component Cup [0.73, 0.78] (buy)
component Tea [0.63, 0.81] (market)
component Hot Water [0.52, 0.80]
component Kettle [0.43, 0.35] (build) inertia
component Power [0.10, 0.70] (outsource)
pipeline Kettle {
  component Camp Kettle [0.25]
  component Electric Kettle [0.65]
}
Business -> Cup of Tea
Cup of Tea +> Cup ; "holds"
Cup of Tea -.-> Tea
Cup of Tea -> Hot Water
Hot Water -> Kettle
Kettle -> Power
evolve Kettle 0.62
note "Key bottleneck" [0.30, 0.20]
annotations [0.15, 0.05]
annotation 1, [0.43, 0.35] "Standardizing kettles"
accelerator De-regulation [0.60, 0.45]
deaccelerator Legacy [0.25, 0.40]`,
			wantSub: []string{"pele-wardley", "Tea Shop", "Cup of Tea", "pele-wardley-inertia", "pele-wardley-pipeline", "Standardizing kettles", "De-regulation", "Legacy"},
		},
	}

	reg := NewBuiltinRegistry()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := DefaultRenderOptions()
			res, err := reg.Render(tc.src, opts)
			if err != nil {
				t.Fatalf("%s: Render failed: %v", tc.name, err)
			}
			if res.DiagramType != tc.wantType {
				t.Fatalf("%s: got DiagramType %v, want %v", tc.name, res.DiagramType, tc.wantType)
			}
			for _, sub := range tc.wantSub {
				if !strings.Contains(res.SVG, sub) {
					t.Errorf("%s: SVG missing expected substring %q", tc.name, sub)
				}
			}
			assertValidSVGAndPNG(t, tc.name+"/light", res)

			// Dark mode
			darkOpts := DefaultRenderOptions()
			darkOpts.ThemeMode = ThemeModeDark()
			darkRes, err := reg.Render(tc.src, darkOpts)
			if err != nil {
				t.Fatalf("%s/dark: Render failed: %v", tc.name, err)
			}
			assertValidSVGAndPNG(t, tc.name+"/dark", darkRes)

			// CSS variables mode (XML well-formedness)
			cssOpts := DefaultRenderOptions()
			cssOpts.ThemeMode = ThemeModeCSSVars()
			cssRes, err := reg.Render(tc.src, cssOpts)
			if err != nil {
				t.Fatalf("%s/css: Render failed: %v", tc.name, err)
			}
			assertValidXML(t, tc.name+"/css", cssRes)
		})
	}
}

func TestDiagSpecialNarrowMaxWidth(t *testing.T) {
	maxW := 260.0
	reg := NewBuiltinRegistry()
	samples := []struct {
		name string
		src  string
	}{
		{"packet_narrow", "packet-beta\n0-15: \"Source Port\"\n16-31: \"Destination Port\"\n32-63: \"Very Long Sequence Number Header\"\n"},
		{"treeview_narrow", "treeView-beta\nvery-long-root-directory-name/\n    nested-subdir-alpha/\n        deeply-nested-configuration-file.yaml ## Detailed description text\n"},
		{"eventmodeling_narrow", "eventmodeling\ntf 01 ui Orders.PlaceOrder { item: \"widget\" }\ntf 02 cmd Orders.SubmitOrder ->> 01\ntf 03 evt Orders.OrderSubmitted ->> 02\ntf 04 rmo Orders.OrderSummary ->> 01 ->> 03\n"},
		{"ishikawa_narrow", "ishikawa-beta\nSlow Response\n  Network\n    High latency\n  Database\n    Missing index\n"},
		{"railroad_narrow", "railroad-beta\nstmt = sequence(terminal(\"SELECT\"), nonterminal(\"columns\"), terminal(\"FROM\"), nonterminal(\"table\"), optional(sequence(terminal(\"WHERE\"), nonterminal(\"condition\"))));\n"},
		{"wardley_narrow", "wardley-beta\nanchor User [0.95, 0.50]\ncomponent Web App [0.75, 0.45]\ncomponent Cloud DB [0.30, 0.85]\nUser -> Web App\nWeb App -> Cloud DB\n"},
	}
	for _, s := range samples {
		t.Run(s.name, func(t *testing.T) {
			opts := DefaultRenderOptions()
			opts.MaxWidth = &maxW
			opts.Monospace = []MonospacePart{MonoFiles}
			res, err := reg.Render(s.src, opts)
			if err != nil {
				t.Fatalf("%s: Render failed: %v", s.name, err)
			}
			assertValidSVGAndPNG(t, s.name, res)
		})
	}
}

func TestDiagSpecialErrors(t *testing.T) {
	reg := NewBuiltinRegistry()
	errCases := []struct {
		name     string
		src      string
		wantCode ErrorCode
	}{
		{"packet_non_contiguous", "packet-beta\n0-7: \"A\"\n10-15: \"B\"\n", ErrorSemantic},
		{"packet_end_before_start", "packet-beta\n10-5: \"Bad\"\n", ErrorSemantic},
		{"packet_zero_bits", "packet-beta\n+0: \"Zero\"\n", ErrorSemantic},
		{"eventmodeling_dup_id", "eventmodeling\ntf 01 ui A\ntf 01 cmd B\n", ErrorSemantic},
		{"venn_unknown_union", "venn-beta\nset A\nunion A,B\n", ErrorSemantic},
		{"wardley_bad_coord", "wardley-beta\ncomponent X [150.0, 0.5]\n", ErrorSemantic},
		{"wardley_missing_pipeline_parent", "wardley-beta\npipeline Missing {\n  component Child [0.5]\n}\n", ErrorSemantic},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := reg.Render(tc.src, DefaultRenderOptions())
			if err == nil {
				t.Fatalf("%s: expected error, got nil", tc.name)
			}
			if err.Code != tc.wantCode {
				t.Fatalf("%s: got error code %v (%s), want %v", tc.name, err.Code, err.Message, tc.wantCode)
			}
		})
	}
}
