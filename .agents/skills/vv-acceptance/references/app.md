# 验收应用

[验收](.agents/skills/vv-acceptance/SKILL.md)分册：在隔离原生应用（`apps/mac`）上经 VDP 驱动页面与 3D 纸雕场景，输出浅/深双主题 PNG、`manifest.json` 与 `index.html`（支持锁屏无头运行）。底层命令以 `crates/protocol/src/vdp.rs` 与 `apps/mac/src/debug/executor/` 为准。

## 什么时候用

- 改了 `apps/mac/ui`、`apps/mac/src`、`assets` 或影响界面渲染的契约字段。
- 纯函数或纸雕映射规则且单测已覆盖的改动，跑单测即可。

## 准备

1. `just nsh-install`（首次）与 `just check --only mac`（检查并打出 `apps/mac/ui/build/`）。
2. 改了 Rust 外壳或纸雕时执行 `cargo build -p vibevalley-mac --features shot`（不带 `shot` 无法截 Metal 帧）。
3. 仅改 TSX 只需重跑第 1 步（配合 `--ui-only` 免编 Rust）。

## 步骤

### 1. 默认：固定 VDP 场景一键采图（`just vdp` / `vp run vdp`）

内置场景在 `scripts/vdp/scenarios/`（`note` / `issues` / `chat` / `library` / `dashboard` / `settings`），禁止每轮从零手搓一次性脚本：

```bash
vp run vdp --list                                     # 列出全部场景
just vdp note --ui-only --out /tmp/vv-vdp-note        # 纯改 UI（~3s nsh build，免编 Rust）
vp run vdp all --skip-build --out /tmp/vv-vdp-all     # 连续扫全套核心场景
vp run vdp note --attach /tmp/vv-sandbox --out /tmp/r # 复连已启动隔离沙箱
vp run vdp leaks --skip-build --out /tmp/vv-vdp-leaks # 13 页内存泄漏基准（~5 分钟，all 不含）
vp run vdp note --skip-build --memory-trace           # 逐 DSL 步骤采内存定位涨幅
```

- **内存判据**：沙箱模式通过 macOS `footprint` 将 `memory.{startMB,endMB,peakMB,overBudget}` 与 `scenarios[].{memoryEndMB,leaks,memoryTrace}` 写入 `manifest.json`。改了挂载、卸载、订阅或缓存时必跑 `leaks`（默认每访问阈值 2 MB，超标记 `LEAKING`）；涨幅异常加 `--memory-trace` 定位最大 12 步。
- **静态场景矩阵**：需要一键跑完 `mac-tests` 并生成 Light/Dark + 窄窗汇总画廊时跑 `vp run ui:gallery -- --out /tmp/vv-app-gallery`。

### 2. 低层手动驱动（仅排查未覆盖场景或底层壳交互时）

以临时目录隔离启动应用，再用 `vibevalley debug`（`state`/`navigate`/`ui-tree`/`screenshot`/`server-rpc`）或 VDP 回环门驱动：

```bash
mkdir -p /tmp/vv-app/home /tmp/vv-app/work
VIBEVALLEY_ASSETS="$PWD/assets" VIBEVALLEY_DIORAMA_DIST="$PWD/assets/diorama" \
VIBEVALLEY_HOME=/tmp/vv-app/home VIBEVALLEY_WORK_ROOT=/tmp/vv-app/work \
VIBEVALLEY_STORE=/tmp/vv-app/state.db VIBEVALLEY_NO_OPENING=1 VIBEVALLEY_DEBUG_PORT=0 \
  target/debug/vibevalley-mac 2> /tmp/vv-app/app.log
```

无服务端场景可加 `VIBEVALLEY_FAKE_SERVER=crates/server/fixtures/farm`；真服务端场景另开终端带同一 `VIBEVALLEY_HOME` 用 `target/debug/vibevalley` 造数据。

## 证据

- 运行命令、输出目录、`manifest.json`（零 Error 断言通过）与浅/深双主题截图（改布局时补窄窗图）。
- 切主题须肉眼核对画面真实变色；打开农场后缩窄窗口须核对 `vibevalley debug state --json` 中 `diorama.kind` 仍为 `farm` 且 `hosted` 错误为空。
- 跑 `leaks` 时附每页 `mbPerVisit`。

## 出错时

- **包未打出**：确认已跑 `just check --only mac` 或 `just mac-build-app`。
- **`shot` 无文件**：构建漏 `--features shot` 或目标目录不存在；查 `app.log`。
- **页面空白/一直加载**：用 `vibevalley debug state --json` 查视图是否收到 `state` 帧，再查 `app.log`。
- **纸雕窗格空白**：检查 `VIBEVALLEY_ASSETS` 与 Papertrails 同步产物（[开发指南](docs/development.md#素材音效和官网)）。

## 收拾

退出应用并删除 `/tmp/vv-*` 临时目录；截图不进 git。

## 打包和更新

1. 打包双版本：`vp run package:mac --version 0.0.1 --out /tmp/vv-package-old` 与 `vp run package:mac --version 0.0.2 --out /tmp/vv-package-new --skip-build`（默认 ad-hoc 签名；正式发布传 `--sign` 与 `--notary-profile`）。
2. 自动更新验收：`vp run update-check --from /tmp/vv-package-old/VibeValley.app --to /tmp/vv-package-new/release.json`，核对 `result.json` 中 `ok`、`restarted`、`serverHealthy`、`signatureVerified` 全为 true，且升级前后项目/工单/提交数据保留。
3. 验签：`codesign --verify --deep --strict <VibeValley.app>`，确认输出含 `.app`、`.dmg`、`.zip`、`release.json`。

专项发版验收脚本（均在隔离临时目录运行，不碰 `/Applications`）：

| 脚本 | 验收内容 |
|---|---|
| `vpx scripts/release/verify-workspace-store.ts target/debug/vibevalley-mac` | 宿主项目加载、终端恢复与 SQLite 并发写 |
| `vpx scripts/release/verify-native-work.ts <VibeValley.app>` | 三张并行工单、中断恢复与人工试用（`--prepare-trial`） |
| `sh scripts/release/verify-presenter-webview.sh` | AppKit/GPUI WebView 演讲者视图翻页与讲稿回执 |
| `vpx scripts/release/verify-farm-dispatch.ts <VibeValley.app>` | 原生农场手机派工、CLI doctor、频道读写与定时任务 |
| `vpx scripts/release/verify-native-data.ts <旧.app> <新.app>` | 跨版本数据库升级、冷备份清单与回退验证 |
