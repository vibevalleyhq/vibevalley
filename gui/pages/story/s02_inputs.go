package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func stories02Inputs() []StorySpec {
	return []StorySpec{
		{
			ID: "button", Title: "Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Button", BoardUI: "https://www.boardui.com/components/button",
			Status: StatusReady, Summary: "Unified BoardUI button supporting Primary, Secondary, Ghost, and Danger tones, sizes, and icons.",
			Keywords: []string{"按钮", "提交", "操作", "action", "cta", "primary"},
			Snippet:  "design.Button(\"Create Issue\", design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeMD, LeadingIcon: \"add\"}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("variant", "Variant", "primary", "primary", "secondary", "ghost", "danger")
				k.Enum("size", "Size", "md", "sm", "md", "lg")
				k.Bool("withIcon", "Leading Icon", true)
				k.String("label", "Button Label", "Create Issue")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				varSig := k.Enum("variant", "Variant", "primary", "primary", "secondary", "ghost", "danger")
				sizeSig := k.Enum("size", "Size", "md", "sm", "md", "lg")
				iconSig := k.Bool("withIcon", "Leading Icon", true)
				lblSig := k.String("label", "Button Label", "Create Issue")
				myui.Dynamic(func() {
					opts := design.ButtonOptions{
						Tone: parseButtonVariant(varSig.Get()),
						Size: parseControlSize(sizeSig.Get()),
					}
					if iconSig.Get() {
						opts.LeadingIcon = "add"
					}
					lbl := lblSig.Get()
					if d == DataWorstCase {
						lbl = FixtureTitle(d)
					}
					design.Button(lbl, opts, p).Label("story-demo-button")
				})
			},
			Variants: []Variant{
				{Name: "Primary", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Primary", design.ButtonOptions{Tone: design.ButtonPrimary}, p)
				}},
				{Name: "Secondary", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Secondary", design.ButtonOptions{Tone: design.ButtonSecondary}, p)
				}},
				{Name: "Ghost", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Ghost", design.ButtonOptions{Tone: design.ButtonGhost}, p)
				}},
				{Name: "Danger", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.Button("Danger", design.ButtonOptions{Tone: design.ButtonDanger}, p)
				}},
			},
		},
		{
			ID: "icon-button", Title: "Icon Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Button (IconOnly) / IconButton", BoardUI: "https://www.boardui.com/components/button",
			Status: StatusReady, Summary: "Square icon-only triggers including active toggle, compact, and danger tones.",
			Keywords: []string{"图标按钮", "icon", "toggle", "compact"},
			Snippet:  "design.Button(\"\", design.ButtonOptions{Tone: design.ButtonSecondary, LeadingIcon: \"refresh\", IconOnly: true, Tooltip: \"Refresh\"}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("active", "Active State", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				actSig := k.Bool("active", "Active State", false)
				myui.Dynamic(func() {
					act := actSig.Get()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Button("", design.ButtonOptions{Tone: design.ButtonSecondary, LeadingIcon: "refresh", IconOnly: true, Active: act, Tooltip: "Refresh"}, p)
						design.Button("", design.ButtonOptions{Tone: design.ButtonDanger, LeadingIcon: "trash", IconOnly: true, Tooltip: "Delete"}, p)
						design.Button("", design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM, LeadingIcon: "copy", IconOnly: true, Tooltip: "Copy"}, p)
						design.IconToggleButton("pin", 14, "Pin", act, p)
					})
				})
			},
		},
		{
			ID: "close-button", Title: "Close Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.CloseButton", BoardUI: "https://www.boardui.com/components/close-button",
			Status: StatusReady, Summary: "Compact ghost icon-only dismiss trigger for drawers, modals, cards, and banners.",
			Keywords: []string{"关闭按钮", "dismiss", "close", "x"},
			Snippet:  "design.CloseButton(\"Close\", p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				clicks := myui.NewSignal(0)
				myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					design.CloseButton("Close panel", p).Label("story-demo-close-btn").OnClick(func() {
						clicks.Set(clicks.Peek() + 1)
					})
					myui.Text(func() string {
						return fmt.Sprintf("Dismissed %d×", clicks.Get())
					}).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
				})
			},
		},
		{
			ID: "link-button", Title: "Link Button", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.LinkButton", BoardUI: "https://www.boardui.com/components/link-button",
			Status: StatusReady, Summary: "Inline text-link action button with accent or subtle tone and optional icons.",
			Keywords: []string{"链接按钮", "跳转", "link", "inline", "action"},
			Snippet:  "design.LinkButton(\"View changelog\", design.LinkButtonOptions{TrailingIcon: \"next\"}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("subtle", "Subtle Tone", false)
				k.Bool("icon", "Trailing Icon", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				subSig := k.Bool("subtle", "Subtle Tone", false)
				iconSig := k.Bool("icon", "Trailing Icon", true)
				myui.Dynamic(func() {
					lbl := "View release notes"
					if d == DataWorstCase {
						lbl = FixtureTitle(d)
					}
					opts := design.LinkButtonOptions{Subtle: subSig.Get(), Tooltip: "Open details"}
					if iconSig.Get() {
						opts.TrailingIcon = "next"
					}
					design.LinkButton(lbl, opts, p).Label("story-demo-link-btn")
				})
			},
			Variants: []Variant{
				{Name: "Accent", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.LinkButton("Documentation", design.LinkButtonOptions{TrailingIcon: "next"}, p)
				}},
				{Name: "Subtle", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					design.LinkButton("Reset defaults", design.LinkButtonOptions{LeadingIcon: "refresh", Subtle: true}, p)
				}},
			},
		},
		{
			ID: "button-group", Title: "Button Group", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.ButtonGroup", BoardUI: "https://www.boardui.com/components/button-group",
			Status: StatusReady, Summary: "Fused horizontal group of action buttons with shared hairline borders.",
			Keywords: []string{"按钮组", "工具条", "group", "pill"},
			Snippet:  "design.ButtonGroup(items, activeID, onSelect, p)",
			Knobs: func(k *Knobs) {
				k.Enum("active", "Active Segment", "board", "board", "list", "gantt")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				actSig := k.Enum("active", "Active Segment", "board", "board", "list", "gantt")
				items := []design.ButtonGroupItem{
					{ID: "board", Label: "Board", Icon: "issues", Tooltip: "Kanban view"},
					{ID: "list", Label: "List", Icon: "filter", Tooltip: "List view"},
					{ID: "gantt", Label: "Gantt", Icon: "calendar", Tooltip: "Timeline view"},
				}
				if d == DataWorstCase {
					items[0].Label = "Kanban-Board-View"
				}
				myui.Dynamic(func() {
					design.ButtonGroup(items, actSig.Get(), func(id string) { actSig.Set(id) }, p)
				})
			},
		},
		{
			ID: "input", Title: "Text Input", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Input", BoardUI: "https://www.boardui.com/components/input",
			Status: StatusReady, Summary: "Single-line Papertrails input with leading icon, trailing unit, and invalid state.",
			Keywords: []string{"输入框", "文本", "textfield", "input", "form"},
			Snippet:  "design.Input(valSig, design.InputOptions{Placeholder: \"Enter email...\", LeadingIcon: \"search\"}, p)",
			Knobs: func(k *Knobs) {
				k.String("value", "Input Value", "shenkuo@vibevalley.dev")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				valSig := k.String("value", "Input Value", "shenkuo@vibevalley.dev")
				ph := "Enter email or identifier..."
				if d == DataWorstCase {
					ph = FixtureEmail(d)
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
					design.Input(valSig, design.InputOptions{
						Placeholder:  ph,
						Label:        "story-demo-input",
						LeadingIcon:  "search",
						TrailingText: "UTF-8",
						Size:         design.ControlSizeMD,
					}, p)
					myui.Text(func() string {
						return "Value: " + valSig.Get()
					}).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				})
			},
			Variants: []Variant{
				{Name: "Compact SM", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					sig := myui.NewSignal("compact")
					design.Input(sig, design.InputOptions{Placeholder: "Compact...", Size: design.ControlSizeSM}, p)
				}},
				{Name: "Invalid", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					sig := myui.NewSignal("invalid@@host")
					design.Input(sig, design.InputOptions{Placeholder: "Email", Invalid: true, TrailingText: "err"}, p)
				}},
			},
		},
		{
			ID: "textarea", Title: "Textarea", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Textarea", BoardUI: "https://www.boardui.com/components/textarea",
			Status: StatusReady, Summary: "Multi-line Papertrails text area with focus and invalid border styling.",
			Keywords: []string{"多行输入", "文本域", "textarea", "multiline"},
			Snippet:  "design.Textarea(bodySig, design.TextareaOptions{Placeholder: \"Write notes...\", MinHeight: 96}, p)",
			Knobs: func(k *Knobs) {
				k.String("body", "Body Text", "Drafting release checklist for Story workbench...")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				bodySig := k.String("body", "Body Text", "Drafting release checklist for Story workbench...")
				ph := "Write multi-line prompt or note..."
				if d == DataWorstCase {
					ph = FixtureSubtitle(d)
				}
				design.Textarea(bodySig, design.TextareaOptions{
					Placeholder: ph,
					Label:       "story-demo-textarea",
					MinHeight:   96,
					MaxHeight:   180,
				}, p)
			},
			Variants: []Variant{
				{Name: "Invalid", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					sig := myui.NewSignal("Missing required description")
					design.Textarea(sig, design.TextareaOptions{MinHeight: 72, Invalid: true}, p)
				}},
			},
		},
		{
			ID: "number-field", Title: "Number Field", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.NumberField", BoardUI: "https://www.boardui.com/components/number-field",
			Status: StatusReady, Summary: "Numeric stepper with minus/plus buttons, min/max clamping, and optional unit.",
			Keywords: []string{"数字输入", "步进器", "number", "stepper", "numeric"},
			Snippet:  "design.NumberField(valSig, design.NumberFieldOptions{Min: 0, Max: 120, Step: 5, Unit: \"s\"}, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				initVal := 30.0
				maxVal := 120.0
				if d == DataWorstCase {
					initVal = 99995.0
					maxVal = 100000.0
				}
				valSig := myui.NewSignal(initVal)
				myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
					design.NumberField(valSig, design.NumberFieldOptions{
						Min:   0,
						Max:   maxVal,
						Step:  5,
						Unit:  "s",
						Label: "story-number-timeout",
					}, p)
					myui.Text(func() string {
						return fmt.Sprintf("Current: %.0fs", valSig.Get())
					}).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
				})
			},
		},
		{
			ID: "slider", Title: "Slider", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.Slider", BoardUI: "https://www.boardui.com/components/slider",
			Status: StatusReady, Summary: "Range slider with custom painted Papertrails track, fill, and thumb.",
			Keywords: []string{"滑块", "范围", "slider", "range"},
			Snippet:  "design.Slider(valSig, 0, 100, 5, p)",
			Knobs: func(k *Knobs) {
				k.Float("val", "Value", 60, 0, 100, 5)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				valSig := k.Float("val", "Value", 60, 0, 100, 5)
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(320)).Children(func() {
					design.Slider(valSig, 0, 100, 5, p)
					myui.Text(func() string {
						return fmt.Sprintf("Value: %.0f%%", valSig.Get())
					}).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, 600, p.Ink)...)
				})
			},
		},
		{
			ID: "input-otp", Title: "Input OTP", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.InputOTP", BoardUI: "https://www.boardui.com/components/input-otp",
			Status: StatusReady, Summary: "Segmented N-digit one-time-passcode input backed by a reactive string signal.",
			Keywords: []string{"验证码", "一次性密码", "otp", "pin", "code"},
			Snippet:  "design.InputOTP(codeSig, 6, p)",
			Knobs: func(k *Knobs) {
				k.String("code", "Passcode", "4821")
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				codeSig := k.String("code", "Passcode", "4821")
				design.InputOTP(codeSig, 6, p)
			},
		},
		{
			ID: "file-upload", Title: "File Upload", Group: GroupInputs, Ring: 1,
			GoPath: "gui/widgets.FileUpload", BoardUI: "https://www.boardui.com/components/file-upload",
			Status: StatusReady, Summary: "Dropzone upload card with file picker trigger and removable attached file list.",
			Keywords: []string{"文件上传", "附件", "upload", "dropzone", "file"},
			Snippet:  "widgets.FileUpload(widgets.FileUploadOptions{Title: \"Drop assets\", Files: files, OnPick: onPick, OnRemove: onRemove}, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				files := []widgets.FileUploadItem{
					{Name: "architecture-spec.md", SizeLabel: "42 KB"},
					{Name: "preview-light.png", SizeLabel: "1.4 MB"},
				}
				if d == DataWorstCase {
					files = []widgets.FileUploadItem{
						{Name: "extremely_long_unbreakable_release_bundle_v2_final_2026.tar.zst", SizeLabel: "999.9 MB"},
						{Name: FixtureTitle(d) + ".pdf", SizeLabel: "18.2 MB"},
					}
				}
				rev := myui.NewSignal(0)
				myui.Dynamic(func() {
					_ = rev.Get()
					myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(420)).Children(func() {
						widgets.FileUpload(widgets.FileUploadOptions{
							Title:       "Drop files or click to attach",
							Hint:        "PNG, PDF, Markdown, or Go source up to 25 MB",
							ButtonLabel: "Choose files",
							Files:       files,
							OnPick: func() {
								files = append(files, widgets.FileUploadItem{
									Name:      fmt.Sprintf("attachment-%d.txt", len(files)+1),
									SizeLabel: "12 KB",
								})
								rev.Set(rev.Peek() + 1)
							},
							OnRemove: func(idx int) {
								if idx < 0 || idx >= len(files) {
									return
								}
								files = append(files[:idx], files[idx+1:]...)
								rev.Set(rev.Peek() + 1)
							},
						}, p)
					})
				})
			},
		},
		{
			ID: "search-field", Title: "Search Field", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.SearchField / SearchFieldWithHint", BoardUI: "https://www.boardui.com/components/search-field",
			Status: StatusReady, Summary: "Search input with magnifying glass icon, clear trigger, and shortcut hint.",
			Keywords: []string{"搜索框", "过滤", "search", "query", "find"},
			Snippet:  "design.SearchFieldWithHint(querySig, \"Search issues...\", \"⌘K\", p)",
			Knobs: func(k *Knobs) {
				k.String("query", "Search Query", "")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				qSig := k.String("query", "Search Query", "")
				ph := "Search components..."
				if d == DataWorstCase {
					ph = FixtureTitle(d)
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
					design.SearchField(qSig, ph, p).Label("story-demo-searchfield")
					design.SearchFieldWithHint(qSig, ph, "⌘K", p).Label("story-demo-searchfield-hint")
				})
			},
		},
		{
			ID: "icon-caret-button", Title: "Caret Trigger", Group: GroupInputs, Ring: 0,
			GoPath: "gui/design.IconCaretButton", BoardUI: "https://www.boardui.com/components/dropdown",
			Status: StatusReady, Summary: "Icon trigger with rotating caret indicator for menus and selectors.",
			Keywords: []string{"下拉触发", "caret", "dropdown", "trigger"},
			Snippet:  "design.IconCaretButton(\"filter\", \"Filter\", open, p)",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Open State", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				openSig := k.Bool("open", "Open State", false)
				myui.Dynamic(func() {
					open := openSig.Get()
					design.IconCaretButton("filter", "Filter options", open, p).
						Label("story-demo-caret").
						OnClick(func() { openSig.Set(!open) })
				})
			},
		},
		{
			ID: "token-input", Title: "Token Input Chips", Group: GroupInputs, Ring: 2,
			GoPath: "gui/components/chat.InlinePartChip", BoardUI: "https://www.boardui.com/components/token-input",
			Status: StatusConverge, Summary: "Removable inline @mention, #issue, and file reference chips for composers.",
			Keywords: []string{"标签输入", "提及", "token", "mention", "chip"},
			Snippet:  "chat.InlinePartChip(p, chat.DraftInlinePart{Kind: \"file\", Label: \"view.go\"}, onRemove)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				parts := []chat.DraftInlinePart{
					{Key: "p1", Kind: "file", Token: "@gui/pages/story/view.go", Label: "gui/pages/story/view.go"},
					{Key: "p2", Kind: "skill", Token: "/" + FixtureName(d), Label: "/" + FixtureName(d)},
					{Key: "p3", Kind: "issue", Token: "#42", Label: "#42"},
				}
				myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					for _, part := range parts {
						chat.InlinePartChip(p, part, func() {})
					}
				})
			},
		},
	}
}

func parseButtonVariant(name string) design.ButtonVariant {
	switch name {
	case "primary":
		return design.ButtonPrimary
	case "ghost":
		return design.ButtonGhost
	case "danger":
		return design.ButtonDanger
	default:
		return design.ButtonSecondary
	}
}

func parseControlSize(name string) design.ControlSize {
	switch name {
	case "sm":
		return design.ControlSizeSM
	case "lg":
		return design.ControlSizeLG
	default:
		return design.ControlSizeMD
	}
}
