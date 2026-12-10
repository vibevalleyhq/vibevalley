package chat

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// AttachmentKind is the visual family of a ComposerAttachment tile.
type AttachmentKind string

const (
	AttachImage        AttachmentKind = "image"
	AttachDocument     AttachmentKind = "document"
	AttachSpreadsheet  AttachmentKind = "spreadsheet"
	AttachPresentation AttachmentKind = "presentation"
	AttachCode         AttachmentKind = "code"
	AttachVideo        AttachmentKind = "video"
)

// ComposerAttachment is one tile above the prompt. While Uploading, Progress (0..1) fills the
// circular ring around the file glyph.
type ComposerAttachment struct {
	ID        string
	Name      string
	Meta      string
	Kind      AttachmentKind
	Uploading bool
	Progress  float32
}

// ComposerAttachmentsProps configures the attachment tile row.
type ComposerAttachmentsProps struct {
	Items     []ComposerAttachment
	OnOpen    func(id string)
	OnDismiss func(id string)
}

// ContextPillKind selects the glyph and tint of a ContextPill.
type ContextPillKind string

const (
	PillFile    ContextPillKind = "file"
	PillCommand ContextPillKind = "command"
	PillIssue   ContextPillKind = "issue"
	PillGitRef  ContextPillKind = "gitref"
)

// ContextPill is one @file, /command, #issue or git-ref chip attached to the prompt.
type ContextPill struct {
	ID    string
	Kind  ContextPillKind
	Label string
}

// ContextPillsProps configures the context pill row.
type ContextPillsProps struct {
	Items    []ContextPill
	OnOpen   func(id string)
	OnRemove func(id string)
}

// PermissionMode is the agent's autonomy level shown as the composer's permission pill.
type PermissionMode string

const (
	PermissionAuto PermissionMode = "Auto"
	PermissionPlan PermissionMode = "Plan"
	PermissionAsk  PermissionMode = "Ask"
)

// ComposerPanelProps configures the two-row ComposerPanel. Draft is caller-owned. Running
// (or RunningSig, reactive) swaps Send for Stop and lights the rim.
type ComposerPanelProps struct {
	Draft       *myui.Signal[string]
	Placeholder string

	Queue       *QueuedPromptsBarProps
	Quote       *ContextQuoteProps
	Attachments ComposerAttachmentsProps
	Pills       ContextPillsProps
	Status      *ComposerStatusTabProps

	Permission   PermissionMode
	OnPermission func(next PermissionMode)
	Model        string
	Engine       string
	// Effort is 0..4 filled dots; OnEffort receives the next level when the dots are clicked.
	Effort    int
	OnEffort  func(next int)
	OnModel   func()
	OnAttach  func()
	OnMic     func()
	Recording bool

	Running    bool
	RunningSig *myui.Signal[bool]
	OnSend     func()
	OnStop     func()
}

var (
	attachTileBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(196),
		style.Align(style.Center),
		style.Gap(8),
		style.Padding(5, 6, 5, 5),
		style.Radius(10),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	attachGlyphCell = style.Of(
		style.Width(36), style.Height(36), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center),
	)
	pillBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(22),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(4),
		style.Padding(0, 4, 0, 8),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	panelToolbarBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(0, 8, 8, 8),
	)
	panelChipBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(26),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(0, 8),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	panelSendBase = style.Of(
		style.Width(28), style.Height(28), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(design.DefaultRadii.Full),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	panelInputBase = style.Of(
		style.Width(style.Percent(100)),
		style.MinHeight(44),
		style.Padding(10, 14, 4, 14),
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(14),
		style.LineHeight(1.45),
		style.Background(style.Transparent),
		style.BorderWidth(0),
	)
)

func attachmentTint(kind AttachmentKind, p design.Palette) style.Color {
	switch kind {
	case AttachImage:
		return p.Water
	case AttachSpreadsheet:
		return p.Leaf
	case AttachPresentation:
		return p.Wheat
	case AttachCode:
		return p.VioletInk
	case AttachVideo:
		return p.Berry
	default:
		return p.Accent
	}
}

func attachmentIconName(a ComposerAttachment) string {
	if filepath.Ext(a.Name) != "" {
		return a.Name
	}
	return "file." + map[AttachmentKind]string{
		AttachImage: "png", AttachDocument: "pdf", AttachSpreadsheet: "csv",
		AttachPresentation: "pdf", AttachCode: "go", AttachVideo: "mp4",
	}[a.Kind]
}

