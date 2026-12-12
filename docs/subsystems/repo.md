# 项目与代码仓库

项目与代码仓库子系统将逻辑工作区与物理 Git 目录解耦：**逻辑项目（`Project`）** 是可关联 `0..N` 个仓库的一等跨库容器（`internal/server/svc/project`），**代码仓库（`Repository`）** 负责托管建库、外部本地目录安全挂载、技术栈与语言统计、隔离 `git worktree` 协作边界、本地差异/合并预检及提交活动统计（`internal/server/svc/repo`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Project` 多仓库分组 CRUD、`domain_kv` 持久化与零磁盘/Git IO 读路径 | 会话调度、并发槽位与远端运行机连接（[会话、队友与运行机](session.md)） |
| `<workRoot>/repos/` 托管建库、外部本地目录安全挂载/卸载（`repo.mount`/`repo.unmount`）与 5s 摘要缓存 | 工单状态机、定时触发与 GitHub PR / GitLab MR 轮询结清（[工单、定时与 PR 交付](issue.md)） |
| 技术栈模板识别、`pkg/vfs` 有界语言行数统计、提交活动（`repo.activity`）与 `gh`/Token 鉴权探测 | 桌面端窗口宿主与右侧文件树/Git 面板懒加载外壳（[客户端外壳](app.md)） |
| `pkg/core` 零 CGo 系统 `git` 安全封装、本地 `base...HEAD` 提交/差异检视、`merge-tree` 预检与 `git worktree` 隔离约定 | 全局工作根目录解析、数据库池与密钥存储（[核心状态](core.md)、[工程地基](foundation.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/project/` | 隔离逻辑项目服务（持久化于 `domain_kv` `project/registry`，纯内存读路径零磁盘与 Git IO） |
| `internal/server/svc/repo/` | 托管与挂载 Git 仓库发现、新建、挂载路径护栏、短 TTL 摘要缓存、语言/提交活动统计与 GitHub 鉴权状态 |
| `pkg/core/git.go`、`pkg/vfs/` | 无 CGo 系统 `git` 子进程封装（`--porcelain=v2 -z` 解析、环境净化、超时回收）、`RootedPath` 防逃逸与有界目录扫描 |
| `internal/server/svc/issue/inspect.go`、`gui/pages/projects/` | 本地分支 `base...HEAD` 提交日志与补丁切片检视，以及桌面端多仓库项目工作台 |

## 拓扑与 Git 边界

```mermaid
flowchart LR
  Proj["svc/project (Project -> 0..N Repo names, zero disk I/O)"] --> RepoSvc["svc/repo (5s TTL summary cache)"]
  RepoSvc --> Managed["Managed Dir (<workRoot>/repos/<name>)"]
  RepoSvc --> Mounted["Mounted External Path (symlink + sensitive-dir guard)"]
  Managed --> Git["pkg/core Git + pkg/vfs (porcelain-v2 / base...HEAD diff / merge-tree / activity)"]
  Mounted --> Git
  Git --> WT["Isolated git worktree (Agent-autonomous / ephemeral machine auto-clean)"]
```

## 模型和不变量

- **逻辑项目零 IO 读路径**：`Project` 独立持久化于 `domain_kv`（`project/registry`），关联规范化去重后的仓库名列表（支持 `0` 仓库纯方案/写作项目与多仓库全栈项目）；读取与切换项目绝不触发文件系统扫描或 `git` 子进程，桌面端右侧文件树与 Git 面板仅在展开可见时按需懒加载。
- **托管目录根锚定与外部挂载安全红线**：仓库名禁含 `/`、`\`、`.`、`..`，托管库经 `pkg/core.RootedPath` 严格限制在 `<workRoot>/repos/<name>` 内；外部挂载（`repo.mount`，持久化于 `domain_kv` `repo/mounted`）强制要求绝对实存目录，并对原路径与 `EvalSymlinks` 解析后的真实路径双重拦截文件系统根、系统目录（`/etc`、`/System`、`/Library`、`/usr`、`/bin`、`/sbin`、`/var`、`/proc`、`/sys`、`/dev`）、用户主目录根及凭证目录（`~/.ssh`、`~/.gnupg`、`~/.aws`、`~/.kube`、`~/.config`）。
- **短 TTL 摘要缓存与有界源码统计**：`repo.list` 通过读取 `.git/HEAD` 快取分支并维护 5 秒内存缓存（新建/挂载/卸载时立即失效），防止看板高频刷新引发磁盘风暴；`repo.languages` 经 `pkg/vfs.Walk` 自动跳过 `.git`/`node_modules`/`vendor`/`dist`/`target`/`.venv` 等目录，硬设单文件 ≤ 1 MiB、单库最多扫描 10,000 个常规文件。
- **隔离 `git worktree` 生命周期与无保姆合并**：服务端控制面不在后台强切用户当前检出分支或代做破坏性合并；多执行会话并发改动同一仓库时使用独立 `git worktree` 隔离工作目录与索引（远端运行机 `--ephemeral` 模式退出时自动清理关联 worktree），完成后通过 `DeliveryReceipt` 回报分支与提交，保持用户主工作树干净可控。
- **净化环境、无锁只读检视与本地差异裁剪**：调用系统 `git` 统一剥离外部 `GIT_*` 环境变量覆盖、绑定 `context.Context` 超时回收并禁交互提示，只读状态查询附加 `GIT_OPTIONAL_LOCKS=0` 避免与用户终端或 IDE 争抢 `.git/index.lock`；本地差异检视优先对比 `base...HEAD`（自动探测 `main`/`master`）最近 20 条提交、`--numstat` 变更统计、单文件 ≤ 8 KiB 截断补丁与未提交条目，发布前以无副作用 `merge-tree` 预检合并冲突。

## 为什么这样

- **拆出零 IO 的 `Project` 层**：解除「一个工作区等于一个本地 Git 文件夹」的僵硬绑定，让多仓库微服务协同与无代码纯对话共享同一套项目导航。
- **系统 `git` 子进程 + Agent `worktree` 自治替代嵌入式 `libgit2`**：坚守 `CGO_ENABLED=0` 纯 Go 编译红线，天然兼容用户本机 SSH/GPG 签名、Git LFS 与自定义 Hooks，同时根除服务端代管本地合并导致的锁死与状态漂移。

## 还没做的

- `#36`。

## 怎么验证

- `go test ./pkg/core/... ./pkg/vfs/... ./internal/server/svc/project/... ./internal/server/svc/repo/...`
