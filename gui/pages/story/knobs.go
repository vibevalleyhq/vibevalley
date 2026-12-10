package story

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// KnobKind identifies the value type of a live inspector knob.
type KnobKind uint8

const (
	KnobBool KnobKind = iota
	KnobEnum
	KnobString
	KnobFloat
)

// KnobEntry stores one live myui.Signal knob and its inspector metadata.
type KnobEntry struct {
	Key       string
	Label     string
	Kind      KnobKind
	BoolSig   *myui.Signal[bool]
	EnumSig   *myui.Signal[string]
	EnumOpts  []string
	StringSig *myui.Signal[string]
	FloatSig  *myui.Signal[float32]
	FloatMin  float32
	FloatMax  float32
	FloatStep float32
}

// Knobs holds per-story reactive signals created once and shared between the live stage
// and the right-hand inspector without rebuilding subtrees.
type Knobs struct {
	Entries    []KnobEntry
	byKey      map[string]int
	LayerStack *design.LayerStack
	OnLayerOps func()
}

// NewKnobs initializes an empty per-story Knobs container.
func NewKnobs(layers *design.LayerStack, onLayerOps func()) *Knobs {
	if layers == nil {
		layers = design.NewLayerStack()
	}
	return &Knobs{
		byKey:      make(map[string]int, 8),
		LayerStack: layers,
		OnLayerOps: onLayerOps,
	}
}

// Bool declares or retrieves a boolean signal knob.
func (k *Knobs) Bool(key, label string, def bool) *myui.Signal[bool] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].BoolSig
	}
	sig := myui.NewSignal(def)
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:     key,
		Label:   label,
		Kind:    KnobBool,
		BoolSig: sig,
	})
	return sig
}

// Enum declares or retrieves a string-enum signal knob.
func (k *Knobs) Enum(key, label, def string, opts ...string) *myui.Signal[string] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].EnumSig
	}
	sig := myui.NewSignal(def)
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:      key,
		Label:    label,
		Kind:     KnobEnum,
		EnumSig:  sig,
		EnumOpts: opts,
	})
	return sig
}

// String declares or retrieves a free-text string signal knob.
func (k *Knobs) String(key, label, def string) *myui.Signal[string] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].StringSig
	}
	sig := myui.NewSignal(def)
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:       key,
		Label:     label,
		Kind:      KnobString,
		StringSig: sig,
	})
	return sig
}

// Float declares or retrieves a bounded float32 signal knob.
func (k *Knobs) Float(key, label string, def, minV, maxV, step float32) *myui.Signal[float32] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].FloatSig
	}
	if step <= 0 {
		step = 1
	}
	sig := myui.NewSignal(design.ClampFloat32(def, minV, maxV))
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:       key,
		Label:     label,
		Kind:      KnobFloat,
		FloatSig:  sig,
		FloatMin:  minV,
		FloatMax:  maxV,
		FloatStep: step,
	})
	return sig
}

// NotifyLayers pings the inspector probe after a story opens or closes a LayerStack entry.
func (k *Knobs) NotifyLayers() {
	if k != nil && k.OnLayerOps != nil {
		k.OnLayerOps()
	}
}

// RenderInspectorKnobs renders Run-Once interactive controls for every knob in k.
// Must be mounted outside myui.Dynamic (e.g. inside myui.DynamicOn keyed on story ID)
// so string TextField knobs retain focus and caret across signal updates.
func RenderInspectorKnobs(p design.Palette, k *Knobs) {
	if k == nil || len(k.Entries) == 0 {
		myui.Text("No configurable knobs for this story.").Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.TextColor(p.Faint),
		)
		return
	}
	myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
		for i := range k.Entries {
			entry := k.Entries[i]
			switch entry.Kind {
			case KnobBool:
				renderBoolKnob(p, entry)
			case KnobEnum:
				renderEnumKnob(p, entry)
			case KnobString:
				renderStringKnob(p, entry)
			case KnobFloat:
				renderFloatKnob(p, entry)
			}
		}
	})
}