func attachmentGlyph(a ComposerAttachment, p design.Palette) {
	tint := attachmentTint(a.Kind, p)
	myui.Box().Style(attachGlyphCell).Draw(func(pt *myui.Painter, r myui.Rect) {
		pt.Fill(r, tint.Alpha(0.14), 8)
		if !a.Uploading {
			return
		}
		cx, cy, rad := r.X+r.W*0.5, r.Y+r.H*0.5, r.W*0.5-2.5
		var track myui.Path
		track.Circle(cx, cy, rad)
		pt.StrokePath(&track, 2.2, tint.Alpha(0.2))
		ratio := float64(min(max(a.Progress, 0), 1))
		if ratio <= 0 {
			return
		}
		var arc myui.Path
		steps := max(4, int(ratio*40))
		for i := 0; i <= steps; i++ {
			ang := -math.Pi/2 + 2*math.Pi*ratio*float64(i)/float64(steps)
			x, y := cx+rad*float32(math.Cos(ang)), cy+rad*float32(math.Sin(ang))
			if i == 0 {
				arc.MoveTo(x, y)
			} else {
				arc.LineTo(x, y)
			}
		}
		pt.StrokePath(&arc, 2.4, tint)
	}).Children(func() {
		design.FileIcon(attachmentIconName(a), false, false, 18, p)
	})
}

// ComposerAttachments renders attachment tiles (image, document, spreadsheet, presentation,
// code, video) with a circular upload ring and a dismiss button each.
func ComposerAttachments(props ComposerAttachmentsProps, p design.Palette) myui.Element {
	return myui.Row().Label("composer-attachments").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Wrap(true), style.Gap(8),
	).Children(func() {
		for _, a := range props.Items {
			tile := myui.Row().Label("attachment-"+a.ID).BaseStyle(
				attachTileBase, style.Background(p.Side), style.BorderColor(p.Line),
				style.Hover(style.BorderColor(p.LineStrong)),
			)
			if props.OnOpen != nil {
				tile.OnClick(func() { props.OnOpen(a.ID) })
			}
			tile.Children(func() {
				attachmentGlyph(a, p)
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					agentLabel(a.Name, p.Ink)
					meta := a.Meta
					if a.Uploading {
						meta = fmt.Sprintf("Uploading · %d%%", int(min(max(a.Progress, 0), 1)*100))
					}
					agentCaption(meta, p.Muted)
				})
				if props.OnDismiss != nil {
					design.IconButton("close", "Remove", false, p).Label("attachment-dismiss-" + a.ID).
						OnClick(func() { props.OnDismiss(a.ID) })
				}
			})
		}
	})
}

func contextPillLead(it ContextPill, p design.Palette) {
	glyph := func(s string, c style.Color) {
		myui.Text(s).Style(agentMonoAttrs, style.FontWeight(design.FontWeightMedium), style.TextColor(c))
	}
	switch it.Kind {
	case PillCommand:
		glyph("/", p.Accent)
	case PillIssue:
		glyph("#", p.Water)
	case PillGitRef:
		design.Icon("branch", design.IconSizeXS, p.VioletInk)
	default:
		design.FileIcon(it.Label, false, false, 13, p)
	}
}

// ContextPills renders @file (with its file icon), /command, #issue and git-ref chips.
func ContextPills(props ContextPillsProps, p design.Palette) myui.Element {
	return myui.Row().Label("context-pills").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Wrap(true), style.Gap(6),
	).Children(func() {
		for _, it := range props.Items {
			pill := myui.Row().Label("pill-"+it.ID).BaseStyle(
				pillBase, style.Background(p.Hover), style.BorderColor(p.Line),
				style.Hover(style.BorderColor(p.LineStrong)),
			)
			if props.OnOpen != nil {
				pill.OnClick(func() { props.OnOpen(it.ID) })
			}
			pill.Children(func() {
				contextPillLead(it, p)
				label := strings.TrimPrefix(strings.TrimPrefix(it.Label, "@"), "/")
				agentLabel(label, p.Ink).Style(style.MaxWidth(180))
				if props.OnRemove != nil {
					design.IconButton("close", "Remove", false, p).Label("pill-remove-" + it.ID).
						OnClick(func() { props.OnRemove(it.ID) })
				}
			})
		}
	})
}

func permissionTone(m PermissionMode, p design.Palette) (string, style.Color) {
	switch m {
	case PermissionPlan:
		return "idea", p.Water
	case PermissionAsk:
		return "lock", p.WarnInk
	default:
		return "bolt", p.Accent
	}
}

func nextPermission(m PermissionMode) PermissionMode {
	switch m {
	case PermissionAuto:
		return PermissionPlan
	case PermissionPlan:
		return PermissionAsk
	default:
		return PermissionAuto
	}
}

func composerEffortDots(level int, p design.Palette) {
	myui.Box().Style(style.Width(26), style.Height(8), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		for i := range 4 {
			var dot myui.Path
			dot.Circle(r.X+2.5+float32(i)*6.5, r.Y+r.H*0.5, 2.2)
			if i < level {
				pt.FillPath(&dot, p.Accent)
			} else {
				pt.FillPath(&dot, p.Faint.Alpha(0.45))
			}
		}
	})
}

