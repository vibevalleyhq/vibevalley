//! Native `VvWidget` component compiling QuickJS `vv.ui` trees into `nsh_core` / `nsh_base` elements.

use std::collections::BTreeMap;
use std::rc::Rc;

use nsh_base::{SliderValue, slider, switch};
use nsh_core::element::{ImageSrc, input};
use nsh_core::prelude::*;
use serde_json::{Value, json};
use vibevalley_core::i18n::t;

use crate::markdown_base::{VvMarkdownSize, vv_base_markdown};
use crate::widget::sandbox::{WidgetLimits, compile_canvas2d_svg, eval_widget_render, eval_widget_with_event, format_num, slug_id};
use crate::widget::sdk::{
    WidgetAlign, WidgetFault, WidgetFaultKind, WidgetNode, WidgetTabItem, WidgetTableColumn, WidgetTextAlign, WidgetTone, build_widget_context,
    serialize_ops_json, state_map_to_json,
};
use crate::widget::{VvWidgetActionEvent, VvWidgetActionPayload, VvWidgetEvent, VvWidgetProps, VvWidgetStateEvent};
use v_component::chart::vv_chart;
use v_component::diagram::vv_diagram;
use v_component::highlight::highlight_code_arc;
use v_component::icon::vv_icon;
use v_component::theme::{AdaptiveUi, CODE_FONT_MONO, DIAGRAM_FONT_SANS, shiki_rgba_to_hsla};

type EventDispatcher = Rc<dyn Fn(&str, Option<Value>)>;

/// Sandboxed QuickJS interactive widget component rendering `vv.ui` natively without `WKWebView`.
///
/// Executes each evaluation in a fresh QuickJS `Runtime` + `Context` bounded to 16 MiB memory,
/// 256 KiB stack, and a 25 ms interrupt watchdog (500 ms in `taskMode`), rendering a warm
/// Papertrails fault boundary card on timeout, OOM, syntax, or runtime errors.
#[component]
pub fn VvWidget(props: VvWidgetProps, cx: Scope<VvWidgetEvent>) -> impl IntoElement {
    let initial_ext = props.state.get_untracked();
    let local_state: Signal<BTreeMap<String, Value>> = signal(initial_ext.as_ref().map(|s| s.0.clone()).unwrap_or_default());
    let (last_ext, last_src) = (signal(initial_ext), signal(props.source.get_untracked()));
    let (active_fault, local_tab): (Signal<Option<WidgetFault>>, Signal<Option<String>>) = (signal(None), signal(None));

    effect(move || {
        let ext = props.state.get();
        if ext != last_ext.get_untracked() {
            last_ext.set(ext.clone());
            local_state.set(ext.map(|s| s.0).unwrap_or_default());
            active_fault.set(None);
        }
    });
    effect(move || {
        let src = props.source.get();
        if src != last_src.get_untracked() {
            last_src.set(src);
            active_fault.set(None);
        }
    });

    view().test_id("vv-widget").flex_col().my(px(4.0)).max_w(relative(1.0)).child(dynamic(move || {
        let (source, widget_props, context_json) = (props.source.get(), props.props.get(), props.context_json.get());
        let limits = if props.task_mode.get() {
            WidgetLimits::for_task_mode()
        } else {
            WidgetLimits::default()
        };
        let state_snapshot = local_state.get();

        if let Some(fault) = active_fault.get() {
            return render_fault_boundary(&fault, &props, &state_snapshot, local_state, active_fault, cx);
        }
        let ctx_info = build_widget_context(widget_props.as_ref(), context_json.as_deref(), dark(), false);
        match eval_widget_render(source.as_str(), &state_snapshot, &ctx_info, limits) {
            Ok(outcome) => {
                let dispatcher: EventDispatcher = Rc::new(move |handler_id: &str, event_val: Option<Value>| {
                    let cur_state = local_state.get_untracked();
                    let cur_ctx = build_widget_context(
                        props.props.get_untracked().as_ref(),
                        props.context_json.get_untracked().as_deref(),
                        dark(),
                        false,
                    );
                    match eval_widget_with_event(props.source.get_untracked().as_str(), &cur_state, &cur_ctx, handler_id, event_val, limits) {
                        Ok(next) => {
                            active_fault.set(None);
                            let changed = !next.state_ops.is_empty() || next.state != cur_state;
                            let snap = SharedString::from(state_map_to_json(&next.state).to_string());
                            if changed {
                                local_state.set(next.state.clone());
                                cx.emit(VvWidgetEvent::StateChange(VvWidgetStateEvent {
                                    widget_id: props.widget_id.get_untracked(),
                                    state_json: snap.clone(),
                                    patch_json: SharedString::from(serialize_ops_json(&next.state_ops)),
                                }));
                            }
                            for act in next.actions {
                                if act.action == "resetState" && !changed {
                                    local_state.set(BTreeMap::new());
                                }
                                cx.emit(VvWidgetEvent::Action(VvWidgetActionEvent {
                                    action: SharedString::from(act.action),
                                    payload: VvWidgetActionPayload::from_json_value(&act.payload),
                                    state_json: snap.clone(),
                                }));
                            }
                        }
                        Err(fault) => active_fault.set(Some(fault)),
                    }
                });
                // No frame of its own: the host block draws the one frame, so the widget's cards are the only boxes inside.
                let mut box_el = vstack(8.0).test_id("widget-surface").max_w(relative(1.0));
                if let Some(h) = props.height.get().filter(|&v| v > 0) {
                    box_el = box_el.min_h(px(h as f32));
                }
                box_el.child(render_widget_node(&outcome.tree, &dispatcher, local_tab)).into_element()
            }
            Err(fault) => render_fault_boundary(&fault, &props, &state_snapshot, local_state, active_fault, cx),
        }
    }))
}

