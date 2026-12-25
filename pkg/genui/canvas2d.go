package genui

import (
	"fmt"
	"strings"
)

func compileCanvas2DSVGImpl(width, height float32, commands []CanvasCmd, fontFamily string) string {
	w := max(width, 1)
	h := max(height, 1)
	if fontFamily == "" {
		fontFamily = "sans-serif"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g" width="%g" height="%g">`, w, h, w, h)
	for _, cmd := range commands {
		writeCanvasCmdSVG(&b, cmd, fontFamily)
	}
	b.WriteString("</svg>")
	return b.String()
}

func writeCanvasCmdSVG(b *strings.Builder, cmd CanvasCmd, fontFamily string) {
	switch cmd.Op {
	case "rect":
		rx := float32(0)
		if cmd.Rx != nil {
			rx = *cmd.Rx
		}
		fmt.Fprintf(b, `<rect x="%g" y="%g" width="%g" height="%g" rx="%g" fill="%s" stroke="%s"/>`,
			cmd.X, cmd.Y, cmd.W, cmd.H, rx, escXMLAttr(orDefault(cmd.Fill, "#4d7a2a")), escXMLAttr(orDefault(cmd.Stroke, "none")))
	case "circle":
		fmt.Fprintf(b, `<circle cx="%g" cy="%g" r="%g" fill="%s" stroke="%s"/>`,
			cmd.Cx, cmd.Cy, cmd.R, escXMLAttr(orDefault(cmd.Fill, "#4d7a2a")), escXMLAttr(orDefault(cmd.Stroke, "none")))
	case "line":
		sw := float32(1.5)
		if cmd.StrokeWidth != nil {
			sw = *cmd.StrokeWidth
		}
		fmt.Fprintf(b, `<line x1="%g" y1="%g" x2="%g" y2="%g" stroke="%s" stroke-width="%g"/>`,
			cmd.X1, cmd.Y1, cmd.X2, cmd.Y2, escXMLAttr(orDefault(cmd.Stroke, "#5e5852")), sw)
	case "text":
		sz := float32(12)
		if cmd.Size != nil {
			sz = *cmd.Size
		}
		fmt.Fprintf(b, `<text x="%g" y="%g" fill="%s" font-family="%s" font-size="%g">%s</text>`,
			cmd.X, cmd.Y, escXMLAttr(orDefault(cmd.Fill, "#1c1917")), escXMLAttr(fontFamily), sz, escXML(cmd.Text))
	case "path":
		sw := float32(1.5)
		if cmd.StrokeWidth != nil {
			sw = *cmd.StrokeWidth
		}
		fmt.Fprintf(b, `<path d="%s" fill="%s" stroke="%s" stroke-width="%g"/>`,
			escXMLAttr(cmd.D), escXMLAttr(orDefault(cmd.Fill, "none")), escXMLAttr(orDefault(cmd.Stroke, "#4d7a2a")), sw)
	}
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func escXML(raw string) string {
	r := strings.ReplaceAll(raw, "&", "&amp;")
	r = strings.ReplaceAll(r, "<", "&lt;")
	return strings.ReplaceAll(r, ">", "&gt;")
}

func escXMLAttr(raw string) string {
	return strings.ReplaceAll(escXML(raw), `"`, "&quot;")
}
