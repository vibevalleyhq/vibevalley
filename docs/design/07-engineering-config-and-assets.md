# 第七篇：工程架构、跨平台接口与 Papertrails 资产管线

工作台与原生界面依托四大基座：`nsh` 运行时适配、桌面跨语言桥接、Papertrails 单源资产同步链与多密级视觉验收管线。

## 7.1 `nsh` 适配与桌面桥接

共享原语清单见 [primitives.md](docs/reference/primitives.md)。

| 模块 | 文件 | 机制 |
| --- | --- | --- |
| Solid 2 兼容层 | `apps/mac/ui/infra/solid.ts` | `nsh` 不直接打入 `solid-js`，基于原生 `signal`/`computed`/`effect`/`context` 实现 `createSignal`/`createMemo`/`createEffect`（含 `{ defer: true }`）/`onSettled`/`createContext`/`useContext`；`equals: false` 以 `{ v }` 盒绕过 `Object.is` |
| 运行时垫片与双入口嵌入 | `apps/mac/ui/infra/polyfill.ts`、`apps/mac/build.rs` | `polyfill.ts` 补齐 Web 缺口；`build.rs` 寻址 `.tools/bin/nsh`（或 `NSH_BIN`/`PATH`）构建 `App.tsx`（`ui/build`）与 `ShellApp.tsx`（`ui/build-shell`）及 `capabilities.json`；Debug 磁盘热读，Release 或 `VIBEVALLEY_EMBED_UI` 走 `nsh build --release` 仅嵌入 `bundle.nshc`（`bundle.js` 置 0 字节），`apps/mac/src/hosted/mod.rs` 按 `is_workbench_view` 惰性缓存 |
| 传输桥与宿主能力 | `apps/mac/ui/infra/{transport,bridged,host}.ts` | `Transport` 解耦环境；`bridged.ts` 提供 `call(op, payload)`（经 `packages/protocol/src/client.ts` 解包 `Envelope`）、`slice(kind, listener)`（监听 `host.on("frame:slice:<kind>")` 回发 `applied`）、`live(listener)` 与 `subscribe(name, payload, on, ended)`；`host.ts` 按 `host.available() && host.params.view !== undefined` 切 `desktop`/`browser`，暴露 `commandLine`/`notify`/`tray`/`theme`/`locale`/`reveal`/`opening` 与 `update`（`watch`/`check`/`install`） |

## 7.2 Papertrails 资产同步管线

原始素材与脚本位于同级仓 `vibevalley-assets`（规范见 `vibevalley-assets/docs/PAPERCRAFT_QUALITY.md`），`bash design/sync-assets.sh --all` 编译并同步成品：

| 门类 | 源与脚本 | 产出与消费 |
| --- | --- | --- |
| 3D 纸雕 `diorama` | `vibevalley-assets` + `design/diorama.sh` | `assets/diorama/`（`manifest.json`/`meshes.bin`/`lights.json`/`foley.json`/`print/`/`stock/`），6 张 1024px 材质合为 `3072 × 2048 BC1` 图集，整包预算 `16 MiB` |
| 品牌与开场画 | `render_brand.swift` + `scripts/gen/mac-branding.ts` + `design/sync-assets.sh` | `apps/mac/resources/{appicon-*.png,icon*.icns}`、`assets/icons/app-{32,64,256}.png`、`assets/brand/{opening-*.webp,tray-*.png}` |
| DMG 背景 | 手工图 `apps/mac/resources/dmg-background.png` | 照 `scripts/release/dmg-layout.ts`：`1360×880`、`144 DPI`，图标与标签位留白，`scripts/release/package-platform.test.ts` 校验 |
| 官网首图与切片 | `render_shots --mode publication`、`build_tile_kit.py`、`pack_all.sh` | 四时段横竖构图，见 [官网素材](apps/site/README.md) |
| 头像与引擎徽标 | `build_avatars.py`/`build_engines.py` + `design/sync-assets.sh` | `assets/avatars/`（14 角色/8 物种/6 助手/用户）、`assets/engines/`（10 引擎 + 3 连接器）；`apps/mac/ui/design/art.ts` 经 `host.assetsDir` 拼 `file://` URL |
| 工作台线条图标 | `crates/rich/src/icon.rs`、`apps/mac/ui/design/icons.ts`、`scripts/gen/icons.ts` | 97 枚 `reicon` 下沉 `VvIcon`（`OnceLock<Vec<Path>>`）；TS 留 `IconName`/`actionIcon`/`<Icon name>`，非 GPUI 走 `iconPaths.gen.ts` |
| 多端令牌与护栏 | `design/tokens.json`、`scripts/gen/tokens.ts`、`v/ward/src/ts_guard.rs` | 生成 `theme.json`/`nsh.json`/`theme_tokens.rs`/`global.css`；`ward guard` 扫描 `apps/mac/ui/{app,features,design,workspace}` |

## 7.3 多密级测试场景与自动化验收管线

- **6 档密级生成器（`crates/core/src/scenario.rs`）**：用真实 `Core::apply`/`reduce` 驱动 `ScenarioBuilder`（固定 `SCENARIO_NOW`）构造 `Density` 6 档（`Empty`/`Minimal`/`Typical`/`Dense`/`Extreme`/`Edge`），产出与生产同源的 `status`/`stage`/`moves`/`inbox`/`phaseText`/`view.plots`。
- **单测、截图与报告**：`scripts/audit/mac-tests.ts` 并发跑 `.tools/bin/nsh test`（`interactions`/`components`/`scenarios`/`theme`/`workspace/workspace` `.test.tsx`）；`vp run ui:gallery`（`scripts/audit/ui-gallery.ts`）输出 Light/Dark/窄窗真实截图并校验 `dump.json` 零报错；Rust 单测验 `apps/mac/src/diorama/` 与 `vibevalley-diorama`，`apps/mac/src/debug/executor/` 转储运行态与 `diorama` 遥测；`scripts/audit/ui-report.ts` 汇总测试、6+1（含 `en`）密级覆盖与画廊至离线 HTML（默认 `/tmp/vv-ui-report`）。