fn render_fault_boundary(
    fault: &WidgetFault,
    props: &VvWidgetProps,
    state: &BTreeMap<String, Value>,
    local_state: Signal<BTreeMap<String, Value>>,
    active_fault: Signal<Option<WidgetFault>>,
    cx: Scope<VvWidgetEvent>,
) -> AnyElement {
    let title = props.title.get();
    let headline = title.as_deref().filter(|s| !s.trim().is_empty()).unwrap_or("Widget");
    let detail_msg = match fault.kind {
        WidgetFaultKind::Timeout => t("web.note.widget.timeoutError", &[]),
        WidgetFaultKind::OutOfMemory => t("web.note.widget.oomError", &[]),
        WidgetFaultKind::EmptySource => t("web.note.widget.emptySource", &[]),
        _ => fault.message.clone(),
    };
    let (reset_wid, fix_state_json) = (props.widget_id.get(), SharedString::from(state_map_to_json(state).to_string()));
    let fix_payload = VvWidgetActionPayload::from_json_value(&json!({
        "kind": fault.kind,
        "message": fault.message,
        "line": fault.line,
        "column": fault.column,
        "source": props.source.get().as_str(),
    }));
    let header_title = format!("{} · {headline}", t("web.note.widget.faultTitle", &[]));

    let (reset_lbl, fix_lbl) = (t("web.note.widget.resetState", &[]), t("web.note.widget.askAgentFix", &[]));
    let act = |a: &'static str, p: VvWidgetActionPayload, s: SharedString| {
        VvWidgetEvent::Action(VvWidgetActionEvent {
            action: SharedString::from(a),
            payload: p,
            state_json: s,
        })
    };
    let reset_btn = pill_btn(
        Some("widget-reset-state"),
        &reset_lbl,
        (AdaptiveUi::PAGE, AdaptiveUi::LINE, AdaptiveUi::INK),
        4.0,
    )
    .on_press(move |_: &PressEvent| {
        local_state.set(BTreeMap::new());
        active_fault.set(None);
        let empty = SharedString::from("{}");
        cx.emit(VvWidgetEvent::StateChange(VvWidgetStateEvent {
            widget_id: reset_wid.clone(),
            state_json: empty.clone(),
            patch_json: SharedString::from("[]"),
        }));
        cx.emit(act("resetState", VvWidgetActionPayload::default(), empty));
    });
    let fix_btn = pill_btn(
        Some("widget-ask-agent-fix"),
        &fix_lbl,
        (AdaptiveUi::OK_SOFT, AdaptiveUi::ACCENT, AdaptiveUi::OK_INK),
        4.0,
    )
    .on_press(move |_: &PressEvent| cx.emit(act("askAgentFix", fix_payload.clone(), fix_state_json.clone())));

    let badge = bordered(view().px(px(8.0)).py(px(2.0)), AdaptiveUi::BERRY, AdaptiveUi::PAGE, 999.0)
        .child(txt(fault.kind.badge_label(), 10.5, AdaptiveUi::BERRY).font_family(CODE_FONT_MONO));
    let title_row = hstack(6.0)
        .child(vv_icon().name("warn").size(14.0))
        .child(txt(&header_title, 12.5, AdaptiveUi::BERRY).font_weight(FontWeight::SEMIBOLD));
    frame_box(AdaptiveUi::BERRY, AdaptiveUi::BAD_SOFT, 8.0, 12.0)
        .test_id("widget-fault")
        .child(hstack(8.0).justify_between().child(title_row).child(badge))
        .child(txt(&detail_msg, 12.0, AdaptiveUi::INK).test_id("widget-fault-message"))
        .when_some(fault.location_hint(), |el, loc| {
            el.child(txt(&format!("{loc} — {}", fault.message), 11.0, AdaptiveUi::MUTED).font_family(CODE_FONT_MONO))
        })
        .child(view().flex_row().flex_wrap().gap(px(8.0)).child(reset_btn).child(fix_btn))
        .into_element()
}

