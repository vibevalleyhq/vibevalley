use std::collections::HashSet;

use gpui::{
    App, KeyUpEvent, Keystroke, Modifiers, MouseButton, MouseDownEvent, MouseMoveEvent, MouseUpEvent, PlatformInput, ScrollDelta, ScrollEvent, ScrollSource,
    TouchPhase, Window, point, px,
};
use vibevalley_protocol::{VdpDispatchKeyParams, VdpDispatchMouseParams, VdpError, VdpInputResult, VdpMouseButton, VdpMouseEventKind, VdpTypeTextParams};

fn dispatch_single_key(key: Keystroke, window: &mut Window, cx: &mut App) -> bool {
    window.draw(cx).clear(cx);
    let handled = window.dispatch_keystroke(key.clone(), cx);
    window.dispatch_event(PlatformInput::KeyUp(KeyUpEvent { keystroke: key }), cx);
    handled
}

/// Parses a GPUI keystroke while interning unique specs so repeated VDP calls do not leak memory.
fn parse_keystroke(token: &str) -> Result<Keystroke, VdpError> {
    static INTERNED: std::sync::OnceLock<v_core::sync::Mutex<HashSet<&'static str>>> = std::sync::OnceLock::new();
    let table = INTERNED.get_or_init(|| v_core::sync::Mutex::new(HashSet::new()));
    let static_str: &'static str = {
        let mut guard = table.lock();
        if let Some(&existing) = guard.get(token) {
            existing
        } else {
            let leaked: &'static str = Box::leak(token.to_string().into_boxed_str());
            guard.insert(leaked);
            leaked
        }
    };
    Keystroke::parse(static_str).map_err(|e| VdpError::invalid_params(format!("invalid keystroke {token:?}: {e}")))
}

/// Dispatches whitespace-separated keystroke specs (e.g. `"cmd-1 cmd-shift-p"`).
pub(crate) fn dispatch_keys(params: &VdpDispatchKeyParams, window: &mut Window, cx: &mut App) -> Result<VdpInputResult, VdpError> {
    let tokens: Vec<&str> = params.keys.split_whitespace().collect();
    if tokens.is_empty() {
        return Err(VdpError::invalid_params("Input.dispatchKey requires at least one key"));
    }
    let mut any_handled = false;
    for token in tokens {
        let keystroke = parse_keystroke(token)?;
        if dispatch_single_key(keystroke, window, cx) {
            any_handled = true;
        }
    }
    Ok(VdpInputResult { handled: any_handled })
}

/// Types UTF-8 characters through the window's normal keystroke dispatch path.
pub(crate) fn dispatch_text(params: &VdpTypeTextParams, window: &mut Window, cx: &mut App) -> VdpInputResult {
    let mut any_handled = false;
    for ch in params.text.chars() {
        let key = ch.to_string();
        let handled = dispatch_single_key(
            Keystroke {
                modifiers: Modifiers::default(),
                key: key.clone(),
                key_char: Some(key),
            },
            window,
            cx,
        );
        any_handled |= handled;
    }
    VdpInputResult { handled: any_handled }
}

/// Dispatches a mouse event (`down`, `up`, `move`, `click`, `drag`, `wheel`) in window coordinates.
pub(crate) fn dispatch_mouse(params: &VdpDispatchMouseParams, window: &mut Window, cx: &mut App) -> Result<VdpInputResult, VdpError> {
    if !params.x.is_finite() || !params.y.is_finite() {
        return Err(VdpError::invalid_params("mouse coordinates must be finite"));
    }
    let button = match params.button.unwrap_or_default() {
        VdpMouseButton::Left => MouseButton::Left,
        VdpMouseButton::Right => MouseButton::Right,
        VdpMouseButton::Middle => MouseButton::Middle,
    };
    let modifiers = Modifiers {
        control: params.ctrl.unwrap_or(false),
        alt: params.alt.unwrap_or(false),
        shift: params.shift.unwrap_or(false),
        platform: params.meta.unwrap_or(false),
        function: false,
    };
    let click_count = params.click_count.unwrap_or(1).max(1) as usize;
    let start = point(px(params.x), px(params.y));

    let mk_down = |position, count| {
        PlatformInput::MouseDown(MouseDownEvent {
            button,
            position,
            modifiers,
            click_count: count,
            first_mouse: false,
        })
    };
    let mk_up = |position, count| {
        PlatformInput::MouseUp(MouseUpEvent {
            button,
            position,
            modifiers,
            click_count: count,
        })
    };
    let mk_move = |position, pressed| {
        PlatformInput::MouseMove(MouseMoveEvent {
            position,
            modifiers,
            pressed_button: pressed,
        })
    };

    let events = match params.kind {
        VdpMouseEventKind::Down => vec![mk_down(start, click_count)],
        VdpMouseEventKind::Up => vec![mk_up(start, click_count)],
        VdpMouseEventKind::Move => vec![mk_move(start, None)],
        VdpMouseEventKind::Click => {
            if click_count <= 1 {
                vec![mk_down(start, 1), mk_up(start, 1)]
            } else {
                let mut seq = Vec::with_capacity(click_count * 2);
                for n in 1..=click_count {
                    seq.push(mk_down(start, n));
                    seq.push(mk_up(start, n));
                }
                seq
            }
        }
        VdpMouseEventKind::Drag => {
            if let (Some(ex), Some(ey)) = (params.end_x, params.end_y) {
                if !ex.is_finite() || !ey.is_finite() {
                    return Err(VdpError::invalid_params("drag end coordinates must be finite"));
                }
                let steps = params.steps.unwrap_or(1).clamp(1, 64);
                let mut seq = Vec::with_capacity(steps as usize + 2);
                seq.push(mk_down(start, 1));
                for step in 1..=steps {
                    let t = step as f32 / steps as f32;
                    let pt = point(px(params.x + (ex - params.x) * t), px(params.y + (ey - params.y) * t));
                    seq.push(mk_move(pt, Some(button)));
                }
                seq.push(mk_up(point(px(ex), px(ey)), 1));
                seq
            } else {
                vec![mk_move(start, Some(button))]
            }
        }
        VdpMouseEventKind::Wheel => {
            let dx = params.delta_x.unwrap_or(0.0);
            let dy = params.delta_y.unwrap_or(0.0);
            if !dx.is_finite() || !dy.is_finite() {
                return Err(VdpError::invalid_params("wheel deltas must be finite"));
            }
            vec![PlatformInput::Scroll(ScrollEvent {
                position: start,
                delta: ScrollDelta::Pixels(point(px(dx), px(dy))),
                modifiers,
                touch_phase: TouchPhase::Moved,
                source: ScrollSource::default(),
            })]
        }
    };

    window.draw(cx).clear(cx);
    for event in events {
        window.dispatch_event(event, cx);
    }
    Ok(VdpInputResult { handled: true })
}
