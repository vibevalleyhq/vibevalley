---
name: vv-acceptance
description: 改完 VibeValley 接口、服务、表结构、开机流程、页面、纸雕场景或媒体链路后，在隔离真实程序上跑验收并取证（服务端 CLI、VDP 截图、媒体沙箱）。纯函数/单测已覆盖改动、纯注释或文档改动不适用。
---

# 实机验收

单测过不等于真实程序能跑通；汇报「做完了」或填 PR `## Checks` 前，按改动范围选对应分册在隔离程序上取证。

## 什么时候用

| 改了什么 | 读哪份分册 | 证明什么 |
|---|---|---|
| `crates/server`、`crates/core`、`crates/cli`、`crates/protocol` 接口、表结构或启动流程 | [server.md](.agents/skills/vv-acceptance/references/server.md) | 隔离服务端启动正常，接口、`/api/v1/slice/{name}` 与工单流转生效 |
| `apps/mac/ui`、`apps/mac/src`、`assets` 画面、组件、令牌或纸雕场景 | [app.md](.agents/skills/vv-acceptance/references/app.md) | 隔离原生应用启动正常，浅/深双主题与窄窗截图无回归 |
| `crates/media`、生图/语音协议、下载与素材库 | [media.md](.agents/skills/vv-acceptance/references/media.md) | 生成、落盘、发布与 Note 引用接通，费用与边界不破 |

多块改动读多份；只改纯函数（已有单测）、注释或文档时跳过。**连网或计费调用（真模型、真厂商、真实帮工 CLI）须先获用户授权**；未授权只跑离线部分并明写未验项。默认派活使用 `--scripted-helper`。

## 准备

1. 跑最窄门禁：Rust 跑 `cargo test -p <crate>` + `just check --only rust`（改契约加 `just gen-protocol-check`）；UI 跑 `just check --only mac`。
2. 改了服务端或命令行时重新构建：`cargo build -p vibevalley-server -p vibevalley-cli`（沙箱直接启动产物，不自动重编）。
3. 补齐目标分册「准备」中的前置项。

## 步骤

按四阶证据推进：1. 核对工单/文档目标 → 2. 存活与连通（进程启动 + `200`/退出码 `0`）→ 3. 真实输入后断言 `/api/v1/slice/{name}` 或接口 JSON 不变量 → 4. UI 改动用 `just vdp <场景> --ui-only` 做前后截图对比。

- **服务端与媒体沙箱**（在仓库根执行）：

  ```bash
  vpx scripts/release/verify-server.ts [--scripted-helper] -- <子命令>
  ```

  脚本以隔离临时目录、空闲回环端口和无密钥环境起 `target/debug/vibevalley-server`（可用 `VIBEVALLEY_SERVER_BIN` 覆盖），向子命令注入 `VIBEVALLEY_SERVER` 与 `VIBEVALLEY_VERIFY_CLI`。
- **UI 工单 before/after 证据**：改前跑 `just vdp <场景> --ui-only --out /tmp/vv-vdp-before`，改后同场景同 `--label` 跑 `--out /tmp/vv-vdp-after`，用 `vibevalley issue evidence <工单号> <行id> before|after <png> --label <标签>`（或 MCP `vv_issue_evidence`）挂入验收表。
- 读脚本输出的证据目录（`command.stdout.log`、`command.stderr.log`、`server.stdout.log`、`server.stderr.log`、`result.json`）；仅 `health.json` 通过不算验收。

## 证据

汇报须附：执行命令、证据目录、`result.json`（`code: 0`、`stopped: true`）、分册要求的 JSON 或截图，以及日志异常结论。

## 出错时

- **启动失败/超时**：看 `server.stderr.log`（产物缺失、迁移错、端口冲突）。
- **子命令非零退出**：看 `command.stderr.log` 与 `command.stdout.log`。
- **清理失败**：查 `result.json` 的 `cleanupErrors`；`stopped: false` 时手动清残余进程与目录。
- **行为仍是旧的**：确认已重新 `cargo build` 或 `just check --only mac`。

## 收拾

沙箱自动停进程并清理临时 `home`/`work`，证据目录交付后可删；截图不进 git。

## 分册防腐巡检

大重构后巡检分册是否漂移时，**只改 `.agents/skills/vv-acceptance/` 与验收脚本，不改业务代码**：先对照源码入口/CLI/切片字段/VDP 场景，再实跑隔离服务端与 VDP；文档漂移修分册、脚本缺口修脚本、真产品回归只报复现证据，最终诚实回报 `clean`、`changed` 或 `blocked`。