fn fold_children(el: View, children: &[WidgetNode], dispatch: &EventDispatcher, local_tab: Signal<Option<String>>) -> View {
    children.iter().fold(el, |v, c| v.child(render_widget_node(c, dispatch, local_tab)))
}

fn render_widget_node(node: &WidgetNode, dispatch: &EventDispatcher, local_tab: Signal<Option<String>>) -> AnyElement {
    match node {
        WidgetNode::Row { gap, align, wrap, children } => {
            let el = apply_align(view().flex_row().gap(px((*gap).max(0.0))).min_w(px(0.0)), *align);
            fold_children(if *wrap { el.flex_wrap() } else { el }, children, dispatch, local_tab).into_element()
        }
        WidgetNode::Col { gap, align, children } => {
            fold_children(apply_align(vstack((*gap).max(0.0)).min_w(px(0.0)), *align), children, dispatch, local_tab).into_element()
        }
        WidgetNode::Grid { columns, gap, children } => render_grid(usize::from((*columns).max(1)), (*gap).max(0.0), children, dispatch, local_tab),
        WidgetNode::Card { title, subtitle, children } => {
            let card = frame_box(AdaptiveUi::LINE, AdaptiveUi::SIDE, 8.0, 12.0)
                .test_id("widget-card")
                .min_w(px(0.0))
                .when(title.is_some() || subtitle.is_some(), |c| {
                    c.child(
                        vstack(2.0)
                            .when_some(title.as_deref(), |h, s| {
                                h.child(txt(s, 13.5, AdaptiveUi::INK).font_weight(FontWeight::SEMIBOLD))
                            })
                            .when_some(subtitle.as_deref(), |h, s| h.child(txt(s, 11.5, AdaptiveUi::MUTED))),
                    )
                });
            fold_children(card, children, dispatch, local_tab).into_element()
        }
        WidgetNode::Tabs { active, tabs } => render_tabs(active.as_deref(), tabs, dispatch, local_tab),
        WidgetNode::Button {
            label,
            tone,
            disabled,
            on_press,
        } => {
            let (disp, handler, dis) = (Rc::clone(dispatch), on_press.clone(), *disabled);
            pill_btn(Some(&format!("widget-btn-{}", slug_id(label))), label, button_colors(*tone), 5.0)
                .opacity(if dis { 0.5 } else { 1.0 })
                .on_press(move |_: &PressEvent| {
                    if !dis && let Some(hid) = &handler {
                        disp(hid, None);
                    }
                })
                .into_element()
        }
        WidgetNode::Slider {
            label,
            value,
            min,
            max,
            step,
            unit,
            on_change,
        } => {
            let step_val = if *step > 0.0 && step.is_finite() { *step } else { 1.0 };
            let readout = unit
                .as_deref()
                .filter(|u| !u.is_empty())
                .map_or_else(|| format_num(*value), |u| format!("{} {u}", format_num(*value)));
            let (handler, disp) = (on_change.clone(), Rc::clone(dispatch));
            let sl = slider()
                .value(SliderValue::Single(*value))
                .min(*min)
                .max(*max)
                .step(step_val)
                .accessibility_label(Some(SharedString::from(label.clone())))
                .track_style(|s| s.h(px(20.0)).w_full().flex_row().items_center())
                .indicator_style(|s| pill_shape(s.w_full(), 5.0, AdaptiveUi::LINE))
                .range_style(|s| s.h_full().rounded(px(999.0)).bg(AdaptiveUi::ACCENT))
                .thumb_style(|s| bordered(pill_shape(s.w(px(14.0)), 14.0, AdaptiveUi::PAGE), AdaptiveUi::ACCENT, AdaptiveUi::PAGE, 999.0).border(px(2.0)))
                .on_change(move |next: &SliderValue| {
                    if let Some(hid) = &handler {
                        disp(hid, Some(json!(next.start())));
                    }
                });
            vstack(4.0)
                .child(
                    hstack(8.0)
                        .justify_between()
                        .child(txt(label, 12.0, AdaptiveUi::INK))
                        .child(txt(&readout, 11.5, AdaptiveUi::MUTED).font_family(CODE_FONT_MONO)),
                )
                .child(sl)
                .into_element()
        }
        WidgetNode::Switch { label, checked, on_change } => render_switch(label, *checked, on_change.as_deref(), dispatch),
        WidgetNode::Select {
            label,
            selected,
            options,
            on_change,
        } => {
            let pills = options.iter().fold(view().flex_row().flex_wrap().gap(px(6.0)), |row, opt| {
                let (val, handler, disp) = (opt.value.clone(), on_change.clone(), Rc::clone(dispatch));
                row.child(choice_pill(None, &opt.label, opt.value == *selected).on_press(move |_: &PressEvent| emit_str(handler.as_deref(), &val, &disp)))
            });
            vstack(6.0).child(txt(label, 12.0, AdaptiveUi::MUTED)).child(pills).into_element()
        }
        WidgetNode::Input {
            label,
            value,
            placeholder,
            on_change,
            on_submit,
        } => {
            let (ch_h, ch_d, sub_h, sub_d) = (on_change.clone(), Rc::clone(dispatch), on_submit.clone(), Rc::clone(dispatch));
            let mut inp = bordered(
                input().value(value.clone()).placeholder(placeholder.clone().unwrap_or_default()).w_full(),
                AdaptiveUi::LINE,
                AdaptiveUi::PAGE,
                6.0,
            )
            .px(px(8.0))
            .py(px(5.0))
            .text_size(px(12.5))
            .text_color(AdaptiveUi::INK)
            .on_change(move |v: &str| emit_str(ch_h.as_deref(), v, &ch_d))
            .on_submit(move |v: &str| emit_str(sub_h.as_deref(), v, &sub_d));
            if let Some(lbl) = label {
                inp = inp.label(SharedString::from(lbl.clone()));
            }
            vstack(4.0)
                .when_some(label.as_ref(), |v, lbl| v.child(txt(lbl, 12.0, AdaptiveUi::MUTED)))
                .child(inp)
                .into_element()
        }
        WidgetNode::Table { columns, rows } => render_table(columns, rows),
        WidgetNode::Canvas2D {
            width,
            height,
            commands,
            markup,
        } => {
            let svg = markup
                .clone()
                .unwrap_or_else(|| compile_canvas2d_svg(*width, *height, commands, DIAGRAM_FONT_SANS));
            render_svg_image(&svg, Some(*width), Some(*height))
        }
        WidgetNode::Svg { markup, width, height } => render_svg_image(markup, *width, *height),
        WidgetNode::Markdown { text: md } => view()
            .min_w(px(0.0))
            .child(vv_base_markdown().text(md.clone()).size(VvMarkdownSize::Sm))
            .into_element(),
        WidgetNode::Chart { spec, title } => vv_chart().spec(spec.to_string()).title(title.clone().map(SharedString::from)).into_element(),
        WidgetNode::Diagram { source, max_width } => vv_diagram().source(source.clone()).max_width(*max_width).into_element(),
        WidgetNode::Code { code, language } => render_widget_code(code, language.as_deref()),
        WidgetNode::Metric { label, value, delta, tone } => frame_box(AdaptiveUi::LINE, AdaptiveUi::SIDE, 6.0, 10.0)
            .test_id("widget-metric")
            .gap(px(4.0))
            .min_w(px(0.0))
            .child(txt(label, 11.5, AdaptiveUi::MUTED))
            .child(txt(value, 18.0, tone_color(*tone)).font_weight(FontWeight::SEMIBOLD))
            .when_some(delta.as_deref().filter(|s| !s.is_empty()), |v, d| v.child(txt(d, 11.0, AdaptiveUi::ACCENT)))
            .into_element(),
        WidgetNode::Badge { label, tone } => {
            let (bg, _, fg) = button_colors(*tone);
            hstack(0.0)
                .rounded(px(999.0))
                .bg(bg)
                .px(px(8.0))
                .py(px(2.0))
                .child(txt(label, 11.0, fg).font_weight(FontWeight::MEDIUM))
                .into_element()
        }
        WidgetNode::Text { value, tone, size, mono } => {
            let el = txt(value, size.pt(), tone_color(*tone));
            if *mono {
                el.font_family(CODE_FONT_MONO).into_element()
            } else {
                el.into_element()
            }
        }
        WidgetNode::Divider { label } => {
            let mut row = hstack(8.0).my(px(4.0)).child(view().flex_1().h(px(1.0)).bg(AdaptiveUi::LINE));
            if let Some(lbl) = label.as_deref().filter(|s| !s.is_empty()) {
                row = row
                    .child(txt(lbl, 11.0, AdaptiveUi::FAINT))
                    .child(view().flex_1().h(px(1.0)).bg(AdaptiveUi::LINE));
            }
            row.into_element()
        }
        WidgetNode::Progress { value, label } => {
            let clamped = value.clamp(0.0, 1.0) as f32;
            let head = hstack(8.0)
                .justify_between()
                .child(txt(label.as_deref().unwrap_or_default(), 11.5, AdaptiveUi::MUTED))
                .child(txt(&format!("{}%", (clamped * 100.0).round() as u32), 11.5, AdaptiveUi::INK).font_weight(FontWeight::MEDIUM));
            let bar = view()
                .h(px(6.0))
                .w_full()
                .rounded(px(999.0))
                .bg(AdaptiveUi::LINE)
                .overflow_hidden()
                .child(view().h_full().w(relative(clamped)).rounded(px(999.0)).bg(AdaptiveUi::ACCENT));
            frame_box(AdaptiveUi::LINE, AdaptiveUi::SIDE, 6.0, 10.0)
                .gap(px(6.0))
                .child(head)
                .child(bar)
                .into_element()
        }
    }
}

