# 项目与代码仓库

解耦逻辑项目与物理 Git 目录：逻辑项目（`Project`）关联 `0..N` 个仓库；代码仓库（`Repository`）管理托管建库、外部挂载、语言统计、`git worktree` 隔离与改动检视。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Project` 分组 CRUD、`domain_kv` 落盘与零 IO 读路径 | 会话调度、并发上限与远端运行机（[session.md](session.md)） |
| `<workRoot>/repos/` 托管建库、外部挂载与卸载（`repo.mount`/`repo.unmount`）及 5 秒缓存 | 工单状态机、定时任务与 GitHub PR / GitLab MR 轮询（[issue.md](issue.md)） |
| 技术栈识别、`pkg/vfs` 语言统计、提交活动（`repo.activity`）与 `gh`/Token 鉴权探测 | 桌面窗口宿主与右侧文件树/Git 面板外壳（[app.md](app.md)） |
| `pkg/core` 零 CGo `git` 封装、`base...HEAD` 检视、`merge-tree` 预检与 `git worktree` 隔离 | 工作根目录解析、数据库池与密钥存储（[core.md](core.md)、[foundation.md](foundation.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/project/` | 逻辑项目服务（存于 `domain_kv` `project/registry`，纯内存读路径） |
| `internal/server/svc/repo/` | 仓库发现、新建、挂载护栏、摘要缓存、语言/提交统计与 GitHub 鉴权探测 |
| `pkg/core/git.go`、`pkg/vfs/` | 系统 `git` 子进程封装（`--porcelain=v2 -z`、环境净化、超时回收）、`RootedPath` 与有界扫描 |
| `internal/server/svc/issue/inspect.go`、`gui/pages/projects/` | 本地 `base...HEAD` 提交与补丁切片检视，桌面多仓库项目工作台 |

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

- 项目三栏为会话区预留 490 逻辑像素，窄宽下优先收缩左右栏宽度并在窗口不足 1100 时改用抽屉承载右侧栏，不静默隐藏左侧栏。变更页按当前仓库和选中文件加载差异，窄栏上下排列列表与差异正文。文件预览只读，Markdown 可在排版与源码之间切换。工单候选限定为当前仓库已绑定的工单。
- **打开本地项目**　空看板、项目页与挂载表单共用系统目录选择器。每次只打开一个选择器，取消或失败留在原页，切换页面后忽略迟到的结果。选中目录仅预填路径，确认「挂载」后才提交。桌面端对已加载的仓库按路径复用原会话，同名异路径时保留表单并提示更换目录。
- **首次使用和审阅**　空白项目可跳过挂载，开场建议根据仓库状态填入草稿。Git 文件与目录分别显示变更标记。分栏先展示实际差异，同时具备暂存内容和非空说明才可提交。

- 项目创建提示独占一行，文件树折叠按钮与首行状态分开。对话建议卡随可用宽度换行，Git 双栏差异在栏内折行。
- **逻辑项目零 IO 读路径**：`Project` 存于 `domain_kv`（`project/registry`），关联去重仓库名列表（含 `0` 仓库纯写作项目与多仓库项目）。读取与切换项目不扫磁盘、不调 `git`；桌面右侧文件树与 Git 面板仅展开时懒加载。
- **托管锚定与挂载护栏**：仓库名禁含 `/`、`\`、`.`、`..`，托管库经 `pkg/core.RootedPath` 锚定在 `<workRoot>/repos/<name>`。外部挂载（`repo.mount`，存于 `domain_kv` `repo/mounted`）要求实存绝对目录。服务端同时校验原路径与 `EvalSymlinks` 真实路径：既拦截根目录与系统目录（`/etc`、`/System`、`/Library`、`/usr`、`/bin`、`/sbin`、`/var`、`/proc`、`/sys`、`/dev`）；也拦截主目录根与凭据目录（`~/.ssh`、`~/.gnupg`、`~/.aws`、`~/.kube`、`~/.config`）。
- **短 TTL 缓存与有界统计**：`repo.list` 直读 `.git/HEAD` 取分支并缓存 5 秒（新建、挂载、卸载即失效），免除高频刷新磁盘风暴。`repo.languages` 经 `pkg/vfs.Walk` 跳过 `.git`、`node_modules`、`vendor`、`dist`、`target`、`.venv`，限制单文件 ≤ 1 MiB、单库 ≤ 10,000 个常规文件。
- **隔离 `git worktree` 与自主交付**：服务端不在后台切用户分支或代做破坏性合并。多执行会话并发改同一仓库时各开独立 `git worktree`（远端机 `--ephemeral` 退出清理关联 `worktree`），完成后经 `DeliveryReceipt` 回报分支与提交。
- **净化环境与无锁检视**：`pkg/core` 调 `git` 时剥离外部 `GIT_*` 变量、绑 `context.Context` 超时并禁交互提示；只读查询加 `GIT_OPTIONAL_LOCKS=0`，不抢 `.git/index.lock`。本地检视对比 `base...HEAD`（探测 `main`/`master`）近 20 条提交、`--numstat`、单文件 ≤ 8 KiB 截断补丁与未提交项，发布前用 `merge-tree` 预检冲突。

## 为什么这样

- **拆出零 IO `Project` 层**：解除工作区与单 Git 目录绑定，多仓库协同与无代码对话共用一套项目导航。
- **系统 `git` 加 `worktree` 自治替代 `libgit2`**：守住 `CGO_ENABLED=0`，兼容本机 SSH/GPG 签名、Git LFS 与 Hooks，免除服务端代管合并的锁竞争与状态漂移。

## 还没做的

- `#36`。

## 怎么验证

- `go test ./pkg/core/... ./pkg/vfs/... ./internal/server/svc/project/... ./internal/server/svc/repo/...`
