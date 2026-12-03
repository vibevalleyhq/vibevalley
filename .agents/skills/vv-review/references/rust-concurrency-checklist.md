# Rust 并发与异步评审清单

评审涉及 Tokio、Axum/SSE、虚拟时钟、`loom` 或 `crates/rich` 后台渲染的 Rust 改动时逐项核对：

## 1. Tokio 运行时边界
- [ ] **零 `pollster`**：统一走 `vibevalley_kit::rt`（`crates/kit/src/rt/runtime.rs`）。
- [ ] **Handle 选择**：测试可达路径用 `rt::current_or_global_handle()`，不绕过测试时钟；仅长生命周期宿主锚点（如 `crates/server/src/gateway/http/mod.rs`）用 `rt::handle()`。
- [ ] **禁异步内阻塞**：`async fn` 与 `Drop` 禁 `rt::block_on` / `std::thread::sleep`；优先 `async fn close_async(&self)`，若保留同步 `Drop` 兜底须锚定在全局多线程运行时防 `CurrentThread` 死锁。

## 2. `Hub::on_async` 与阻塞卸载
- [ ] I/O RPC 与长订阅默认 `Hub::on_async` / `Hub::on_subscription_async`。
- [ ] SQLite、git、文件扫描或 CPU 重活统一经 `crate::spawn_blocking_traced`（`crates/server/src/router.rs`），禁裸 `spawn_blocking` / `std::thread::spawn` 防丢 `trace_id`。
- [ ] 所有 `std::sync::Mutex` / `RwLock` 守卫在 `.await` 前释放。

## 3. Axum Extractor 与流式端点
- [ ] `crates/server/src/gateway/http/` 每个 handler 在签名声明类型化 extractor（`Authenticated`、`LocalOnly`、`MachineAuth` 等，见 `crates/server/src/gateway/http/auth.rs`），禁在函数体手写鉴权。
- [ ] JSON 路由保留 `DefaultBodyLimit`；流式上传须套 `bounded_upload_stream`（`crates/server/src/gateway/http/media.rs`）。
- [ ] SSE 走 `sse_with_shutdown`（心跳 + `CancellationToken`），Range 下载走 `parse_byte_range` + `file_range_stream`（`206`/`416`）。

## 4. 虚拟时钟与 `loom`
- [ ] 定时异步测试用 `#[tokio::test(start_paused = true)]` + `tokio::time::advance`，业务时钟注入 `Arc<dyn Clock>` / `ManualClock`（`crates/kit/src/core/time/mod.rs`），收尾 `.await` `close_async()`。
- [ ] 无锁/原子内核经 `loom_sync`（`crates/oar/src/loom_sync.rs`）隔离并配 `preemption_bound = Some(2)` 模型；改原子序或迁移分支必跑 `just rust-loom`。

## 5. `crates/rich` 离线程渲染
- [ ] 大代码块/图表/画布未命中 `LruCache::get_by` 时先画占位首帧，经 `crate::highlight::run_offloaded` 后台渲染并用 `AtomicU64` generation 防旧结果回写；`apps/mac/src/viewer/` 与 `apps/mac/src/markdown_pane.rs` 读盘与分词走 `cx.background_spawn`。

## 验证命令

```bash
just audit-ratchets && just audit-boundaries && just rust-loom && just check --only rust
```