fn txt(s: &str, size: f32, color: AdaptiveColor) -> Text {
    text(s.to_owned()).text_size(px(size)).text_color(color)
}
fn hstack(gap: f32) -> View {
    view().flex_row().items_center().gap(px(gap))
}
fn vstack(gap: f32) -> View {
    view().flex_col().gap(px(gap))
}
fn bordered<E: Styled>(el: E, border: AdaptiveColor, bg: AdaptiveColor, r: f32) -> E {
    el.rounded(px(r)).border(px(1.0)).border_color(border).bg(bg)
}
fn frame_box(border: AdaptiveColor, bg: AdaptiveColor, r: f32, pad: f32) -> View {
    bordered(vstack(8.0), border, bg, r).p(px(pad))
}
fn pill_shape<E: Styled>(el: E, h: f32, bg: AdaptiveColor) -> E {
    el.h(px(h)).rounded(px(999.0)).bg(bg)
}

fn pill_btn(id: Option<&str>, label: &str, colors: (AdaptiveColor, AdaptiveColor, AdaptiveColor), pad_y: f32) -> View {
    let (bg, border, fg) = colors;
    let el = bordered(view().role(AccessibilityRole::Button), border, bg, 6.0)
        .px(px(10.0))
        .py(px(pad_y))
        .cursor_pointer()
        .child(txt(label, 12.0, fg).font_weight(FontWeight::MEDIUM));
    if let Some(tid) = id { el.test_id(tid) } else { el }
}

