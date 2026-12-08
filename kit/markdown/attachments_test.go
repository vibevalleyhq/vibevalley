package markdown

import (
	"reflect"
	"strings"
	"testing"
)

const testAttachPrefix = "/api/v1/attachment/"

func TestExtractImageIDWithPrefix(t *testing.T) {
	cases := []struct {
		url    string
		wantID string
		wantOK bool
	}{
		{"/api/v1/attachment/att-1", "att-1", true},
		{"http://127.0.0.1:8790/api/v1/attachment/att-2?v=1#top", "att-2", true},
		{"<https://example.com/api/v1/attachment/att%203>", "att 3", true},
		{"https://example.com/other/att-1", "", false},
		{"/api/v1/attachment/", "", false},
		{"/api/v1/attachment/att-1/extra", "", false},
	}
	for _, tc := range cases {
		id, ok := ExtractImageIDWithPrefix(tc.url, testAttachPrefix)
		if ok != tc.wantOK || id != tc.wantID {
			t.Fatalf("ExtractImageIDWithPrefix(%q) = (%q, %v), want (%q, %v)", tc.url, id, ok, tc.wantID, tc.wantOK)
		}
	}
}

func TestSplitPrefixImagesIgnoresCodeBlocks(t *testing.T) {
	md := strings.Join([]string{
		"Intro",
		"![Relative](/api/v1/attachment/att-rel-1)",
		"![Remote](http://127.0.0.1:8790/api/v1/attachment/att-http-2)",
		"Example `![inline](/api/v1/attachment/att-code-inline)` stays code.",
		"```md",
		"![fenced](/api/v1/attachment/att-code-fenced)",
		"```",
		"After",
	}, "\n")

	segs := SplitPrefixImages(md, testAttachPrefix)
	var ids []string
	for _, seg := range segs {
		if seg.Kind == SegmentImages {
			for _, img := range seg.Images {
				ids = append(ids, img.ID)
			}
		}
	}
	if !reflect.DeepEqual(ids, []string{"att-rel-1", "att-http-2"}) {
		t.Fatalf("unexpected ids: %+v", ids)
	}
	if len(segs) != 3 || segs[0].Kind != SegmentMarkdown || segs[1].Kind != SegmentImages || segs[2].Kind != SegmentMarkdown {
		t.Fatalf("unexpected segment structure: %+v", segs)
	}
}

func TestSplitPrefixImagesRegressions(t *testing.T) {
	// MD-C1: escaped backtick does not swallow image.
	mdEsc := `Escaped \` + "`" + ` ![Shot](/api/v1/attachment/att-esc-1) \` + "`" + ` end`
	segs := SplitPrefixImages(mdEsc, testAttachPrefix)
	var ids []string
	for _, seg := range segs {
		if seg.Kind == SegmentImages {
			for _, img := range seg.Images {
				ids = append(ids, img.ID)
			}
		}
	}
	if !reflect.DeepEqual(ids, []string{"att-esc-1"}) {
		t.Fatalf("MD-C1 failed: %+v", segs)
	}

	// MD-C2: HTML img with '>' in quoted attr.
	mdHTML := `<img alt="a > b" src="/api/v1/attachment/att-html-1" />`
	htmlSegs := SplitPrefixImages(mdHTML, testAttachPrefix)
	if len(htmlSegs) != 1 || htmlSegs[0].Kind != SegmentImages || len(htmlSegs[0].Images) != 1 {
		t.Fatalf("MD-C2 failed: %+v", htmlSegs)
	}
	if htmlSegs[0].Images[0].ID != "att-html-1" || htmlSegs[0].Images[0].Alt != "a > b" {
		t.Fatalf("MD-C2 image fields mismatch: %+v", htmlSegs[0].Images[0])
	}

	// Unicode + unclosed delimiters never panic.
	tricky := "中文 ![未闭合(/api/v1/attachment/a1 `unclosed <img src=\"/api/v1/attachment/a2"
	trickySegs := SplitPrefixImages(tricky, testAttachPrefix)
	if len(trickySegs) != 1 || trickySegs[0].Kind != SegmentMarkdown {
		t.Fatalf("tricky input unexpected segments: %+v", trickySegs)
	}
}
