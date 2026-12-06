#[cfg(test)]
mod tests {
    use std::f64::consts::PI;

    use crate::geo3d::curves::Vec3;
    use crate::geo3d::extrude::{ExtrudeOptions, Vec2, extrude};
    use crate::geo3d::geometry::{GeometryData, circle, cylinder, sphere, torus, tube};
    use crate::geo3d::outline::points;

    struct Reference {
        vertices: usize,
        index: Option<usize>,
        sum_p: f64,
        sum_n: f64,
        min: [f32; 3],
        max: [f32; 3],
        first: [f32; 6],
    }

    fn check(g: &GeometryData, r: &Reference, name: &str) {
        assert_eq!(g.positions.len() / 3, r.vertices, "{name} vertices");
        assert_eq!(g.indices.as_ref().map(|v| v.len()), r.index, "{name} indices");
        let sum_p: f64 = g.positions.iter().map(|&v| v as f64).sum();
        let sum_n: f64 = g.normals.iter().map(|&v| v as f64).sum();
        assert!(
            (sum_p - r.sum_p).abs() < 1e-6 * r.sum_p.abs().max(1.0) + 1e-9,
            "{name} sumP: {sum_p} vs {}",
            r.sum_p
        );
        assert!((sum_n - r.sum_n).abs() < 1e-4 * r.sum_n.abs().max(1.0), "{name} sumN: {sum_n} vs {}", r.sum_n);
        for axis in 0..3 {
            let min_v = g.positions.iter().skip(axis).step_by(3).copied().fold(f32::INFINITY, f32::min);
            let max_v = g.positions.iter().skip(axis).step_by(3).copied().fold(f32::NEG_INFINITY, f32::max);
            assert_eq!(min_v, r.min[axis], "{name} min axis {axis}");
            assert_eq!(max_v, r.max[axis], "{name} max axis {axis}");
        }
        assert_eq!(&g.positions[..6], &r.first, "{name} first vertices");
    }

    #[test]
    fn primitives_match_threejs() {
        check(
            &torus(1.32, 0.048, 24, 220),
            &Reference {
                vertices: 5525,
                index: Some(31680),
                sum_p: 33.04799997806549,
                sum_n: 0.9999999999999944,
                min: [-1.3680000305175781, -1.3680000305175781, -0.04800000041723251],
                max: [1.3680000305175781, 1.3680000305175781, 0.04800000041723251],
                first: [1.3680000305175781, 0.0, 0.0, 1.3674421310424805, 0.0390646792948246, 0.0],
            },
            "torus",
        );
        check(
            &cylinder(0.09, 0.09, 0.0132, 56),
            &Reference {
                vertices: 340,
                index: Some(672),
                sum_p: 0.36000001430511475,
                sum_n: 2.0,
                min: [-0.09000000357627869, -0.006599999964237213, -0.09000000357627869],
                max: [0.09000000357627869, 0.006599999964237213, 0.09000000357627869],
                first: [
                    0.0,
                    0.006599999964237213,
                    0.09000000357627869,
                    0.010076803155243397,
                    0.006599999964237213,
                    0.08943410217761993,
                ],
            },
            "cylinder",
        );
        check(
            &circle(0.039, 40),
            &Reference {
                vertices: 42,
                index: Some(120),
                sum_p: 0.0390000008046627,
                sum_n: 42.0,
                min: [-0.039000000804662704, -0.039000000804662704, 0.0],
                max: [0.039000000804662704, 0.039000000804662704, 0.0],
                first: [0.0, 0.0, 0.0, 0.039000000804662704, 0.0, 0.0],
            },
            "circle",
        );
        check(
            &sphere(300.0, 48, 24),
            &Reference {
                vertices: 1225,
                index: Some(6624),
                sum_p: -4577.1154861450195,
                sum_n: -15.257051527500153,
                min: [-300.0, -300.0, -300.0],
                max: [300.0, 300.0, 300.0],
                first: [0.0, 300.0, 0.0, 0.0, 300.0, 0.0],
            },
            "sphere",
        );
    }

