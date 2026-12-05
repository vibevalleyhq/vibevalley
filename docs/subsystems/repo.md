# 仓库

仓库（`Repo`）是 `$VIBEVALLEY_WORK_ROOT/repos/` 下的 git 仓库。`crates/work/src/repo/` 管新建/克隆、目录发现、只读 diff、代码统计与 `gh` 权限检测；服务端不代管工单分支或 worktree，由 Agent 自治。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `repos/` 目录发现、新建/克隆、只读 diff、`gh` 权限缓存、语言/提交统计与 `v/core/src/git` 命令封装 | `work_root` 配置（[设置](docs/subsystems/setting.md#模型和不变量)）、工单交付（[工单](docs/subsystems/issue.md#完成和交付)）、分支/worktree 自治（Agent）、PR 轮询（[PR 与分支发布](docs/subsystems/pull.md)） |

## 在哪

`crates/work/src/repo/`（`repo.*`/`github.*` 与 `Publisher`）、`crates/files/src/loc.rs`（语言与行数统计）、`v/core/src/git/`（纯 Rust 只读 + 系统 `git` 异步命令封装）。接口见 [capabilities.md](docs/reference/capabilities.md)。

## 模型和不变量

- **直接子目录与 `repo` 可选提示**：位于 `repos/<名字>`（≤ 64 字符），禁止符号链接跳出；服务端不建工单分支或 worktree，Agent 自行工作并回写 `DeliveryReceipt`。
- **新建/克隆与只读差异**：`repo.create` 加锁排他建目录，远端仅接受 `https://github.com/<owner>/<repo>`（3 分钟超时，失败清残留）；开机与 `github.refresh` 缓存 `gh` 写权限。
- **全仓禁裸调 `git`**：`v/core/src/git/` 外禁止直呼 `Command::new("git")`（`NoRawGitCommand` 棘轮）；命令封装统一剥离 `REPO_OVERRIDES` 环境变量、`kill_on_drop(true)`、禁交互提示与只读 `GIT_OPTIONAL_LOCKS=0`。

## 为什么这样

- **控制面退出 Git 保姆层（`#36`、`#118`）**：消除本地合并冲突与锁死，原生支持无目录会话。
- **纯 Rust 只读 + 系统 `git` 写（不引入 `gix`）**：避免依赖膨胀及 hooks/GPG 语义漂移。

## 怎么验证

- `cargo test -p v-core`、`cargo test -p vibevalley-server --test issue_board --test publish`。