func renderBoolKnob(p design.Palette, e KnobEntry) {
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.Justify(style.SpaceBetween),
		style.Align(style.Center),
		style.Gap(8),
	).Children(func() {
		myui.Text(e.Label).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Ink),
		)
		design.Switch(e.BoolSig, "", p).Label("story-knob-" + e.Key)
	})
}

func renderEnumKnob(p design.Palette, e KnobEntry) {
	myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
		myui.Text(e.Label).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Muted),
		)
		myui.Row().Style(style.Wrap(true), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
			for _, opt := range e.EnumOpts {
				val := opt
				myui.ButtonBase().
					Label("story-knob-"+e.Key+"-"+val).
					Style(
						style.Height(24),
						style.PaddingX(8),
						style.Radius(design.DefaultRadii.SM),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.BorderWidth(1),
						style.Dynamic(func() style.Attr {
							if e.EnumSig.Get() == val {
								return style.Background(p.Selected)
							}
							return style.Background(p.Card)
						}),
						style.Dynamic(func() style.Attr {
							if e.EnumSig.Get() == val {
								return style.BorderColor(p.Accent)
							}
							return style.BorderColor(p.Line)
						}),
					).
					OnClick(func() { e.EnumSig.Set(val) }).
					Children(func() {
						myui.Text(val).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.Size2XS.Size),
							style.FontWeight(design.FontWeightRegular),
							style.Dynamic(func() style.Attr {
								if e.EnumSig.Get() == val {
									return style.TextColor(p.Accent)
								}
								return style.TextColor(p.Muted)
							}),
						)
					})
			}
		})
	})
}

func renderStringKnob(p design.Palette, e KnobEntry) {
	myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
		myui.Text(e.Label).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Muted),
		)
		design.TextField(e.StringSig, e.Label, p).Label("story-knob-" + e.Key)
	})
}

func renderFloatKnob(p design.Palette, e KnobEntry) {
	myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Justify(style.SpaceBetween),
			style.Align(style.Center),
		).Children(func() {
			myui.Text(e.Label).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeXS.Size),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
			)
			myui.Dynamic(func() {
				v := e.FloatSig.Get()
				txt := fmt.Sprintf("%.1f", v)
				if math.Abs(float64(v-float32(int(v)))) < 0.01 {
					txt = fmt.Sprintf("%.0f", v)
				}
				myui.Text(txt).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Ink)...)
			})
		})
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Width(style.Percent(100))).Children(func() {
			design.CompactIconButton("minus", "Decrease "+e.Label, design.CompactToneDefault, p).
				Label("story-knob-" + e.Key + "-dec").
				OnClick(func() {
					next := design.ClampFloat32(e.FloatSig.Get()-e.FloatStep, e.FloatMin, e.FloatMax)
					e.FloatSig.Set(next)
				})
			myui.Box().Style(
				style.Grow(1),
				style.Height(6),
				style.Radius(3),
				style.Background(p.Line),
				style.Overflow(style.Clip),
			).Children(func() {
				myui.Box().Style(
					style.Height(style.Percent(100)),
					style.Radius(3),
					style.Background(p.Accent),
					style.Dynamic(func() style.Attr {
						span := e.FloatMax - e.FloatMin
						pct := float32(0)
						if span > 0 {
							pct = (e.FloatSig.Get() - e.FloatMin) / span * 100
						}
						return style.Width(style.Percent(design.ClampFloat32(pct, 0, 100)))
					}),
				)
			})
			design.CompactIconButton("add", "Increase "+e.Label, design.CompactToneDefault, p).
				Label("story-knob-" + e.Key + "-inc").
				OnClick(func() {
					next := design.ClampFloat32(e.FloatSig.Get()+e.FloatStep, e.FloatMin, e.FloatMax)
					e.FloatSig.Set(next)
				})
		})
	})
}