func composerToolbar(props ComposerPanelProps, running *myui.Signal[bool], p design.Palette) {
	draft := props.Draft
	myui.Row().BaseStyle(panelToolbarBase).Children(func() {
		design.IconButton("attach", "Attach", false, p).Label("composer-attach").OnClick(func() {
			if props.OnAttach != nil {
				props.OnAttach()
			}
		})
		mode := props.Permission
		if mode == "" {
			mode = PermissionAuto
		}
		icon, tone := permissionTone(mode, p)
		myui.ButtonBase().Label("composer-permission").Style(
			panelChipBase, style.Background(tone.Alpha(0.12)), style.BorderColor(tone.Alpha(0.3)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() {
			if props.OnPermission != nil {
				props.OnPermission(nextPermission(mode))
			}
		}).Children(func() {
			design.Icon(icon, design.IconSizeXS, tone)
			agentLabel(string(mode), tone)
		})
		myui.ButtonBase().Label("composer-model").Style(
			panelChipBase, style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() {
			if props.OnModel != nil {
				props.OnModel()
			}
		}).Children(func() {
			design.EngineLogo(props.Engine, 14, p)
			agentLabel(props.Model, p.Ink).Style(style.MaxWidth(140))
		})
		myui.ButtonBase().Label("composer-effort").Style(
			style.Padding(4, 2), style.Cursor(style.CursorPointer), style.Radius(design.DefaultRadii.SM),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() {
			if props.OnEffort != nil {
				props.OnEffort((props.Effort + 1) % 5)
			}
		}).Children(func() { composerEffortDots(props.Effort, p) })
		agentSpacer()
		design.IconButton("record", "Voice input", props.Recording, p).Label("composer-mic").OnClick(func() {
			if props.OnMic != nil {
				props.OnMic()
			}
		})
		myui.Show(running, func() {
			myui.ButtonBase().Label("composer-stop").Style(panelSendBase, style.Background(p.Ink)).OnClick(func() {
				if props.OnStop != nil {
					props.OnStop()
				}
			}).Children(func() { design.Icon("stop", design.IconSizeSM, p.Page) })
		}, func() {
			myui.ButtonBase().Label("composer-send").Style(
				panelSendBase,
				style.Background(func() style.Color {
					if strings.TrimSpace(draft.Get()) == "" && len(props.Attachments.Items) == 0 {
						return p.Faint.Alpha(0.5)
					}
					return p.Accent
				}),
			).OnClick(func() {
				if props.OnSend != nil {
					props.OnSend()
				}
			}).Children(func() { design.Icon("send", design.IconSizeSM, p.OnAccent) })
		})
	})
}

// ComposerPanel renders the two-row agent composer: attachments, context pills and the prompt on
// top; attach, permission pill, model chip with effort dots, mic and send/stop below. The card is
// wrapped in the rim light while running; Queue and Status hang above and below it.
func ComposerPanel(props ComposerPanelProps, p design.Palette) myui.Element {
	draft := props.Draft
	if draft == nil {
		draft = myui.NewSignal("")
	}
	props.Draft = draft
	running := props.RunningSig
	if running == nil {
		running = myui.NewSignal(props.Running)
	}
	placeholder := props.Placeholder
	if placeholder == "" {
		placeholder = "Message the agent — @ to add context, / for commands"
	}
	return myui.Column().Label("composer-panel").Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).Children(func() {
		if props.Queue != nil && len(props.Queue.Items) > 0 {
			QueuedPromptsBar(*props.Queue, p)
		}
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(0)).Children(func() {
			ComposerLoader(ComposerLoaderProps{ActiveSig: running, Radius: 16, Body: func() {
				myui.Column().Style(
					style.Width(style.Percent(100)), style.MinWidth(0), style.Radius(16), style.BorderWidth(1),
					style.Background(p.Elevated), style.BorderColor(p.Line), style.Focused(style.BorderColor(p.Focus)),
				).Children(func() {
					if props.Quote != nil && strings.TrimSpace(props.Quote.Text) != "" {
						ContextQuote(p, *props.Quote)
					}
					if len(props.Attachments.Items) > 0 || len(props.Pills.Items) > 0 {
						myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 0, 12), style.Gap(8)).Children(func() {
							if len(props.Attachments.Items) > 0 {
								ComposerAttachments(props.Attachments, p)
							}
							if len(props.Pills.Items) > 0 {
								ContextPills(props.Pills, p)
							}
						})
					}
					inp := myui.TextAreaBase(draft)
					inp.Lines(1, 8)
					inp.Placeholder(placeholder)
					inp.OnSubmit(func() {
						if inp.Composing() || running.Peek() || props.OnSend == nil {
							return
						}
						props.OnSend()
					})
					inp.Label("composer-input").Style(panelInputBase, style.TextColor(p.Ink))
					composerToolbar(props, running, p)
				})
			}}, p)
			if props.Status != nil {
				ComposerStatusTab(*props.Status, p)
			}
		})
	})
}