    #[test]
    fn tube_matches_threejs() {
        let pts: Vec<Vec3> = (0..256)
            .map(|i| {
                let a = (i as f64) / 256.0 * PI * 2.0;
                Vec3::new(a.cos() * 2.0, a.sin() * 0.5, (a * 3.0).sin() * 0.2)
            })
            .collect();
        check(
            &tube(pts, true, 320, 0.01, 6),
            &Reference {
                vertices: 2247,
                index: Some(11520),
                sum_p: 14.009334202040918,
                sum_n: 0.933387962460813,
                min: [-2.009999990463257, -0.508957028388977, -0.2099812775850296],
                max: [2.009999990463257, 0.508949875831604, 0.20998027920722961],
                first: [
                    2.009999990463257,
                    0.00000515898273079074,
                    0.000006186179234646261,
                    2.005000114440918,
                    -0.006648384500294924,
                    0.0055496846325695515,
                ],
            },
            "tube",
        );
    }

    const BODY: &str = "M13 53C14.5 45.5 19 42 22 36.5C24 32.8 22.9 29.7 23.8 25.5C25 19.8 29.4 16 35 16C40.1 16 44 19.1 45.8 23.5C50.2 24.5 54.1 27.4 56 31.5C51.5 30.2 47.7 29.8 43.5 30.7C41.5 31.2 40.3 33 40.1 35.5C39.5 42 42.1 48 46 53H13Z";
    const TILE: &str = "M14 0H50A14 14 0 0 1 64 14V50A14 14 0 0 1 50 64H14A14 14 0 0 1 0 50V14A14 14 0 0 1 14 0Z";

    fn shape(d: &str, k: f64) -> Vec<Vec2> {
        let mut pts: Vec<Vec2> = Vec::new();
        for p in points(d, 28).unwrap() {
            let v = Vec2::new((p.x - 32.0) * k, (32.0 - p.y) * k);
            if let Some(&last) = pts.last() {
                let dx = v.x - last.x;
                let dy = v.y - last.y;
                if (dx * dx + dy * dy).sqrt() <= 1e-5 {
                    continue;
                }
            }
            pts.push(v);
        }
        if pts.len() > 2 {
            let dx = pts[0].x - pts[pts.len() - 1].x;
            let dy = pts[0].y - pts[pts.len() - 1].y;
            if (dx * dx + dy * dy).sqrt() < 1e-5 {
                pts.pop();
            }
        }
        pts
    }

    #[test]
    fn outline_and_extrude_match_threejs() {
        let body = points(BODY, 28).unwrap();
        assert_eq!(body.len(), 226);
        assert_eq!(body[0], Vec2::new(13.0, 53.0));
        assert_eq!(body[body.len() - 1], Vec2::new(13.0, 53.0));
        assert_eq!(body[5], Vec2::new(14.06493713556851, 49.33063046647229));

        let tile = points(TILE, 28).unwrap();
        assert_eq!(tile.len(), 230);
        assert_eq!(tile[0], Vec2::new(14.0, 0.0));
        assert_eq!(tile[tile.len() - 1], Vec2::new(13.999999999999998, 0.0));
        assert_eq!(tile[5], Vec2::new(51.56750266544631, 0.08802906149460377));

        assert!(points("M0 0 X 1", 4).is_err());

        let extruded = |d: &str, depth: f64, bevel: f64, k: f64| -> GeometryData {
            extrude(
                &shape(d, k),
                ExtrudeOptions {
                    depth: depth * k,
                    bevel_thickness: bevel * k,
                    bevel_size: bevel * 0.55 * k,
                    bevel_segments: 6,
                },
            )
        };

        check(
            &extruded(BODY, 2.4, 0.6, 0.06),
            &Reference {
                vertices: 18888,
                index: None,
                sum_p: 7945.627846696647,
                sum_n: 3248.6391087243537,
                min: [-1.161807894706726, -1.2775640487670898, -0.035999998450279236],
                max: [1.4614653587341309, 0.9798052310943604, 0.18000000715255737],
                first: [
                    0.8399999737739563,
                    -1.2599999904632568,
                    -0.035999998450279236,
                    -1.1399999856948853,
                    -1.2599999904632568,
                    -0.035999998450279236,
                ],
            },
            "body",
        );
        check(
            &extruded(TILE, 2.3, 0.7, 0.06),
            &Reference {
                vertices: 19140,
                index: None,
                sum_p: 1319.1149425655603,
                sum_n: -0.0007419884204864502,
                min: [-1.9430999755859375, -1.9430999755859375, -0.041999999433755875],
                max: [1.9430999755859375, 1.9430999755859375, 0.18000000715255737],
                first: [
                    -1.103558897972107,
                    1.919669508934021,
                    -0.041999999433755875,
                    -1.0800000429153442,
                    1.9199999570846558,
                    -0.041999999433755875,
                ],
            },
            "tile",
        );
    }

