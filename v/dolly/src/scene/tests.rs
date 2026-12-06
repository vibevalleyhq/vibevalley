#[cfg(test)]
mod tests {
    use crate::core::easing::Easing;

    use crate::scene::document::{CustomProp, SceneCallbacks, SceneDocument};
    use crate::scene::layout::normalize_inline_texts;
    use crate::scene::motion::{Change, Motion, PropKey, TrackKey, interpolate, mix_paint};
    use crate::scene::nodes_generated::{NodeKind, Prop, SceneFilterKind, SceneOp, choice};
    use crate::scene::paint::{self, DisplayItemTag, RectF64, color_filter_matrix, fitted_rect, rounded_radii};
    use crate::scene::state::SceneState;
    use crate::scene::values::{LookPaint, PropKind, SceneFilter, SceneLength, ScenePaint, SceneValue, UIColor, UIGradientSpec, UIStopSpec};

    #[test]
    fn document_dense_nodes_and_inheritance() {
        let mut doc = SceneDocument::new(SceneCallbacks::default());
        let root = doc.create(NodeKind::Node, None, false);
        let txt = doc.create(NodeKind::Txt, None, false);
        let span = doc.create(NodeKind::Txt, None, false);
        doc.append(txt, root, None).unwrap();
        doc.append(span, txt, None).unwrap();
        doc.set(Prop::FontSize, SceneValue::Number(36.0), txt).unwrap();
        doc.set(Prop::Fill, SceneValue::Paint(ScenePaint::Color(UIColor::new(1.0, 0.0, 0.0, 1.0))), txt)
            .unwrap();
        assert_eq!(doc.get(Prop::FontSize, span), SceneValue::Number(36.0));
        assert_eq!(
            doc.get(Prop::Fill, span),
            SceneValue::Paint(ScenePaint::Color(UIColor::new(1.0, 0.0, 0.0, 1.0)))
        );
        // Plain Node cannot accept Text property
        assert!(doc.set(Prop::Text, SceneValue::String("x".into()), root).is_err());
        // Release loose node
        let loose = doc.create(NodeKind::Circle, None, false);
        assert!(doc.exists(loose));
        doc.release(loose);
        assert!(!doc.exists(loose));
    }

    #[test]
    fn custom_classes_and_props() {
        let mut doc = SceneDocument::new(SceneCallbacks::default());
        let card = doc.define_class("Card".into(), vec![]);
        let lift = doc
            .add_prop(
                CustomProp {
                    name: "lift".into(),
                    kind: PropKind::Number { min: None, max: None },
                    default_value: SceneValue::Number(4.0),
                },
                card,
            )
            .unwrap();
        let node = doc.create(NodeKind::Rect, Some(card), false);
        assert_eq!(doc.get_code(lift, node), Some(SceneValue::Number(4.0)));
        assert_eq!(doc.kind_name(node), "Card");
    }

    #[test]
    fn taffy_layout_transparent_node_and_flex_parity() {
        let mut doc = SceneDocument::new(SceneCallbacks::default());
        let page = doc.create(NodeKind::Node, None, false);
        let card = doc.create(NodeKind::Rect, None, false);
        let group = doc.create(NodeKind::Node, None, false);
        let dot = doc.create(NodeKind::Rect, None, false);
        let box_n = doc.create(NodeKind::Rect, None, false);
        doc.append(card, page, None).unwrap();
        doc.append(group, card, None).unwrap();
        doc.append(box_n, card, None).unwrap();
        doc.append(dot, group, None).unwrap();
        doc.set(Prop::Width, SceneValue::Length(SceneLength::Px(200.0)), card).unwrap();
        doc.set(Prop::Height, SceneValue::Length(SceneLength::Px(100.0)), card).unwrap();
        doc.set(Prop::Layout, SceneValue::OptionalBool(Some(true)), card).unwrap();
        doc.set(Prop::Padding, SceneValue::Edges([10.0, 10.0, 10.0, 10.0]), card).unwrap();
        for n in [box_n, dot] {
            doc.set(Prop::Width, SceneValue::Length(SceneLength::Px(20.0)), n).unwrap();
            doc.set(Prop::Height, SceneValue::Length(SceneLength::Px(20.0)), n).unwrap();
        }
        doc.set_root(Some(page));
        doc.layout(page, 400.0, 300.0);
        assert_eq!(doc.frame_of(card), RectF64::new(100.0, 100.0, 200.0, 100.0));
        assert_eq!(doc.frame_of(box_n).min_x(), 130.0);
        assert_eq!(doc.frame_of(dot), RectF64::new(110.0, 110.0, 20.0, 20.0));
    }