fn choice_pill(id: Option<&str>, label: &str, active: bool) -> View {
    let c = if active {
        (AdaptiveUi::SELECTED, AdaptiveUi::ACCENT, AdaptiveUi::INK)
    } else {
        (AdaptiveUi::PAGE, AdaptiveUi::LINE, AdaptiveUi::MUTED)
    };
    pill_btn(id, label, c, 4.0)
}

fn emit_str(hid: Option<&str>, val: &str, disp: &EventDispatcher) {
    if let Some(h) = hid {
        disp(h, Some(Value::String(val.to_owned())));
    }
}

fn render_tabs(active: Option<&str>, tabs: &[WidgetTabItem], dispatch: &EventDispatcher, local_tab: Signal<Option<String>>) -> AnyElement {
    let local = local_tab.get();
    let active_id = active.or(local.as_deref()).or_else(|| tabs.first().map(|t| t.id.as_str()));
    let mut bar = view()
        .flex_row()
        .flex_wrap()
        .gap(px(4.0))
        .border_b(px(1.0))
        .border_color(AdaptiveUi::LINE)
        .pb(px(6.0));
    for tab in tabs {
        let (is_active, tid, handler, disp) = (active_id == Some(tab.id.as_str()), tab.id.clone(), tab.on_select.clone(), Rc::clone(dispatch));
        bar = bar.child(
            choice_pill(Some(&format!("widget-tab-{}", tab.id)), &tab.label, is_active)
                .role(AccessibilityRole::Tab)
                .on_press(move |_: &PressEvent| {
                    local_tab.set(Some(tid.clone()));
                    emit_str(handler.as_deref(), &tid, &disp);
                }),
        );
    }
    let cur = tabs.iter().find(|t| active_id == Some(t.id.as_str())).or_else(|| tabs.first());
    let panel = fold_children(vstack(8.0).min_w(px(0.0)), cur.map_or(&[], |c| &c.children), dispatch, local_tab);
    vstack(8.0).child(bar).child(panel).into_element()
}