    #[test]
    fn gpu_uniform_layouts_match_metal() {
        use std::mem::{align_of, offset_of, size_of};

        use crate::geo3d::render_list::{DrawU, DustU, Float4, Float4x4, FrameU, LightU, MaterialU, OutputGradeU, ShadowDrawU, SkyU};

        assert_eq!(size_of::<Float4>(), 16);
        assert_eq!(align_of::<Float4>(), 16);
        assert_eq!(size_of::<Float4x4>(), 64);
        assert_eq!(align_of::<Float4x4>(), 16);

        assert_eq!(size_of::<FrameU>(), 256);
        assert_eq!(align_of::<FrameU>(), 16);
        assert_eq!(offset_of!(FrameU, view), 0);
        assert_eq!(offset_of!(FrameU, proj), 64);
        assert_eq!(offset_of!(FrameU, lights), 128);
        assert_eq!(offset_of!(FrameU, env), 144);
        assert_eq!(offset_of!(FrameU, time), 160);
        assert_eq!(offset_of!(FrameU, shadow_matrix), 176);
        assert_eq!(offset_of!(FrameU, shadow_params), 240);

        assert_eq!(size_of::<LightU>(), 64);
        assert_eq!(align_of::<LightU>(), 16);
        assert_eq!(offset_of!(LightU, color), 0);
        assert_eq!(offset_of!(LightU, vec), 16);
        assert_eq!(offset_of!(LightU, params), 32);
        assert_eq!(offset_of!(LightU, ground), 48);

        assert_eq!(size_of::<DrawU>(), 208);
        assert_eq!(align_of::<DrawU>(), 16);
        assert_eq!(offset_of!(DrawU, model), 0);
        assert_eq!(offset_of!(DrawU, model_view), 64);
        assert_eq!(offset_of!(DrawU, normal_matrix), 128);
        assert_eq!(offset_of!(DrawU, flags), 192);

        assert_eq!(size_of::<MaterialU>(), 112);
        assert_eq!(align_of::<MaterialU>(), 16);
        assert_eq!(offset_of!(MaterialU, color), 0);
        assert_eq!(offset_of!(MaterialU, pbr), 16);
        assert_eq!(offset_of!(MaterialU, sheen), 32);
        assert_eq!(offset_of!(MaterialU, extra), 48);
        assert_eq!(offset_of!(MaterialU, features), 64);
        assert_eq!(offset_of!(MaterialU, emissive), 80);
        assert_eq!(offset_of!(MaterialU, maps), 96);

        assert_eq!(size_of::<ShadowDrawU>(), 128);
        assert_eq!(align_of::<ShadowDrawU>(), 16);
        assert_eq!(offset_of!(ShadowDrawU, light_view_proj), 0);
        assert_eq!(offset_of!(ShadowDrawU, model), 64);

        assert_eq!(size_of::<SkyU>(), 96);
        assert_eq!(align_of::<SkyU>(), 16);
        assert_eq!(offset_of!(SkyU, top), 0);
        assert_eq!(offset_of!(SkyU, params), 80);

        assert_eq!(size_of::<DustU>(), 32);
        assert_eq!(align_of::<DustU>(), 16);
        assert_eq!(offset_of!(DustU, color), 0);
        assert_eq!(offset_of!(DustU, params), 16);

        assert_eq!(size_of::<OutputGradeU>(), 80);
        assert_eq!(align_of::<OutputGradeU>(), 16);
        assert_eq!(offset_of!(OutputGradeU, output), 0);
        assert_eq!(offset_of!(OutputGradeU, a), 16);
        assert_eq!(offset_of!(OutputGradeU, tint), 32);
        assert_eq!(offset_of!(OutputGradeU, fade), 48);
        assert_eq!(offset_of!(OutputGradeU, b), 64);
    }

