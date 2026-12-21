package ide

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ImageViewerProps configures the pure IDE ImageViewer presentation pane.
type ImageViewerProps struct {
	Path        string
	Title       string
	FormatLabel string
	Width       float32
	Height      float32
	HasDims     bool
	SizeLabel   string
	Zoom        float32 // <= 0 means Fit; > 0 means explicit zoom multiplier.
	Image       myui.ImageSource
	Loading     bool
	ErrMsg      string
	ScrollState *myui.ScrollState

	CanCopy     bool
	CanLightbox bool
	CanReveal   bool

	OnZoomOut        func()
	OnToggleZoom     func()
	OnZoomIn         func()
	OnCopyImage      func()
	OnOpenLightbox   func()
	OnRevealInFinder func()
}

// ImageSourceDims returns the intrinsic pixel/logical dimensions of a decoded image source.
func ImageSourceDims(src myui.ImageSource) (float32, float32, bool) {
	switch v := src.(type) {
	case *myui.Bitmap:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return float32(w), float32(h), true
		}
	case *myui.SVG:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

// ImageFormatLabel returns a short uppercase format tag (PNG, JPG, SVG, IMG) for a file path.
func ImageFormatLabel(path string) string {
	ext := strings.TrimPrefix(strings.ToUpper(filepath.Ext(path)), ".")
	if ext == "" {
		return "IMG"
	}
	if ext == "JPEG" {
		return "JPG"
	}
	return ext
}

// ImageViewer renders the pure IDE image preview toolbar, zoom controls, and image stage.
func ImageViewer(p design.Palette, props ImageViewerProps) {
	fmtLabel := props.FormatLabel
	if fmtLabel == "" {
		fmtLabel = ImageFormatLabel(props.Title)
		if fmtLabel == "IMG" {
			fmtLabel = ImageFormatLabel(props.Path)
		}
	}
	zoomLabel := "Fit"
	if props.Zoom > 0 {
		zoomLabel = fmt.Sprintf("%d%%", int(math.Round(float64(props.Zoom*100))))
	}
	toggleZoom := func() {
		if props.OnToggleZoom != nil {
			props.OnToggleZoom()
		}
	}

	myui.Column().
		Label("projects-source-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Column().
				Label("projects-image-viewer").
				Style(style.Grow(1), style.MinHeight(0), style.Gap(8)).
				Children(func() {
					myui.Row().
						Style(
							style.Height(32),
							style.PaddingX(10),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(7),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.NoShrink(true),
						).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								design.FileIcon(props.Title, false, false, 13.5, p)
								design.EllipsisText(props.Path,
									style.Shrink(1),
									style.MinWidth(0),
									design.FontMono(),
									style.FontSize(11.5),
									style.TextColor(p.Ink),
								)
								design.Tag(fmtLabel, design.TagToneNeutral, p)
								if props.HasDims {
									design.Tag(fmt.Sprintf("%d×%d", int(props.Width), int(props.Height)), design.TagToneNeutral, p)
								}
								if props.SizeLabel != "" {
									design.Tag(props.SizeLabel, design.TagToneNeutral, p)
								}
							})
							myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
								design.CompactIconButton("minus", "Zoom out", design.CompactToneDefault, p).
									Label("projects-image-zoom-out").
									OnClick(func() {
										if props.OnZoomOut != nil {
											props.OnZoomOut()
										}
									})
								myui.ButtonBase().
									Label("projects-image-zoom-reset").
									Tooltip("Toggle Fit / 100%").
									Style(style.Height(22), style.PaddingX(7), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
									OnClick(toggleZoom).
									Children(func() {
										myui.Text(zoomLabel).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
									})
								design.CompactIconButton("add", "Zoom in", design.CompactToneDefault, p).
									Label("projects-image-zoom-in").
									OnClick(func() {
										if props.OnZoomIn != nil {
											props.OnZoomIn()
										}
									})
								if props.CanCopy && props.OnCopyImage != nil {
									design.CompactIconButton("copy", "Copy image", design.CompactToneDefault, p).
										Label("projects-image-copy").
										OnClick(props.OnCopyImage)
								}
								if props.CanLightbox && props.OnOpenLightbox != nil {
									design.CompactIconButton("show", "Open in lightbox", design.CompactToneDefault, p).
										Label("projects-image-lightbox").
										OnClick(props.OnOpenLightbox)
								}
								if props.CanReveal && props.OnRevealInFinder != nil {
									design.CompactIconButton("folder", "Reveal in Finder", design.CompactToneDefault, p).
										Label("projects-image-reveal").
										OnClick(props.OnRevealInFinder)
								}
							})
						})

					if props.ErrMsg != "" {
						myui.Column().
							Label("projects-image-stage").
							Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								design.Icon("warn", 20, p.Berry)
								design.Text(props.ErrMsg, design.RoleCode, p, style.TextColor(p.Berry))
							})
						return
					}
					if props.Loading || props.Image == nil {
						myui.Column().
							Label("projects-image-stage").
							Style(style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								design.Text("Loading image…", design.RoleMuted, p)
							})
						return
					}

					imgSrc := props.Image
					if props.Zoom <= 0 {
						myui.Box().
							Label("projects-image-stage").
							Style(
								style.Grow(1),
								style.MinHeight(0),
								style.Width(style.Percent(100)),
								style.Padding(12),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(8),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Overflow(style.Clip),
							).
							Children(func() {
								myui.Image(func() myui.ImageSource { return imgSrc }).
									Fit(myui.Contain).
									Label("projects-image-bitmap").
									Style(
										style.Width(style.Percent(100)),
										style.Height(style.Percent(100)),
										style.MaxWidth(style.Percent(100)),
										style.MaxHeight(style.Percent(100)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(toggleZoom)
							})
						return
					}

					dispW := float32(640) * props.Zoom
					dispH := float32(420) * props.Zoom
					if props.HasDims && props.Width > 0 && props.Height > 0 {
						dispW = max(32, float32(math.Round(float64(props.Width*props.Zoom))))
						dispH = max(32, float32(math.Round(float64(props.Height*props.Zoom))))
					}
					myui.Box().
						Label("projects-image-stage").
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Radius(8),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Overflow(style.Clip),
						).
						Children(func() {
							imgSV := design.ScrollContainer(p, func() {
								myui.Box().
									Style(style.Padding(16), style.Align(style.Center), style.Justify(style.Center)).
									Children(func() {
										myui.Image(func() myui.ImageSource { return imgSrc }).
											Fit(myui.Contain).
											Label("projects-image-bitmap").
											Style(style.Width(dispW), style.Height(dispH), style.Cursor(style.CursorPointer)).
											OnClick(toggleZoom)
									})
							})
							if props.ScrollState != nil {
								imgSV.TrackScroll(props.ScrollState)
							}
							imgSV.Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)))
						})
				})
		})
}
