# UI 响应性与帧去重评审清单

评审 `apps/mac/ui`、`apps/mac/src/hosted`、`apps/mac/src/shell` 与 `apps/mobile/src` 交互性能时逐项核对：

## 1. 零卡顿输入与存储合并
- [ ] 受控 `<Input>` 的 `onSelectionChange`（`apps/mac/ui/features/channel/views/Composer.tsx`）先用 `untracked(selection)` 比对起止坐标，未变直接返回。
- [ ] `onChange` 仅更新轻量内存态；草稿走 `DRAFT_DEBOUNCE_MS` 防抖，`reply`/`clear`/`pagehide`/`beforeunload` 前必调 `flushDrafts()`（`apps/mac/ui/features/channel/model/composing.ts`）。
- [ ] `createPersistentStorage`（`apps/mac/ui/infra/state/storage.ts`）同步更新内存缓存并按 key 合并写；列表项禁起 `setInterval`（复用 `useNow`）；Mobile `<List>`（`apps/mobile/src/features/ChannelsTab.tsx`）保持 `keyExtractor` 与 `estimatedItemSize`。

## 2. 切断 `computed()` 扇出
- [ ] 发送按钮态读布尔化 `canSend = computed(...)`，禁在 JSX 直读原始 `text()` / `draft()`。
- [ ] 偏好走 `usePrefs(select)`（`apps/mac/ui/infra/state/prefs.ts`）、宽度走 `usePaneWidth`（`apps/mac/ui/design/Splitter.tsx`）、切片实体走按 id selector（`apps/mac/ui/infra/frame.ts`）；写入侧用 `Object.is` 拦截无变化更新（回归用例见 `apps/mac/ui/app/perf.test.ts`）。
- [ ] `effect()` 内动态 `keymap.bind` 只依赖窄布尔 `computed()`，禁随输入长度反复解绑重绑。

## 3. 乐观发送与幂等回滚
- [ ] 工作区聊天（`apps/mac/ui/workspace/ChatPane.tsx`）先插负 `localSeq` 占位并记 `inFlightOptimistic`，收到规范回声精准去重；失败执行 `rollbackOptimistic()`，仅当用户未输入新草稿时恢复原草稿。
- [ ] 消息与评论重试路径必带唯一幂等 `sendKey`。

## 4. 原生壳帧去重
- [ ] Rust → TSX：`Outbox::envelope`（`apps/mac/src/hosted/bridge.rs`）按 topic 比对上帧内容，一致跳过推送。
- [ ] TSX → Rust：`apps/mac/src/shell/host_bridge/mod.rs` 处理 `GlobalRail`/`GlobalRoute`/`ShowPanel`/`PaletteQuery` 等高频 action 前先比对现态，真变化才 `cx.notify()` 或落盘；`Splitter` 缩放同样比对 `lastSent`。

## 验证命令

```bash
just check --only mac && just check --only mobile && vp check
```