fn render_switch(label: &str, checked: bool, on_change: Option<&str>, dispatch: &EventDispatcher) -> AnyElement {
    let (handler, disp) = (on_change.map(str::to_owned), Rc::clone(dispatch));
    let (bg, ml) = if checked { (AdaptiveUi::ACCENT, 14.0) } else { (AdaptiveUi::LINE, 0.0) };
    let sw = switch()
        .checked(checked)
        .accessibility_label(Some(SharedString::from(label.to_owned())))
        .track_style(move |s| pill_shape(s.w(px(32.0)).p(px(2.0)).flex_row().items_center(), 18.0, bg))
        .thumb_style(move |s| pill_shape(s.w(px(14.0)), 14.0, AdaptiveUi::PAGE).ml(px(ml)))
        .on_change(move |next: &bool| {
            if let Some(hid) = &handler {
                disp(hid, Some(Value::Bool(*next)));
            }
        });
    hstack(8.0).cursor_pointer().child(sw).child(txt(label, 12.5, AdaptiveUi::INK)).into_element()
}

fn render_grid(cols: usize, gap: f32, children: &[WidgetNode], dispatch: &EventDispatcher, local_tab: Signal<Option<String>>) -> AnyElement {
    children
        .chunks(cols)
        .fold(view().flex_col().gap(px(gap)).min_w(px(0.0)), |grid, chunk| {
            let row = (0..cols).fold(view().flex_row().gap(px(gap)).min_w(px(0.0)), |r, i| {
                let cell = view().flex_1().min_w(px(0.0));
                r.child(match chunk.get(i) {
                    Some(c) => cell.child(render_widget_node(c, dispatch, local_tab)),
                    None => cell,
                })
            });
            grid.child(row)
        })
        .into_element()
}

fn render_table(columns: &[WidgetTableColumn], rows: &[Vec<String>]) -> AnyElement {
    let cell_el = |align: WidgetTextAlign, content: Text| -> View {
        let el = view().flex_1().min_w(px(0.0)).flex_row().px(px(8.0)).py(px(5.0)).child(content);
        match align {
            WidgetTextAlign::Left => el.justify_start(),
            WidgetTextAlign::Center => el.justify_center(),
            WidgetTextAlign::Right => el.justify_end(),
        }
    };
    let mut table = bordered(view().flex_col(), AdaptiveUi::LINE, AdaptiveUi::PAGE, 6.0)
        .overflow_hidden()
        .min_w(px(0.0));
    let head = columns.iter().fold(
        view().flex_row().bg(AdaptiveUi::SIDE).border_b(px(1.0)).border_color(AdaptiveUi::LINE),
        |h, col| h.child(cell_el(col.align, txt(&col.label, 11.5, AdaptiveUi::INK).font_weight(FontWeight::SEMIBOLD))),
    );
    table = rows.iter().enumerate().fold(table.child(head), |t, (r_idx, row)| {
        let mut tr = view().flex_row().bg(if r_idx % 2 == 1 { AdaptiveUi::HOVER } else { AdaptiveUi::PAGE });
        if r_idx + 1 < rows.len() {
            tr = tr.border_b(px(1.0)).border_color(AdaptiveUi::LINE);
        }
        let tr = row.iter().enumerate().fold(tr, |r, (i, c)| {
            r.child(cell_el(columns.get(i).map(|x| x.align).unwrap_or_default(), txt(c, 12.0, AdaptiveUi::INK)))
        });
        t.child(tr)
    });
    table.into_element()
}