    #[test]
    fn scene_graph_matrices_and_frame_match_threejs() {
        use crate::geo3d::protocol::{NodeKind3D, Op3D, field};
        use crate::geo3d::scene_graph::SceneGraph;

        let mut g = SceneGraph::new();
        let group = g.create(NodeKind3D::Group);
        let child = g.create(NodeKind3D::Node);
        let cam = g.create(NodeKind3D::Camera);
        let top = g.create(NodeKind3D::Camera);

        let mut ops = Vec::new();
        ops.extend_from_slice(&[Op3D::Transform as i32 as f64, group as f64, 1.0, 2.0, 3.0, 0.3, -0.5, 0.7, 2.0, 2.0, 2.0]);
        ops.extend_from_slice(&[Op3D::Transform as i32 as f64, child as f64, 0.5, -1.0, 4.0, 1.1, 0.2, -0.4, 1.0, -1.0, 0.5]);
        ops.extend_from_slice(&[Op3D::Parent as i32 as f64, child as f64, group as f64]);
        ops.extend_from_slice(&[Op3D::Camera as i32 as f64, cam as f64, 30.0, 0.05, 600.0, 16.0 / 9.0]);
        ops.extend_from_slice(&[Op3D::Transform as i32 as f64, cam as f64, 3.0, 4.0, 10.0, 0.0, 0.0, 0.0, 1.0, 1.0, 1.0]);
        ops.extend_from_slice(&[Op3D::Transform as i32 as f64, top as f64, 0.0, 5.0, 0.0, 0.0, 0.0, 0.0, 1.0, 1.0, 1.0]);
        let count = ops.len();
        unsafe {
            let dst = std::slice::from_raw_parts_mut(g.ops_ptr(), count);
            dst.copy_from_slice(&ops);
        }
        g.sync(count);

        assert_eq!(
            g.world_to_out(child),
            [
                1.639498162944708,
                1.1162594350948767,
                0.25692537294435136,
                0.0,
                0.7914453412227621,
                -0.7796498530465704,
                -1.6630575391432632,
                0.0,
                0.414022959978584,
                -0.7324805424388637,
                0.540423207827939,
                0.0,
                -1.033483725912379,
                -1.2115739066716547,
                10.38584707250531,
                1.0,
            ]
        );
        assert_eq!(
            g.look_at_to_out(cam, 0.5, 0.2, -1.0),
            [-0.3326196915739123, 0.21160024071875144, 0.07242708374354656]
        );
        assert_eq!(g.look_at_to_out(top, 0.0, 0.0, 0.0), [-1.5706963267952299, 0.0, 0.0]);
        let w = g.world_to_out(child);
        assert_eq!(
            g.project_to_out(cam, w[12], w[13], w[14]),
            [-3.916061584519665, -8.269706322511464, 0.9537439529566517]
        );

        // NaN/truncated ops & cycle rejection
        let mut g2 = SceneGraph::new();
        let scene = g2.create(NodeKind3D::Scene);
        let a = g2.create(NodeKind3D::Node);
        let b = g2.create(NodeKind3D::Node);
        g2.apply(&[f64::NAN, a as f64, Op3D::Transform as i32 as f64, a as f64]);
        g2.apply(&[
            Op3D::Parent as i32 as f64,
            a as f64,
            scene as f64,
            Op3D::Parent as i32 as f64,
            b as f64,
            a as f64,
            Op3D::Parent as i32 as f64,
            a as f64,
            b as f64,
        ]);
        g2.walk_frame(scene, 64, 64);
        assert_eq!(g2.frame_header.width, 64);
        let _ = field::material::OPACITY;
    }

