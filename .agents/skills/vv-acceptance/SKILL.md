---
name: vv-acceptance
description: 改完 VibeValley 接口、服务、表结构、开机流程、桌面视图、像素农场或媒体链路后，在隔离真实程序上跑验收并取证（服务端 CLI、VDP 状态/截图、媒体沙箱）。纯函数/单测已覆盖改动、纯注释或文档改动不适用。
---

# 实机验收

单测过不等于真实程序能跑通；汇报「做完了」或填 PR `## Checks` 前，按改动范围选对应分册在隔离程序上取证。

## 什么时候用

| 改了什么 | 读哪份分册 | 证明什么 |
|---|---|---|
| `internal/server`、`internal/storesql`、`internal/core`、`internal/cli`、`internal/protocol` | [server.md](references/server.md) | 隔离服务端启动正常，接口、`/api/v1/slice/{name}` 与工单流转生效 |
| `internal/client`、`internal/desktop`、`internal/mobile`、`kit/ui`、`kit/pixel`、`apps/island`、`assets` | [app.md](references/app.md) | 隔离桌面端/模拟器启动正常，VDP 探测/状态/操作与打包签验无回归 |
| `internal/media`、附件/媒体接口与下载校验 | [media.md](references/media.md) | 上传、落盘、SSRF/大小边界与清理链路接通 |

多块改动读多份；只改纯函数（已有单测）、注释或文档时跳过。**连网或计费调用（真模型、真厂商、真实外部 CLI）须先获用户授权**；未授权只跑离线部分并明写未验项。

## 准备

1. 跑最窄门禁：`go test ./internal/<pkg>/...`、`just check`（改动灵动岛加 `just island-test`）。
2. 构建待验二进制：`just build`（产出纯 Go `CGO_ENABLED=0` 二进制）。
3. 补齐目标分册「准备」中的前置项。

## 步骤

按四阶证据推进：1. 核对工单/文档目标 → 2. 存活与连通（进程启动 + `/api/v1/health` 200 / `doctor` 退出码 `0`）→ 3. 真实输入后断言 `/api/v1/slice/{name}` 或接口 JSON 不变量 → 4. 桌面改动通过 `VIBEVALLEY_DEBUG_PORT=0` + `vibevalley-cli debug`（`discover`/`version`/`targets`/`state`/`call`）取证。

## 证据

汇报须附：执行命令、退出码、关键 JSON 输出或 VDP 状态摘要，以及日志异常结论；未验项明写于 `## Not verified`。

## 出错时

- **启动失败/端口冲突**：检查独立 `VIBEVALLEY_HOME` 与空闲端口 `VIBEVALLEY_PORT`，查看 `$VIBEVALLEY_HOME/logs/`。
- **行为仍是旧的**：确认已重新执行 `just build` 或 `just island-build`。

## 收拾

停止隔离启动的服务端/桌面进程，删除 `/tmp/vv-*` 临时目录；临时截图与日志不进 git。
