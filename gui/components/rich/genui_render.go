package rich

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	kit "vibevalley.dev/vibevalley/pkg/genui"
)

// Props configures native interactive UI rendering on mygo/ui.
type Props struct {
	Spec        string
	Streaming   bool
	Interrupted bool
	// Track, when set, reactively pulls (spec, streaming, interrupted) from a parent
	// streaming signal without needing an Effect-to-Signal relay.
	Track             func() (spec string, streaming, interrupted bool)
	Session           *Session
	Width             float32
	OnInsertSelection func([]Selection)
}

// Render mounts a retained reactive view of an assistant's ```ui fence.
// Top-level and nested component lists are keyed via myui.For so newly streamed
// siblings never unmount or interrupt an active slider drag or keyboard focus.
func Render(p design.Palette, props Props) myui.Element {
	sess := props.Session
	if sess == nil {
		sess = NewSession()
	}
	width := props.Width
	if width <= 0 {
		width = 600
	}
	if props.Track == nil {
		sess.syncQuiet(props.Spec, props.Streaming, props.Interrupted)
	}
	trackDoc := func() {
		if props.Track != nil {
			spec, streaming, interrupted := props.Track()
			sess.syncQuiet(spec, streaming, interrupted)
		} else if sess.docRev != nil {
			_ = sess.docRev.Get()
		}
	}
	innerW := max(float32(120), width-30)

	updater := func(key string, val kit.StateValue) {
		sess.updateState(key, val)
	}

	return myui.Column().Style(style.Width(width)).Children(func() {
		myui.Column().Style(
			style.Width(width),
			style.Gap(12),
			style.Padding(14),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.For(
				func() []componentRowItem {
					trackDoc()
					doc := sess.Resolve()
					if doc.Root == nil {
						return nil
					}
					return buildComponentRows(doc.Root.Kind.Children, innerW)
				},
				func(item componentRowItem) string { return item.key },
				func(item componentRowItem) {
					if item.metrics != "" {
						renderMetricRow(p, sess, item.metrics, innerW)
						return
					}
					if node, ok := sess.resolveNodeByID(item.nodeID); ok {
						renderNode(p, sess, node, trackDoc, updater, innerW)
					}
				},
			)

			myui.Dynamic(func() {
				trackDoc()
				if sess.rev != nil {
					_ = sess.rev.Get()
				}
				curDoc := sess.Resolve()
				var fields []Selection
				if curDoc.Root != nil {
					for _, node := range curDoc.Root.Kind.Children {
						fields = visibleFields(fields, node.Kind)
					}
				}
				if sess.HasError() || sess.Interrupted() || len(curDoc.Diagnostics) > 0 {
					design.Text(locales.ChatAnswerIncomplete(), design.RoleCaption, p, style.TextColor(p.WarnInk))
				} else if curDoc.IsComplete && len(fields) > 0 && props.OnInsertSelection != nil {
					design.Divider(p)
					selectedFields := fields
					myui.Row().Style(style.Justify(style.End), style.Width(style.Fill)).Children(func() {
						design.Button(locales.ChatAddSelection(), design.ButtonOptions{Tone: design.ButtonPrimary}, p).
							OnClick(func() { props.OnInsertSelection(selectedFields) })
					})
				} else if curDoc.Root == nil {
					design.Text("…", design.RoleMuted, p)
				}
			})
		})
	})
}

func renderMetricRow(p design.Palette, sess *Session, joinedIDs string, width float32) {
	ids := strings.Split(joinedIDs, ",")
	cell := (width - 8*float32(len(ids)-1)) / float32(len(ids))
	myui.Dynamic(func() {
		if sess.rev != nil {
			_ = sess.rev.Get()
		}
		myui.Row().Style(style.Gap(8)).Children(func() {
			for _, id := range ids {
				m, ok := sess.resolveNodeByID(id)
				if !ok {
					continue
				}
				myui.Column().Style(style.Width(cell), style.Gap(3)).Children(func() {
					design.Text(m.Kind.Label, design.RoleCaption, p, style.TextColor(p.Muted))
					design.Text(m.Kind.ValueText, design.RoleMetric, p)
				})
			}
		})
	})
}