    #[test]
    fn motion_tracks_changes_and_interpolation() {
        let mut doc = SceneDocument::new(SceneCallbacks::default());
        let root = doc.create(NodeKind::Node, None, false);
        let a = doc.create(NodeKind::Rect, None, false);
        let b = doc.create(NodeKind::Rect, None, false);
        doc.set(Prop::X, SceneValue::Number(0.0), a).unwrap();

        let mut m = Motion::new();
        m.record_change(
            Change::Append {
                child: a,
                parent: root,
                before: None,
            },
            0.0,
            &mut doc,
        );
        m.record_change(
            Change::Append {
                child: b,
                parent: root,
                before: None,
            },
            1.0,
            &mut doc,
        );
        m.record_change(Change::Detach(a), 2.0, &mut doc);
        m.record(
            a,
            Prop::X as usize,
            TrackKey::Tween {
                to: SceneValue::Number(100.0),
                duration: 1.0,
                easing: Easing::Linear,
            },
            0.0,
            &mut doc,
        );

        m.apply(&mut doc, 0.5);
        assert_eq!(doc.children_of(root), &[a]);
        assert_eq!(doc.get(Prop::X, a), SceneValue::Number(50.0));

        m.apply(&mut doc, 2.5);
        assert_eq!(doc.children_of(root), &[b]);

        m.apply(&mut doc, -1.0);
        assert_eq!(doc.children_of(root), &[] as &[usize]);

        let black = ScenePaint::Color(UIColor::BLACK);
        let grad = ScenePaint::Gradient(UIGradientSpec::Linear {
            angle: 0.0,
            stops: vec![UIStopSpec {
                color: UIColor::new(0.0, 0.0, 1.0, 1.0),
                position: None,
            }],
        });
        assert!(mix_paint(&black, &grad, 0.5).is_some());
        let mixed_str = interpolate(&PropKind::String, &SceneValue::String("a".into()), &SceneValue::String("b".into()), 0.99);
        assert_eq!(mixed_str, SceneValue::String("a".into()));
    }

    #[test]
    fn state_ops_shown_and_overrides() {
        let mut st = SceneState::new(SceneCallbacks::default());
        let root = st.document.create(NodeKind::Node, None, false);
        let rect = st.document.create(NodeKind::Rect, None, false);
        st.root = Some((root, 800.0, 600.0));
        st.document.set_root(Some(root));
        st.document.append(rect, root, None).unwrap();

        let ops = [
            SceneOp::At as i32 as f64,
            0.0,
            SceneOp::Spring as i32 as f64,
            rect as f64,
            Prop::X as usize as f64,
            1.0,
            1.0,
            180.0,
            12.0,
            1.0,
            100.0,
        ];
        for (i, v) in ops.iter().enumerate() {
            st.ops[i] = *v;
        }
        st.apply(ops.len()).unwrap();
        let mid = st.motion.value(rect, Prop::X as usize, 0.25, &st.document).unwrap().as_number();
        assert!(mid > 100.0);

        st.begin_shown_pass();
        assert!(st.shown(rect));

        st.set_override(
            PropKey {
                node: rect,
                prop: Prop::X as usize,
            },
            Some(SceneValue::Number(0.0)),
        );
        assert_eq!(st.transform_out[11], 1.0);
        st.clear_overrides();
        assert_eq!(st.transform_out[11], 0.0);
    }

