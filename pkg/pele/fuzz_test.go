package pele

import "testing"

func FuzzRender(f *testing.F) {
	seeds := []string{
		"flowchart LR\n  A[Start] --> B[End]",
		"sequenceDiagram\n  Alice->>Bob: Hello",
		"classDiagram\n  class A { +int x }",
		"stateDiagram-v2\n  [*] --> S1",
		"erDiagram\n  A ||--o{ B : rel",
		"gantt\n  title T\n  Task :2026-01-01, 2d",
		"mindmap\n  root\n    child",
		"gitGraph\n  commit",
		"pie\n  \"A\" : 10",
		"timeline\n  2026 : Launch",
		"journey\n  title J\n  section S\n    Step: 3: Me",
		"xychart-beta\n  x-axis [a, b]\n  bar [1, 2]",
		"kanban\n  Col\n    t1[Task]",
		"quadrantChart\n  x-axis A --> B\n  y-axis C --> D\n  P: [0.5, 0.5]",
		"sankey-beta\nA,B,1",
		"C4Context\n  Person(u, \"U\")",
		"architecture-beta\n  service a[A]",
		"block-beta\n  A B",
		"---\ntitle: Bad\n---\n<<<>>>",
		"",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, src string) {
		_, _ = Render(src, RenderOptions{
			ThemeMode: ThemeModeLight(),
			Limit:     8192,
		})
	})
}