fn render_widget_code(code: &str, language: Option<&str>) -> AnyElement {
    let highlighted = highlight_code_arc(code, language, dark());
    let mut box_el = frame_box(AdaptiveUi::LINE, AdaptiveUi::CODE_SURFACE, 6.0, 10.0).gap(px(4.0));
    if let Some(lang) = language.filter(|l| !l.trim().is_empty()) {
        box_el = box_el.child(txt(lang, 10.5, AdaptiveUi::MUTED).font_family(CODE_FONT_MONO));
    }
    let mut rich = text("")
        .font_family(CODE_FONT_MONO)
        .text_size(px(12.0))
        .line_height(px(18.0))
        .text_color(AdaptiveUi::INK);
    for (idx, line) in highlighted.lines.iter().enumerate() {
        let mut cursor = 0usize;
        for span in line.spans.iter().filter(|s| s.range.start < s.range.end && s.range.end <= line.text.len()) {
            if span.range.start < cursor {
                continue;
            }
            if span.range.start > cursor {
                rich = rich.child(text(line.text[cursor..span.range.start].to_owned()));
            }
            let mut seg = text(line.text[span.range.clone()].to_owned());
            if let Some(fg) = span.fg {
                seg = seg.text_color(shiki_rgba_to_hsla(fg));
            }
            rich = rich.child(seg);
            cursor = span.range.end;
        }
        if cursor < line.text.len() {
            rich = rich.child(text(line.text[cursor..].to_owned()));
        }
        if idx + 1 < highlighted.lines.len() {
            rich = rich.child(text("\n"));
        }
    }
    box_el.child(rich).into_element()
}

fn render_svg_image(svg: &str, width: Option<f32>, height: Option<f32>) -> AnyElement {
    let dim = |v: Option<f32>, d: f32| v.filter(|x| x.is_finite() && *x > 1.0).unwrap_or(d);
    let (w, h) = (dim(width, 320.0), dim(height, 140.0));
    image(ImageSrc::svg_markup(svg).size(Size::new(px(w), px(h))))
        .test_id("widget-svg")
        .role(AccessibilityRole::Image)
        .w(relative(1.0))
        .max_w(px(w))
        .aspect_ratio(w / h)
        .object_fit(ResizeMode::Contain)
        .into_element()
}

fn apply_align<E: Styled>(el: E, align: WidgetAlign) -> E {
    match align {
        WidgetAlign::Start => el.items_start(),
        WidgetAlign::Center => el.items_center(),
        WidgetAlign::End => el.items_end(),
        WidgetAlign::Stretch => el.items_stretch(),
    }
}
const fn tone_color(tone: WidgetTone) -> AdaptiveColor {
    match tone {
        WidgetTone::Default => AdaptiveUi::INK,
        WidgetTone::Muted => AdaptiveUi::MUTED,
        WidgetTone::Accent => AdaptiveUi::ACCENT,
        WidgetTone::Positive => AdaptiveUi::OK_INK,
        WidgetTone::Warning => AdaptiveUi::WARN_INK,
        WidgetTone::Danger => AdaptiveUi::BERRY,
    }
}
const fn button_colors(tone: WidgetTone) -> (AdaptiveColor, AdaptiveColor, AdaptiveColor) {
    match tone {
        WidgetTone::Default => (AdaptiveUi::PAGE, AdaptiveUi::LINE, AdaptiveUi::INK),
        WidgetTone::Muted => (AdaptiveUi::SIDE, AdaptiveUi::LINE, AdaptiveUi::MUTED),
        WidgetTone::Accent | WidgetTone::Positive => (AdaptiveUi::OK_SOFT, AdaptiveUi::ACCENT, AdaptiveUi::OK_INK),
        WidgetTone::Warning => (AdaptiveUi::SIDE, AdaptiveUi::WHEAT, AdaptiveUi::WARN_INK),
        WidgetTone::Danger => (AdaptiveUi::BAD_SOFT, AdaptiveUi::BERRY, AdaptiveUi::BERRY),
    }
}