    #[test]
    fn warp_homography_extent_and_cjk_normalization() {
        let mut doc = SceneDocument::new(SceneCallbacks::default());
        let page = doc.create(NodeKind::Node, None, false);
        let stage = doc.create(NodeKind::Node, None, false);
        let card = doc.create(NodeKind::Rect, None, false);
        doc.append(stage, page, None).unwrap();
        doc.append(card, stage, None).unwrap();
        doc.set(Prop::Width, SceneValue::Length(SceneLength::Px(100.0)), card).unwrap();
        doc.set(Prop::Height, SceneValue::Length(SceneLength::Px(100.0)), card).unwrap();
        doc.set(Prop::RotationY, SceneValue::Number(30.0), card).unwrap();
        doc.set(Prop::Perspective, SceneValue::Number(1000.0), stage).unwrap();
        doc.set_root(Some(page));
        doc.layout(page, 400.0, 300.0);

        let h = doc.warp(card, doc.node(card).unwrap()).unwrap();
        let right = (h[0] * 50.0 + h[2]) / (h[6] * 50.0 + h[8]);
        assert!(right < 50.0 && right > 40.0);

        let ext = doc.extent_of(card).unwrap();
        assert_eq!(ext, RectF64::new(-50.0, -50.0, 100.0, 100.0));

        let (radii, is_rect) = rounded_radii(doc.node(card).unwrap(), ext);
        assert!(is_rect && radii == [0.0; 4]);

        let (_, dst) = fitted_rect(choice::ObjectFit::Contain, 200.0, 100.0, RectF64::new(0.0, 0.0, 100.0, 100.0));
        assert_eq!(dst, RectF64::new(0.0, 25.0, 100.0, 50.0));
        assert!(color_filter_matrix(crate::scene::nodes_generated::SceneFilterKind::Blur, 4.0).is_none());
        assert!(color_filter_matrix(crate::scene::nodes_generated::SceneFilterKind::Brightness, 0.5).is_some());

        assert_eq!(normalize_inline_texts(&["第一行\n  第二行".into()]), vec!["第一行第二行".to_string()]);
        assert_eq!(normalize_inline_texts(&["中文\n  English".into()]), vec!["中文 English".to_string()]);
    }

