---
name: vv-pr
description: 在 VibeValley 开、改、合 PR：同批改动合一个 PR、分支与 worktree 自治、英文标题与正文规范、本地校验与 squash 合并。
---

# 开、改、合 PR

完整开发与发版约定见 [分支、提交和 PR](../../../docs/development.md#分支提交和-pr)。

## 1. 同批合一个 PR

- 同一批相关修复、简化、测试与文档默认合在一个 PR，用多个清晰逻辑提交帮助评审；仅当用户明确要求或发布/回滚隔离必要时才拆。
- 已有多个未合并 PR 需收拢时，在最新 `origin/main` 重跑验证后合入汇总 PR，链接并关闭旧 PR。

## 2. 分支与 Worktree

- 从最新 `origin/main` 切分支：`git fetch origin && git switch -c <类>/<主题> origin/main`（`<类>` 为 `feat|fix|docs|chore|refactor|test`，主题用小写英文连字符）。
- 主工作区脏或并行开发时用 `git worktree add <路径> -b <类>/<主题> origin/main`，不用 `git stash`；新 worktree 先跑 `.vibevalley/setup`。

## 3. 标题与正文（英文，即 squash 后的提交说明）

- **标题**：≤ 100 字符、现在时、不带句号，写**合入后的行为**（界面中文词用「」，代码用反引号），不写空泛过程词。
- **文风**：遵循 [writing.md](../../../docs/style/writing.md)（主动语态、精确机制与数字）；不带 agent 署名，不贴密钥或隐私数据。
- **分段**（见 [PR 模板](../../../.github/pull_request_template.md)）：
  - `## What changed`：旧行为 → 新行为与原因，链 `#NN` 或子系统文档。
  - `## Changelog`：按 `### Added` / `### Changed` / `### Fixed` / `### Removed` 列出对外/契约变化。
  - `## Checks`：实跑命令与输出（接口/页面附 [vv-acceptance](../vv-acceptance/SKILL.md) 证据）。
  - `## Not verified`：未验项与原因；全验完写 `None.`。

## 4. 校验、开 PR 与合并

1. 推送前运行本地全套门禁：

   ```bash
   just check
   go run ./cmd/ward docs
   just build
   just island-test
   ```

   涉及并发或存储改动时补跑 `just race`（`CGO_ENABLED=1 go test -race ./...`）。

2. 推送并用 `--body-file` 开 PR：

   ```bash
   git push -u origin <分支>
   gh pr create --base main --head <分支> --title "<标题>" --body-file <正文文件>
   ```

3. 等待全部 CI job 绿灯（`gh pr checks <号> --watch`）。
4. 用户确认后执行 `gh pr merge <号> --squash`，并清理本地分支与 worktree。
