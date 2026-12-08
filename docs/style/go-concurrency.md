# Go 并发、零 CGO 与 MyGo 线程规范

VibeValley 全仓库为纯 Go 1.27 + MyGo，坚守 `CGO_ENABLED=0`（系统底层调用走 `purego`），并发与线程边界遵循以下铁律。

## 1. 结构化并发（`kit/core.TaskGroup`）

- 禁止裸 `go func()` 产生无人回收的野 goroutine。长驻循环与异步作业统一挂在 `kit/core.TaskGroup` 上，随父 `context.Context` 取消并在 `Shutdown(timeout)` 中回收。
- 后台任务必须响应 `ctx.Done()`；外部子进程（`git`、编码运行时、灵动岛辅助进程）必须绑定 `exec.CommandContext` 并在退出时 `Wait()` 回收，避免僵尸进程。
- 所有 HTTP 客户端、SSE 读取与远程 RPC 必须设置显式超时，禁止使用无超时的 `&http.Client{}`。

## 2. 锁边界与数据竞态

- **锁外做 I/O**：绝不在持有 `sync.Mutex` / `sync.RWMutex` 时执行网络 RPC、SQLite 写入、磁盘落盘或子进程调用（例如 `git show`）。正确做法是在锁内快照输入、解锁执行 I/O、再加锁比对版本/选区后提交。
- **无锁通道发布必须不可变**：发布到 `StateFeed`（`atomic.Pointer` / watch 通道）的切片与结构体禁止共享可变 `map` / `slice` 引用，发布前用 `maps.Clone` / `slices.Clone` 深拷贝。
- **并发轮次互斥**：会话执行（如 `Bridge.SendTurn`）必须显式拒绝或串行化同会话并发轮次，并用 `defer` 清理活跃槽位，防止异常或取消路径永久悬挂。
- **CI 必跑竞态检查**：尽管生产发布坚持 `CGO_ENABLED=0`，本地与 CI 仍通过 `CGO_ENABLED=1 go test -race ./...` 捕获数据竞态。

## 3. MyGo UI 主线程纪律

- UI 渲染函数与 `OnClick` 回调运行在 MyGo UI 主线程，严禁在其中执行同步网络请求、阻塞文件读取或同步 `git` 命令。
- 后台 goroutine 更新 UI 状态时，必须通过细粒度信号与 `Shell.WakeFromBackground()` / `RunOnUI` 回到 UI 线程刷新，避免全局粗粒度重建。
- 详细 MyGo 信号与生命周期约定见 [.agents/skills/mygo-maintenance/SKILL.md](../../.agents/skills/mygo-maintenance/SKILL.md)。

## 4. `CGO_ENABLED=0` 与条件编译

- 生产构建默认 `CGO_ENABLED=0`，由 `cmd/ward` 静态检查。
- 仅在 `//go:build team` 下启用 `pgx` PostgreSQL 驱动；非 macOS 文件监听走 `fsnotify` 条件编译，CI 同步校验 `go build -tags team ./...` 与 `GOOS=linux go build ./...`。
