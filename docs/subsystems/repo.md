# 仓库

仓库（`Repo`）是 `$VIBEVALLEY_WORK_ROOT/repos/` 下的 git 仓库。`crates/work/src/repo/` 管新建与克隆、目录发现、只读差异、统计与 `gh` 检测；git 调用经 `vibevalley-git` 执行系统 `git`。服务端不创建、合并或清理工单 worktree 与分支，由 Agent 自治管理；PR/MR 见 [PR 与分支发布](docs/subsystems/pull.md)。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `repos/` 与全局 `AGENTS.md`、新建/克隆、目录解析、只读差异（`diff_dir_async`）、`gh` 权限缓存、语言/提交统计（`vibevalley-files`）、`crates/git` 封装与 `Publisher` 门禁 | `work_root`（[设置和配置](docs/subsystems/setting.md#模型和不变量)）、工单交付（[工单](docs/subsystems/issue.md#完成和交付)）、分支/worktree 自治（Agent）、会话并发（[帮工](docs/subsystems/session.md)）、PR 轮询（[PR 与分支发布](docs/subsystems/pull.md)）、界面渲染（[客户端](docs/subsystems/app.md)、[农场的皮](docs/subsystems/farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/work/src/repo/{mod.rs,local.rs,publish.rs,github.rs,stats.rs}`、`crates/files/src/loc.rs` | `repo.*`/`github.*` 新建克隆、只读 diff、并行代码行与语言统计（跳过二进制/忽略/锁文件）、`gh` 检测与 `Publisher` |
| `crates/git/src/{read.rs,cmd.rs,repo.rs}` | `read.rs` 纯 Rust 无子进程只读；`cmd.rs` 封装 `tokio::process::Command`（`kill_on_drop(true)` + 5 项环境护栏）；供 `repo/` 与桌面 Git 侧栏（`apps/mac/crates/workspace`）共用 |

接口见 [capabilities.md](docs/reference/capabilities.md)（`repo.*`、`github.*`、`issue.diff.get`）。

## 模型和不变量

- **直接子目录与 `repo` 可选提示**：位于 `repos/<名字>`（字母/数字/`-`/`_`/`.`，≤ 64 字符），不应经符号链接跳出。服务端不建 `worktrees/` 与 `vibevalley/issue-<号>` 分支、不代写提交；Agent 自行原地工作或 `git worktree add` 并回写 `DeliveryReceipt`。
- **新建/克隆、只读差异与 `gh` 缓存**：`repo.create` 加锁排他建目录，无地址初始化首提交，有地址仅接受 `https://github.com/<owner>/<repo>`（已登录用 `gh repo clone`，否则非交互 `git clone`，3 分钟超时，失败清残留）。`Repo::diff_dir_async` 只读工作区状态与补丁；开机与 `github.refresh` 缓存 `gh` 登录及 `origin` 写权限。

## 为什么这样

- **控制面退出 Git/Worktree 保姆层（`#36`、`#118`）**：消除本地合并冲突与锁死，支持无目录会话；后台缓存权限避免阻塞看板。
- **纯 Rust 只读 + 系统 `git` 异步写（不引入 `gix`）**：避免依赖膨胀及 hooks/filter/GPG 语义漂移；`cmd.rs` 剥离 8 个 `REPO_OVERRIDES` 环境变量、固定 `--no-pager -c core.quotepath=off -c color.ui=never`/`LC_ALL=C`/`GIT_TERMINAL_PROMPT=0`/只读 `GIT_OPTIONAL_LOCKS=0` 并统一 `GitError`，`NoRawGitCommand` 禁止在 `crates/git` 外直呼 `Command::new("git")`。
- **验证**：`crates/git/src/tests.rs`、`crates/server/tests/{issue_board,publish}.rs`、`apps/mac/ui/app/scenarios.test.tsx`。
