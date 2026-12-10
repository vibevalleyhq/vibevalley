# 代码库（Repository）与逻辑项目（Project）

**Project（逻辑项目）** 是一等逻辑工作区容器（`internal/server/domains/project.go`、`project.{list,create,update,delete}`），独立存储于 `internal/store`，关联 `0..N` 个 **Repository**，读路径零磁盘/Git IO。**Repository（代码库）** 是 `$VIBEVALLEY_WORK_ROOT/repos/` 下或外部挂载的可选 Git/目录载体，由 `internal/server/domains/repo.go` 管新建/克隆、目录发现、只读 diff、代码统计与 `gh` 权限检测；桌面端按右侧面板可视性严格懒加载 Git 与文件树，不阻塞 Session 创建与切换；服务端不代管工单分支或 worktree，由 Agent 自治。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `repos/` 目录发现、新建/克隆、只读 diff、`gh` 权限缓存、语言/提交统计与 `kit/core` git 命令封装 | `work_root` 配置（[设置](setting.md#模型和不变量)）、工单交付（[工单](issue.md#完成和交付)）、分支/worktree 自治（Agent）、PR 轮询（[PR 与分支发布](pull.md)） |

## 在哪

`internal/server/domains/repo.go`（`repo.*`/`github.*` 与发布预检）、`kit/vfs/`（语言与行数统计）、`internal/core/repo.go` 与 `internal/core/github.go`（纯规则）。接口见 [capabilities.md](../reference/capabilities.md)。

## 模型和不变量

- **直接子目录与 `repo` 可选提示**：位于 `repos/<名字>`（≤ 64 字符），禁止符号链接跳出；服务端不建工单分支或 worktree，Agent 自行工作并回写 `DeliveryReceipt`。
- **新建/克隆与只读差异**：`repo.create` 加锁排他建目录，远端仅接受 `https://github.com/<owner>/<repo>`（3 分钟超时，失败清残留）；开机与 `github.refresh` 缓存 `gh` 写权限。
- **统一 git 命令封装**：剥离外部 `GIT_*` 环境变量覆盖、绑定 `context.Context` 超时回收子进程、禁交互提示与只读 `GIT_OPTIONAL_LOCKS=0`。

## 为什么这样

- **控制面退出 Git 保姆层（`#36`、`#118`）**：消除本地合并冲突与锁死，原生支持无目录会话。
- **系统 `git` 封装（不引入重型嵌入式 git 实现）**：保持 `CGO_ENABLED=0` 并完全兼容用户本地 hooks 与签名配置。

## 怎么验证

- `go test ./kit/vfs/... ./internal/core/... ./internal/server/domains/...`
