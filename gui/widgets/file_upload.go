package widgets

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// FileUploadItem describes one attached file in FileUpload.
type FileUploadItem struct {
	Name      string
	SizeLabel string
}

// FileUploadOptions configures a FileUpload dropzone card and file list.
type FileUploadOptions struct {
	Title       string
	Hint        string
	ButtonLabel string
	Files       []FileUploadItem
	OnPick      func()
	OnRemove    func(int)
}

// FileUpload renders a dropzone upload card with a pick trigger and attached file list.
func FileUpload(opts FileUploadOptions, p design.Palette) myui.Element {
	title := opts.Title
	if title == "" {
		title = "Drop files here"
	}
	btnLabel := opts.ButtonLabel
	if btnLabel == "" {
		btnLabel = "Choose files"
	}
	return myui.Column().Label("file-upload").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(8),
	).Children(func() {
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
		).Children(func() {
			design.Icon("upload", design.IconSizeLG, p.Muted)
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if opts.Hint != "" {
				myui.Text(opts.Hint).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Muted),
					style.TextAlign(style.Center),
				)
			}
			pickBtn := design.Button(btnLabel, design.ButtonOptions{
				Tone:        design.ButtonSecondary,
				Size:        design.ControlSizeSM,
				LeadingIcon: "attach",
			}, p).Label("file-upload-pick")
			if opts.OnPick != nil {
				pickBtn.OnClick(opts.OnPick)
			}
		})

		if len(opts.Files) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				for idx, f := range opts.Files {
					i := idx
					file := f
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 10),
						style.Gap(8),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						design.Icon("file", design.IconSizeSM, p.Muted)
						myui.Text(file.Name).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.SizeXS.Size),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						if file.SizeLabel != "" {
							myui.Text(file.SizeLabel).Style(
								style.NoShrink(true),
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.Size2XS.Size),
								style.FontFeatures("tnum"),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						if opts.OnRemove != nil {
							design.CloseButton("Remove file", p).Label(fmt.Sprintf("file-upload-remove-%d", i)).OnClick(func() {
								opts.OnRemove(i)
							})
						}
					})
				}
			})
		}
	})
}
