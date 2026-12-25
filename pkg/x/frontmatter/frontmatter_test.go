package frontmatter

import (
	"testing"
)

func TestSplit(t *testing.T) {
	h, b, ok := Split("---\r\nname: demo\r\n---\r\nbody\r\n")
	if !ok || h != "name: demo" || b != "body\n" {
		t.Fatalf("CRLF Split = (%q, %q, %v)", h, b, ok)
	}
	if h, b, ok := Split("---\n---\nrest"); !ok || h != "" || b != "rest" {
		t.Fatalf("empty fence Split = (%q, %q, %v)", h, b, ok)
	}
	if h, b, ok := Split("---\n---"); !ok || h != "" || b != "" {
		t.Fatalf("empty bare fence Split = (%q, %q, %v)", h, b, ok)
	}
	if h, b, ok := Split("---\nk: v\n---"); !ok || h != "k: v" || b != "" {
		t.Fatalf("trailing fence Split = (%q, %q, %v)", h, b, ok)
	}
	if h, b, ok := Split("plain text"); ok || h != "" || b != "plain text" {
		t.Fatalf("plain Split = (%q, %q, %v)", h, b, ok)
	}
}

func TestParseMap(t *testing.T) {
	got := ParseMap("name:  hello \nenabled: true\ncount: 3\nempty:\nnested:\n  a: 1\n")
	if got["name"] != "hello" || got["enabled"] != "true" || got["count"] != "3" || got["empty"] != "" {
		t.Fatalf("unexpected ParseMap result: %+v", got)
	}
	if _, exists := got["nested"]; exists {
		t.Fatalf("nested map should be ignored, got %+v", got)
	}
	if len(ParseMap("  \n")) != 0 || len(ParseMap(":::invalid")) != 0 {
		t.Fatalf("empty/invalid YAML should return empty map")
	}
}
