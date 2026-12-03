---
name: vv-pr
description: 在 VibeValley 开、改、合 PR：同批改动合一个 PR、分支与 worktree 自治、英文标题与正文规范、本地校验与 squash 合并。
---

# 开、改、合 PR

格式硬规矩由 `scripts/docs/commit-msg.ts`（commit-msg hook 与 CI）校验，完整约定见 [分支、提交和 PR](docs/development.md#分支提交和-pr)。

## 1. 同批合一个 PR

- 同一批相关修复、简化、测试与文档默认合在一个 PR，用多个清晰逻辑提交帮助评审；仅当用户明确要求或发布/回滚隔离必要时才拆。
- 已有多个未合并 PR 需收拢时，在最新 `origin/main` 重跑验证后合入汇总 PR，链接并关闭旧 PR。

## 2. 分支、Worktree 与交付凭据

- 从最新 `origin/main` 切分支：`git fetch origin && git switch -c <类>/<主题> origin/main`（`<类>` 为 `feat|fix|docs|chore|refactor|test`，主题用小写英文连字符）。
- 主工作区脏或并行开发时用 `git worktree add <路径> -b <类>/<主题> origin/main`，不用 `git stash`。
- 交付后通过 MCP（`issue_report` / `issue_update`）把结构化 `deliveryReceipt`（`pull_request` 或 `commit`）写回对应工单。

## 3. 标题与正文（英文，即 squash 后的提交说明）

- **标题**：≤ 100 字符、现在时、不带句号，写**合入后的行为**（界面中文词用「」，代码用反引号），不写过程动作（`Fix bug in ...`）。
- **文风**：遵循 [writing.md](docs/style/writing.md)（主动语态、精确机制与数字）；禁用 AI 套词、空泛隐喻、装饰性 emoji 与过程流水账，不带 agent 署名，不贴密钥或隐私数据。
- **分段**：
  - `## What changed`：逐条写旧行为 → 新行为与原因，链 `#NN` 或子系统文档；看过决定不改的附一句理由。
  - `## Changelog`：按 `### Added` / `### Changed` / `### Fixed` / `### Removed` 列出对外/用户/契约变化（附 `#NN`）。
  - `## Checks`：实跑命令与结果（`fix/` 须附修前失败的 `regression:` 测试输出；接口/页面附 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 证据）。
  - `## Not verified`：未验项与原因；全验完写 `None.`。
  - `## Regression`（按需）：改/删 `regression: ` 测试或 `fix/` 未补回归测试时逐项说明（由 `scripts/release/regression.ts` 查）。

## 4. 开、等、合

1. 推送前跑最窄检查、文档改动跑 `just check --only docs`、新加注释照 [vv-comments](.agents/skills/vv-comments/SKILL.md) 复核；用 `--body-file` 开 PR：

   ```bash
   git push -u origin <分支>
   gh pr create --base main --head <分支> --title "<标题>" --body-file <正文文件>
   ```

2. 等 CI（`gh pr checks <号> --watch`）。**CI 仅跑 Linux，不编 Rust 与 macOS 页面**：动了 `crates/`、`apps/mac/`、`Cargo.*`、`packages/protocol` 或 SQL，合前必在最新提交本机跑 `cargo test -p <crate>` 与 `just pr`（发版或 S0 契约大改跑 `just release-check`）并写入 `## Checks`。
3. 改过标题或正文后，合前本机复检一次：

   ```bash
   gh pr view <号> --json title,body,headRefName > /tmp/pr.json
   vpx scripts/docs/commit-msg.ts --title "$(jq -r .title /tmp/pr.json)"
   vpx scripts/docs/commit-msg.ts --body "$(jq -r .body /tmp/pr.json)"
   vpx scripts/docs/commit-msg.ts --branch "$(jq -r .headRefName /tmp/pr.json)"
   vpx scripts/release/regression.ts --base origin/main --branch "$(jq -r .headRefName /tmp/pr.json)" --body "$(jq -r .body /tmp/pr.json)"
   ```

4. 用户确认后执行 `gh pr merge <号> --squash`，并清理本地分支与 worktree。
