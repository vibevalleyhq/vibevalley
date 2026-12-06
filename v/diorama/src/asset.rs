//! Procedural scene specification for the pure-Rust 2:1 isometric pixel farm diorama.
//!
//! Zero external binary mesh/texture bundles are required: [`default_jiangnan_scene`]
//! defines the default Jiangnan courtyard plots, buildings, helpers, and props directly in Rust.

use serde::{Deserialize, Serialize};

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct SceneSpec {
    #[serde(default)]
    pub plots: Vec<PlotSpec>,
    #[serde(default)]
    pub buildings: Vec<BuildingSpec>,
    #[serde(default)]
    pub props: Vec<PropSpec>,
    #[serde(default)]
    pub helpers: Vec<HelperSpec>,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct PlotSpec {
    pub index: usize,
    pub pos: [f32; 3],
    pub size: [f32; 2],
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct BuildingSpec {
    pub id: String,
    pub label: String,
    pub opens: String,
    pub asset: String,
    pub pos: [f32; 3],
    #[serde(default = "default_one")]
    pub scale: f32,
    #[serde(default)]
    pub yaw_deg: f32,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct PropSpec {
    pub asset: String,
    pub pos: [f32; 3],
    #[serde(default = "default_one")]
    pub scale: f32,
    #[serde(default)]
    pub yaw_deg: f32,
    #[serde(default)]
    pub is_lamp: bool,
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct HelperSpec {
    pub id: String,
    pub name: String,
    pub role: String,
    pub asset: String,
    pub home_plot: usize,
    #[serde(default)]
    pub default_spot: String,
    pub pos: [f32; 3],
    #[serde(default = "default_one")]
    pub scale: f32,
}

fn default_one() -> f32 {
    1.0
}

/// Builds the default procedural Jiangnan pixel courtyard scene (9 WestFarm beds,
/// 6 courtyard buildings, 6 helpers, bridges, lanterns, and flora). Zero disk assets needed.
pub fn default_jiangnan_scene() -> SceneSpec {
    let plot_xs = [-6.1_f32, -4.45, -2.8];
    let plot_zs = [-2.5_f32, -0.75, 1.0];
    let mut plots = Vec::with_capacity(9);
    for (rz, &z) in plot_zs.iter().enumerate() {
        for (cx, &x) in plot_xs.iter().enumerate() {
            plots.push(PlotSpec {
                index: rz * 3 + cx,
                pos: [x, 0.0, z],
                size: [1.26, 1.06],
            });
        }
    }

    let buildings = vec![
        BuildingSpec {
            id: "manager".into(),
            label: "主助手书屋".into(),
            opens: "chat".into(),
            asset: "b_study".into(),
            pos: [-5.8, 0.0, -5.2],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "skills".into(),
            label: "藏书阁".into(),
            opens: "/settings/skills".into(),
            asset: "b_library".into(),
            pos: [-2.6, 0.0, -5.2],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "taskBoard".into(),
            label: "工单牌楼".into(),
            opens: "/issues".into(),
            asset: "b_task_board".into(),
            pos: [-0.8, 0.0, -3.2],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "runtimes".into(),
            label: "水车工坊".into(),
            opens: "/runtimes".into(),
            asset: "b_workshop".into(),
            pos: [3.8, 0.0, -5.0],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "log".into(),
            label: "频道电台塔".into(),
            opens: "panel:log".into(),
            asset: "b_radio_kiosk".into(),
            pos: [5.4, 0.0, -5.4],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "agents".into(),
            label: "档案厅".into(),
            opens: "/agents".into(),
            asset: "b_guild_hall".into(),
            pos: [3.8, 0.0, -2.0],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "warehouse".into(),
            label: "粮仓货栈".into(),
            opens: "panel:warehouse".into(),
            asset: "b_warehouse".into(),
            pos: [6.0, 0.0, 0.6],
            scale: 1.0,
            yaw_deg: 0.0,
        },
        BuildingSpec {
            id: "shop".into(),
            label: "水岸市集".into(),
            opens: "panel:shop".into(),
            asset: "b_stall".into(),
            pos: [3.8, 0.0, 0.8],
            scale: 1.0,
            yaw_deg: 0.0,
        },
    ];

    let props = vec![
        PropSpec {
            asset: "p_bridge".into(),
            pos: [2.1, 0.0, -0.3],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: false,
        },
        PropSpec {
            asset: "p_boat".into(),
            pos: [3.6, 0.0, 2.2],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: true,
        },
        PropSpec {
            asset: "p_lantern".into(),
            pos: [-1.5, 0.0, -3.2],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: true,
        },
        PropSpec {
            asset: "p_lantern".into(),
            pos: [0.8, 0.0, -3.2],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: true,
        },
        PropSpec {
            asset: "p_lantern".into(),
            pos: [1.4, 0.0, 1.4],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: true,
        },
        PropSpec {
            asset: "p_blossom".into(),
            pos: [-6.4, 0.0, -3.8],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: false,
        },
        PropSpec {
            asset: "p_willow".into(),
            pos: [5.6, 0.0, -3.2],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: false,
        },
        PropSpec {
            asset: "p_bamboo".into(),
            pos: [-1.9, 0.0, -5.6],
            scale: 1.0,
            yaw_deg: 0.0,
            is_lamp: false,
        },
    ];

    let helpers = vec![
        HelperSpec {
            id: "orchestrator".into(),
            name: "主助手".into(),
            role: "统筹派活".into(),
            asset: "h_orchestrator".into(),
            home_plot: 0,
            default_spot: "manager".into(),
            pos: [-0.8, 0.0, -3.3],
            scale: 1.0,
        },
        HelperSpec {
            id: "coder".into(),
            name: "Claude".into(),
            role: "主程耕作".into(),
            asset: "h_coder".into(),
            home_plot: 0,
            default_spot: "taskBoard".into(),
            pos: [-5.3, 0.0, -1.6],
            scale: 1.0,
        },
        HelperSpec {
            id: "architect".into(),
            name: "Codex".into(),
            role: "架构工坊".into(),
            asset: "h_architect".into(),
            home_plot: 2,
            default_spot: "runtimes".into(),
            pos: [3.2, 0.0, -3.5],
            scale: 1.0,
        },
        HelperSpec {
            id: "reviewer".into(),
            name: "Gemini".into(),
            role: "验收评审".into(),
            asset: "h_reviewer".into(),
            home_plot: 1,
            default_spot: "skills".into(),
            pos: [-3.6, 0.0, -1.6],
            scale: 1.0,
        },
        HelperSpec {
            id: "tester".into(),
            name: "测试帮工".into(),
            role: "门禁巡检".into(),
            asset: "h_tester".into(),
            home_plot: 3,
            default_spot: "log".into(),
            pos: [-4.5, 0.0, 0.2],
            scale: 1.0,
        },
        HelperSpec {
            id: "designer".into(),
            name: "造景帮工".into(),
            role: "农庄造景".into(),
            asset: "h_designer".into(),
            home_plot: 4,
            default_spot: "shop".into(),
            pos: [1.6, 0.0, -0.3],
            scale: 1.0,
        },
    ];

    SceneSpec {
        plots,
        buildings,
        props,
        helpers,
    }
}