    #[test]
    fn render_list_sorts_and_packs_descriptors() {
        use crate::geo3d::render_list::{Blend3D, CullMode3D, FrontFacing3D, InstanceMeta, MeshMeta, Program3D, RenderList, ResourceQuery};
        use crate::geo3d::scene_graph::{Dolly3DDrawData, Dolly3DFrameHeader, Dolly3DLightData, DrawKind, LightKind, MaterialKind, MaterialSide};

        struct MockRes;
        impl ResourceQuery for MockRes {
            fn mesh_meta(&self, geometry_id: i64) -> MeshMeta {
                MeshMeta {
                    found: geometry_id > 0,
                    center: [0.0, 0.0, 0.0],
                }
            }
            fn instance_meta(&self, instances_id: i64) -> InstanceMeta {
                InstanceMeta {
                    found: instances_id > 0,
                    has_colors: instances_id == 9,
                }
            }
            fn has_texture(&self, texture_id: i64, _linear: bool) -> bool {
                texture_id > 0
            }
        }

        let mut header = Dolly3DFrameHeader {
            width: 128,
            height: 64,
            fov: 45.0,
            near: 0.1,
            far: 100.0,
            ..Dolly3DFrameHeader::default()
        };
        header.camera_world[3][2] = 10.0;

        let mut d_far_trans = Dolly3DDrawData {
            id: 1,
            geometry: 1,
            ..Dolly3DDrawData::default()
        };
        d_far_trans.world[3][2] = -5.0;
        d_far_trans.material.id = 1;
        d_far_trans.material.transparent = true;
        d_far_trans.material.side = MaterialSide::Double as u8;

        let mut d_near_opaque = Dolly3DDrawData {
            id: 2,
            geometry: 1,
            instances: 9,
            receive_shadow: true,
            cast_shadow: true,
            ..Dolly3DDrawData::default()
        };
        d_near_opaque.world[3][2] = 2.0;
        d_near_opaque.material.id = 2;
        d_near_opaque.material.kind = MaterialKind::Physical as u8;

        let mut sun = Dolly3DLightData {
            kind: LightKind::Directional as u8,
            cast_shadow: true,
            ..Dolly3DLightData::default()
        };
        sun.position = [0.0, 10.0, 0.0];

        let mut rl = RenderList::new();
        rl.prepare_frame(&header, &[d_far_trans, d_near_opaque], &[sun], &MockRes);

        assert!(rl.shadow_active);
        assert_eq!(rl.shadow_draws.len(), 1);
        assert!(rl.shadow_draws[0].instanced);
        // 1 opaque + 2 double-sided transparent (back then front)
        assert_eq!(rl.draws.len(), 3);
        assert_eq!(rl.draws[0].program, Program3D::InstancedPhysical as u8);
        assert_eq!(rl.draws[0].blend, Blend3D::None as u8);
        assert_eq!(rl.draws[0].draw_u.flags.0[3], 1.0); // hasColors
        assert_eq!(rl.draws[1].cull_mode, CullMode3D::Back as u8);
        assert_eq!(rl.draws[1].front_facing, FrontFacing3D::Clockwise as u8);
        assert_eq!(rl.draws[2].front_facing, FrontFacing3D::CounterClockwise as u8);
        assert_eq!(rl.draws[1].draw_kind, DrawKind::Mesh as u8);

        // Check bloom plan calculation matches Renderer.swift kernels & mip rounding
        header.bloom_strength = 0.75;
        header.bloom_radius = 0.4;
        header.bloom_threshold = 0.85;
        rl.prepare_frame(&header, &[d_near_opaque], &[sun], &MockRes);
        assert!(rl.bloom.active);
        assert_eq!(rl.bloom.mips[0].width, 64);
        assert_eq!(rl.bloom.mips[0].height, 32);
        assert_eq!(rl.bloom.mips[4].width, 4);
        assert_eq!(rl.bloom.mips[4].height, 2);
        assert_eq!(rl.bloom.mips[0].h_blur.radius.0[0], 3.0);
        assert!((rl.bloom.mips[0].h_blur.c0.0[0] - (0.39894f64 / 3.0) as f32).abs() < 1e-6);

        // Check prepare_scene runs directly from SceneGraph -> RenderList
        let mut graph = crate::geo3d::scene_graph::SceneGraph::new();
        let sc = graph.create(crate::geo3d::protocol::NodeKind3D::Scene);
        let cam = graph.create(crate::geo3d::protocol::NodeKind3D::Camera);
        let mesh = graph.create(crate::geo3d::protocol::NodeKind3D::Mesh);
        let mat = graph.create_material();
        assert!(sc > 0 && cam > 0 && mesh > 0 && mat > 0);
        let mut ops = vec![
            crate::geo3d::protocol::Op3D::Parent as i32 as f64,
            cam as f64,
            sc as f64,
            crate::geo3d::protocol::Op3D::Parent as i32 as f64,
            mesh as f64,
            sc as f64,
            crate::geo3d::protocol::Op3D::Mesh as i32 as f64,
            mesh as f64,
            1.0,
            mat as f64,
            crate::geo3d::protocol::Op3D::Material as i32 as f64,
            mat as f64,
        ];
        ops.resize(ops.len() + 31, 0.0);
        ops[12 + crate::geo3d::protocol::field::material::OPACITY] = 1.0;
        ops[12 + crate::geo3d::protocol::field::material::DEPTH_TEST] = 1.0;
        ops[12 + crate::geo3d::protocol::field::material::DEPTH_WRITE] = 1.0;
        unsafe {
            std::ptr::copy_nonoverlapping(ops.as_ptr(), graph.ops_ptr(), ops.len());
        }
        graph.sync(ops.len());
        rl.prepare_scene(&mut graph, sc, 128, 64, &MockRes);
        assert_eq!(rl.draws.len(), 1);
    }
}
