package motion

import (
	"strings"
	"testing"
)

func TestTranspileTSXPreservesLineNumbersAndGenerics(t *testing.T) {
	src := `import { Row, Rect, Txt } from "vv:motion"

function identity<T>(x: T): T { return x }
const items: Array<number> = [1, 2, 3]

export function Card(props: { title: string }) {
  const ok = items.length < 10 && items.length > 0
  return (
    <Row gap={16} padding={24} clip>
      {/* comment line */}
      <Rect width={400} height={200} fill="#181c24">
        <Txt text={props.title} />
        <>Hello {identity<string>("world")}</>
      </Rect>
    </Row>
  )
}
`
	out, used := TranspileTSX(src)
	if !used {
		t.Fatalf("expected usedJSX=true")
	}
	if strings.Count(out, "\n") != strings.Count(src, "\n") {
		t.Fatalf("newline count mismatch: got %d, want %d\nOUT:\n%s", strings.Count(out, "\n"), strings.Count(src, "\n"), out)
	}
	if !strings.Contains(out, "function identity<T>(x: T): T") {
		t.Fatalf("TS generic function damaged:\n%s", out)
	}
	if !strings.Contains(out, "Array<number>") {
		t.Fatalf("TS generic type damaged:\n%s", out)
	}
	if !strings.Contains(out, "__jsx(Row, {gap: 16, padding: 24, clip: true}") {
		t.Fatalf("expected Row JSX rewrite:\n%s", out)
	}
	if !strings.Contains(out, "__jsx(__Fragment, null") {
		t.Fatalf("expected Fragment JSX rewrite:\n%s", out)
	}
}

func TestTranspileTSXSpreadsAndIntrinsicLowercase(t *testing.T) {
	src := `const base = { radius: 12 }; const el = <rect {...base} fill="#fff" />;`
	out, used := TranspileTSX(src)
	if !used {
		t.Fatalf("expected usedJSX=true")
	}
	if !strings.Contains(out, `__jsx("rect", Object.assign({}, (base), {fill: "#fff"}))`) {
		t.Fatalf("unexpected spread output: %s", out)
	}
}
