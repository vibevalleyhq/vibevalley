package rich

import "vibevalley.dev/vibevalley/kit/markdown"

// AttachmentPrefix is the canonical VibeValley attachment HTTP path prefix.
const AttachmentPrefix = "/api/v1/attachment/"

// VvMarkdownAttachmentImage is one extracted inline attachment image returned by SplitAttachmentImages.
type VvMarkdownAttachmentImage struct {
	ID     string `json:"id"`
	Alt    string `json:"alt"`
	RawURL string `json:"rawUrl"`
}

// VvMarkdownSegment is one segment produced by SplitAttachmentImages ("markdown" or "images").
type VvMarkdownSegment struct {
	Kind  string                      `json:"kind"`
	Text  string                      `json:"text,omitempty"`
	Items []VvMarkdownAttachmentImage `json:"items,omitempty"`
}

// ExtractAttachmentID extracts a VibeValley attachment ID from `/api/v1/attachment/<id>`
// or `http(s)://<host>/api/v1/attachment/<id>`.
func ExtractAttachmentID(rawURL string) (string, bool) {
	return markdown.ExtractImageIDWithPrefix(rawURL, AttachmentPrefix)
}

// SplitAttachmentImages splits Markdown text into alternating "markdown" and "images" segments
// for inline `/api/v1/attachment/<id>` images outside fenced and inline code blocks.
func SplitAttachmentImages(text string) []VvMarkdownSegment {
	raw := markdown.SplitPrefixImages(text, AttachmentPrefix)
	out := make([]VvMarkdownSegment, 0, len(raw))
	for _, seg := range raw {
		switch seg.Kind {
		case markdown.SegmentMarkdown:
			out = append(out, VvMarkdownSegment{
				Kind: "markdown",
				Text: seg.Markdown,
			})
		case markdown.SegmentImages:
			items := make([]VvMarkdownAttachmentImage, len(seg.Images))
			for i, img := range seg.Images {
				items[i] = VvMarkdownAttachmentImage{
					ID:     img.ID,
					Alt:    img.Alt,
					RawURL: img.RawURL,
				}
			}
			out = append(out, VvMarkdownSegment{
				Kind:  "images",
				Items: items,
			})
		}
	}
	return out
}
