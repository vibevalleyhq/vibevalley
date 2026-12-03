---
name: vv-arch-loop
description: 用确定性静态分析驱动 VibeValley 跨模块架构重构闭环（诊断 → 分诊 → 修复 → 验证 → 棘轮）。适合交互式/多 worker 拆大文件、清锁热点、消 DAG 环与并发债；无人值守巡检用 vv-patrol。
---

# 分析器驱动架构重构闭环

与 [vv-governance](.agents/skills/vv-governance/SKILL.md)（防线判据）和 [vv-patrol](.agents/skills/vv-patrol/SKILL.md)（无人值守串行巡检）分工：本 skill 面向交互式跨模块重构，全部靶子来自分析器读数，改完同批锁紧棘轮。

## 1. 诊断（Diagnose）

```bash
cargo xtask diagnose --json                         # 模块健康度、>800 行热点与处方式违例
cargo xtask arch-audit --report-locks               # 锁分布与扁平服务端红线
cargo xtask ssot --dupes --json                     # Rust <-> TS SSOT 漂移与跨文件克隆
cargo clippy --workspace --all-targets -- -D warnings
just deadcode                                       # TS 死代码与未用导出
```

精确调用图与暴露面用 `cargo xtask trace`、`cargo xtask map --surface` 与 `rust-analyzer`，不靠字符串盲搜。

## 2. 分诊（Triage）

严禁把**系统性平面**与**局部单点**混进同一次修改：
1. **先打穿平面**：依赖环（`server-domain-dag`）、越界导入（`no-gateway-reverse-import`、`no-sea-orm-outside-service`）、并发债（`block_on` / 裸线程 / `std::fs::`）、`Value` 泄漏与延迟绑定钩子。
2. **再清局部单点**：`oversized_files`（> 800 非测试行）、低 `depth_ratio` 浅封装、高耦合模块与单域 `lock-hotspot`。
3. **互斥文件归属**：并行 worker 领取互不重叠的文件或顶层模块；`lib.rs`、`router.rs`、`app.rs` 等公共入口由单集成者收口。

## 3. 修复（Fix）

- 机械跨文件改名/删导出用 `rust-analyzer`、TS 语言服务、`vpx knip --fix --fix-type exports,types` 或 `/tmp` 临时脚本（先单文件试跑）。
- 语义重构独立提交，不夹带功能变更；优先收窄 `pub` 表面做深模块，不为了压行数切碎文件；旧路与兼容层同批删净。

## 4. 验证（Verify）

迭代用 `just check` / `just resume`（禁并发 `cargo`），合批前跑齐对应门禁：

```bash
just rust-fmt && just check --only audit && just rust-clippy
just rust-tests                                     # 涉及并发内核补跑 just rust-loom
cargo test -p vibevalley-server --features postgres # 触及 db/entity/migration/service 时必跑
```

触及接口、服务、页面或纸雕场景，按 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 实机取证。

## 5. 棘轮（Ratchet）

验证全绿后同批锁死新水位，不留到下个 PR：
1. 重跑 `cargo xtask diagnose --json` 核对违例与热点下降。
2. 下调 `xtask/src/arch_audit.rs` 与 `xtask/src/ratchets.rs` 只降不升天花板到最新实测值。
3. 危险 API 归零后，立即在根目录 `clippy.toml` 的 `disallowed-methods` / `disallowed-types` 启用禁令并过全仓 clippy。
4. 补一条 `xtask` 或回归单测钉住新不变量。