func renderNode(
	p design.Palette,
	sess *Session,
	node kit.ResolvedNode,
	trackDoc func(),
	updater func(key string, val kit.StateValue),
	width float32,
) {
	k := node.Kind
	nodeID := node.ID
	switch k.Kind {
	case kit.KindGrid:
		gap := float32(12)
		cols := min(max(1, int(k.Columns)), max(1, int((width+gap)/(180+gap))))
		colW := (width - gap*float32(cols-1)) / float32(cols)
		myui.Row().Style(style.Gap(gap), style.Wrap(true)).Children(func() {
			myui.For(
				func() []string {
					trackDoc()
					if docNode, ok := sess.runtime.Doc().Node(nodeID); ok {
						return docNode.Kind.Children
					}
					return nil
				},
				func(childID string) string { return childID },
				func(childID string) {
					if ch, ok := sess.resolveNodeByID(childID); ok {
						myui.Column().Style(style.Width(colW)).Children(func() {
							renderNode(p, sess, ch, trackDoc, updater, colW)
						})
					}
				},
			)
		})

	case kit.KindTabs:
		bindKey := k.Bind
		activeTabID := func() string {
			trackDoc()
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			cur := k
			if live, ok := sess.resolveNodeByID(nodeID); ok {
				cur = live.Kind
			}
			for _, tab := range cur.Tabs {
				if tab.Active || tab.ID == cur.ActiveTab {
					return tab.ID
				}
			}
			if len(cur.Tabs) > 0 {
				return cur.Tabs[0].ID
			}
			return ""
		}
		myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
			// Tab bar pills react to newly streamed tabs and active selection without
			// tearing down controls mounted inside the active tab body.
			myui.Dynamic(func() {
				selID := activeTabID()
				cur := k
				if live, ok := sess.resolveNodeByID(nodeID); ok {
					cur = live.Kind
				}
				if len(cur.Tabs) == 0 {
					return
				}
				items := make([]design.TabItem, len(cur.Tabs))
				activeIdx := 0
				for i, tab := range cur.Tabs {
					items[i] = design.TabItem{ID: tab.ID, Label: tab.Label}
					if tab.ID == selID {
						activeIdx = i
					}
				}
				sel := myui.NewSignal(activeIdx)
				myui.Column().Style(style.Gap(8)).Children(func() {
					design.Tabs(sel, items, design.TabVariantPill, p).OnChange(func() {
						if idx := sel.Peek(); idx >= 0 && idx < len(items) {
							updater(bindKey, kit.TextValue(items[idx].ID))
						}
					})
					design.Divider(p)
				})
			})
			myui.DynamicOn(activeTabID, func(selectedID string) {
				if selectedID == "" {
					return
				}
				myui.Column().Style(style.Gap(8)).Children(func() {
					myui.For(
						func() []string {
							trackDoc()
							if docNode, ok := sess.runtime.Doc().Node(nodeID); ok {
								for _, tab := range docNode.Kind.Tabs {
									if tab.ID == selectedID {
										return tab.Children
									}
								}
							}
							return nil
						},
						func(childID string) string { return childID },
						func(childID string) {
							if ch, ok := sess.resolveNodeByID(childID); ok {
								renderNode(p, sess, ch, trackDoc, updater, width)
							}
						},
					)
				})
			})
		})

	case kit.KindMetric:
		myui.Dynamic(func() {
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			cur := k
			if live, ok := sess.resolveNodeByID(nodeID); ok {
				cur = live.Kind
			}
			design.MetricCard(design.MetricCardOptions{
				Label: cur.Label,
				Value: cur.ValueText,
			}, p)
		})

	case kit.KindProgress:
		myui.Dynamic(func() {
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			cur := k
			if live, ok := sess.resolveNodeByID(nodeID); ok {
				cur = live.Kind
			}
			design.ProgressCard(cur.Label, cur.Ratio, p)
		})

	case kit.KindTable:
		myui.Dynamic(func() {
			trackDoc()
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			cur := k
			if live, ok := sess.resolveNodeByID(nodeID); ok {
				cur = live.Kind
			}
			if len(cur.TableColumns) == 0 {
				return
			}
			cols := make([]design.TableColumn, len(cur.TableColumns))
			for i, c := range cur.TableColumns {
				cols[i] = design.TableColumn{Label: c.Label, Align: style.Start}
			}
			rows := make([][]string, len(cur.TableRows))
			for i, r := range cur.TableRows {
				rows[i] = r.Cells
			}
			design.DataTable(cols, rows, p)
		})

	case kit.KindSlider:
		step := k.Step
		if step <= 0 || math.IsInf(step, 0) || math.IsNaN(step) {
			step = 1
		}
		lo, hi := k.Min, k.Max
		unit := k.Unit
		bindKey := k.Bind
		sig := sess.numberSignal(bindKey, k.NumValue)

		// StepSlider stays mounted across state updates and sibling stream appends so
		// dragging and arrow-key stepping never lose pointer capture or keyboard focus.
		myui.Column().Style(style.Gap(4)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(k.Label, design.RoleBody, p, style.FontSize(12.5))
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					design.PillButton("-", p.Page, p.Line, p.Muted, func() {
						next := snapClamped(sig.Peek()-step, lo, hi, step)
						updater(bindKey, kit.MustNumberValue(next))
					})
					myui.Text(func() string {
						v := sig.Get()
						display := design.FormatCleanNumber(v)
						if unit != "" {
							display += " " + unit
						}
						return display
					}).Style(append(design.TextAttrs(design.RoleMuted, p), style.NoWrap(true))...)
					design.PillButton("+", p.Page, p.Line, p.Muted, func() {
						next := snapClamped(sig.Peek()+step, lo, hi, step)
						updater(bindKey, kit.MustNumberValue(next))
					})
				})
			})
			myui.StepSlider(sig, lo, hi, step).Label(k.Label).OnChange(func() {
				updater(bindKey, kit.MustNumberValue(sig.Peek()))
			})
		})

	case kit.KindSwitch:
		bindKey := k.Bind
		sig := sess.boolSignal(bindKey, k.Checked)
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			design.Switch(sig, k.Label, p).OnChange(func() {
				updater(bindKey, kit.BoolValue(sig.Peek()))
			})
			if k.Label != "" {
				design.Text(k.Label, design.RoleBody, p)
			}
		})

	case kit.KindSelect:
		bindKey := k.Bind
		myui.Dynamic(func() {
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			cur := k
			if live, ok := sess.resolveNodeByID(nodeID); ok {
				cur = live.Kind
			}
			choices := make([]design.PillChoice, len(cur.Options))
			for i, o := range cur.Options {
				choices[i] = design.PillChoice{ID: o.Value, Label: o.Label}
			}
			design.PillSelect(cur.Label, choices, cur.Selected, func(val string) {
				updater(bindKey, kit.TextValue(val))
			}, p)
		})

	case kit.KindChartChoice:
		myui.Dynamic(func() {
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			cur := k
			if live, ok := sess.resolveNodeByID(nodeID); ok {
				cur = live.Kind
			}
			if cur.Chart != nil {
				renderChartChoice(p, *cur.Chart, updater)
			}
		})

	case kit.KindDiff:
		if k.Diff != nil {
			renderDiffChoice(p, sess, *k.Diff, updater)
		}
	}
}

func snapClamped(candidate, lo, hi, step float64) float64 {
	clamped := clampFloat64(candidate, lo, hi)
	if step <= 0 || math.IsInf(step, 0) || math.IsNaN(step) {
		return clamped
	}
	steps := math.Round((clamped - lo) / step)
	snapped := clampFloat64(lo+steps*step, lo, hi)
	return math.Round(snapped*1e6) / 1e6
}

func clampFloat64(v, lo, hi float64) float64 {
	if math.IsNaN(v) || v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
