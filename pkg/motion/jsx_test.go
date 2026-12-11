package motion

import (
	"strings"
	"testing"
)

func TestTranspileTSXPreservesLineNumbersAndGenerics(t *testing.T) {
	src := `import { Box, Text } from "vv:motion"

function identity<T>(x: T): T { return x }
const items: Array<number> = [1, 2, 3]

export function Card(props: { title: string }) {
  const ok = items.length < 10 && items.length > 0
  return (
    <Box dir="row" gap={16} pad={24} clip>
      {/* comment line */}
      <Box w={400} h={200} fill="#181c24">
        <Text>{props.title}</Text>
        <>Hello {identity<string>("world")}</>
      </Box>
    </Box>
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
	if !strings.Contains(out, `__jsx(Box, {dir: "row", gap: 16, pad: 24, clip: true}`) {
		t.Fatalf("expected Box JSX rewrite:\n%s", out)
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
