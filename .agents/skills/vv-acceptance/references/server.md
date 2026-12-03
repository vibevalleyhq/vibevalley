# 验收服务端

[验收](.agents/skills/vv-acceptance/SKILL.md)分册：在隔离沙箱调接口、核对 6 路域切片（`/api/v1/slice/{name}`：`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`），并用 CLI 跑通工单派发、交回与完成。

## 什么时候用

- 改了 `crates/server`（模块、路由、[app.rs](crates/server/src/app.rs)、[main.rs](crates/server/src/main.rs)）、`crates/core`、`crates/cli` 或 `crates/protocol`。
- 默认带 `--scripted-helper`（`VIBEVALLEY_TEST_RUNTIMES=1`，使用 [runtime.rs](crates/server/src/fake/runtime.rs) 的替身 `pi`）；调用真实 `claude`/`codex` 会消耗额度，须先获用户授权。

## 准备

1. `cargo test -p <受影响 crate>` 与 `just check --only rust`。
2. `cargo build -p vibevalley-server -p vibevalley-cli`（沙箱不自动重编）。
3. 改了接口或契约时先跑 `just gen`（或 `just gen-capabilities-check`）。

## 步骤

1. **接口与切片验收**：

   ```bash
   vpx scripts/release/verify-server.ts -- sh -c '
     "$VIBEVALLEY_VERIFY_CLI" state --slice board --json &&
     "$VIBEVALLEY_VERIFY_CLI" issue list --json
   '
   ```

2. **工单派发 → 交回 → 完成全链路**（带 `--scripted-helper`）：

   ```bash
   vpx scripts/release/verify-server.ts --scripted-helper -- sh -c '
     vv() { "$VIBEVALLEY_VERIFY_CLI" "$@"; }
     set -e
     vv issue create 写打卡并提交 --repo clock --agent docs
     vv issue status 1 todo
     vv issue show 1 --watch --timeout 60
     vv issue diff 1 --json
     vv issue status 1 done --dry-run --json
     vv issue status 1 done --json
     git -C "$(vv repo list --json | jq -r ".[0].path")" log --oneline main
   '
   ```

   被拒命令退出码为 3，stderr 末行输出含 `next` 的 JSON；断言失败分支用 `|| true` 接住检查。
3. **真实帮工 MCP（仅获授权时）**：先跑 `cargo test -p vibevalley-server --test session --test mcp`；去掉 `--scripted-helper`，用 `env -u OAR_SUBAGENT_DEPTH vpx scripts/release/verify-server.ts -- sh <脚本>` 验真农机调 `vibevalley` MCP（`session_list` → `issue_report`）及非法 Bearer 请求 `POST /mcp` 返回鉴权错误且不回显凭证。

## 证据

`command.stdout.log` 的关键 JSON、`ready.json`、`health.json`、`result.json`（`code: 0`、`stopped: true`）；涉及页面时补跑 [app.md](.agents/skills/vv-acceptance/references/app.md)。

## 出错时

- **派活被拒或帮工不动**：漏传 `--scripted-helper`，或标题未命中 [runtime.rs](crates/server/src/fake/runtime.rs) 关键词。
- **行为仍是旧的**：未重跑 `cargo build -p vibevalley-server -p vibevalley-cli` 或 `CARGO_TARGET_DIR` 不一致。

## 收拾

沙箱自动停进程并删除临时目录，无额外清理。