    #[test]
    fn display_list_use_cycle_look_filters_and_tight_bounds() {
        use std::ffi::c_void;
        let cmds = v_gfx::style::svg::parse_path_data("M 0 0 C 0 40 40 40 40 0");
        let b = paint::path_tight_bounds(&cmds);
        assert!(b.w > 39.9 && b.h > 29.0 && b.h < 31.0);

        let mut doc = SceneDocument::new(SceneCallbacks::default());
        let page = doc.create(NodeKind::Node, None, false);
        let target = doc.create(NodeKind::Rect, None, false);
        let use_node = doc.create(NodeKind::Use, None, false);
        doc.append(target, page, None).unwrap();
        doc.append(use_node, page, None).unwrap();
        doc.set(Prop::Width, SceneValue::Length(SceneLength::Px(40.0)), target).unwrap();
        doc.set(Prop::Height, SceneValue::Length(SceneLength::Px(20.0)), target).unwrap();
        doc.set(
            Prop::Fill,
            SceneValue::Paint(ScenePaint::ByLook(vec![
                LookPaint {
                    look: "dark".into(),
                    paint: ScenePaint::Color(UIColor::new(0.1, 0.2, 0.3, 1.0)),
                },
                LookPaint {
                    look: "default".into(),
                    paint: ScenePaint::Color(UIColor::new(0.9, 0.8, 0.7, 1.0)),
                },
            ])),
            target,
        )
        .unwrap();
        doc.set(
            Prop::Filters,
            SceneValue::Filters(vec![
                SceneFilter {
                    kind: SceneFilterKind::Brightness,
                    value: 0.8,
                },
                SceneFilter {
                    kind: SceneFilterKind::Blur,
                    value: 4.0,
                },
            ]),
            target,
        )
        .unwrap();
        // Self-recursive Use inside target tests uses < 4 cycle guard
        let nested_use = doc.create(NodeKind::Use, None, false);
        doc.append(nested_use, target, None).unwrap();
        doc.set(Prop::Of, SceneValue::Number(target as f64), nested_use).unwrap();

        doc.set(Prop::Of, SceneValue::Number(target as f64), use_node).unwrap();
        doc.set(Prop::Look, SceneValue::String("dark".into()), use_node).unwrap();
        doc.set_root(Some(page));

        let dl = doc.display_list(page, 200.0, 100.0);
        // Should emit BeginLayer for the two filter passes and Fill items without infinite recursion.
        let fill_count = dl.items.iter().filter(|i| i.tag == DisplayItemTag::Fill as u8).count();
        assert_eq!(fill_count, 9); // target subtree (uses 0..4 => 5) + use_node subtree (uses 1..4 => 4)
        let begin_layers = dl.items.iter().filter(|i| i.tag == DisplayItemTag::BeginLayer as u8).count();
        assert_eq!(begin_layers, 18);

        // Check `byLook` picked "dark" inside `use_node`
        let dark_fills = dl
            .items
            .iter()
            .filter(|i| i.tag == DisplayItemTag::Fill as u8)
            .filter(|i| {
                let p = dl.paints[i.index as usize];
                p.tag == 0 && (p.a - 0.1).abs() < 1e-9
            })
            .count();
        assert_eq!(dark_fills, 4);

        // Mock query_text for DrawText highlight pill + reveal
        unsafe extern "C" fn mock_query_text(_ud: *mut c_void, node_id: usize, sink: *mut c_void) -> bool {
            unsafe {
                let layout = &mut *(sink as *mut crate::scene::document::TextLayoutData);
                layout.piece_nodes = vec![node_id];
                layout.character_starts = vec![0, 1, 2];
                layout.lines.push(crate::scene::document::TextLineData {
                    width: 20.0,
                    top: 0.0,
                    height: 16.0,
                    baseline: 12.0,
                    runs: vec![crate::scene::document::TextRunData {
                        font_ptr: 0x1234usize,
                        font_ascent: 12.0,
                        font_descent: 4.0,
                        font_x_height: 8.0,
                        font_underline_pos: -2.0,
                        font_underline_thickness: 1.0,
                        glyphs: vec![65u16, 66],
                        pos_x: vec![0.0, 10.0],
                        pos_y: vec![12.0, 12.0],
                        advances: vec![10.0, 10.0],
                        indices: vec![0, 1],
                        piece: 0,
                    }],
                });
            }
            true
        }
        let mut doc2 = SceneDocument::new(SceneCallbacks {
            query_text: Some(mock_query_text),
            ..Default::default()
        });
        let txt = doc2.create(NodeKind::Txt, None, false);
        doc2.set(Prop::Text, SceneValue::String("AB".into()), txt).unwrap();
        doc2.set(Prop::Highlight, SceneValue::Color(UIColor::new(1.0, 1.0, 0.0, 1.0)), txt).unwrap();
        doc2.set(Prop::Reveal, SceneValue::Number(1.5), txt).unwrap();
        doc2.set_root(Some(txt));
        let dl2 = doc2.display_list(txt, 100.0, 100.0);
        let hl_fills = dl2.items.iter().filter(|i| i.tag == DisplayItemTag::Fill as u8).count();
        let glyph_runs = dl2.items.iter().filter(|i| i.tag == DisplayItemTag::Glyphs as u8).count();
        assert_eq!(hl_fills, 1);
        assert_eq!(glyph_runs, 2); // 1 shown + 1 fading
    }
}
