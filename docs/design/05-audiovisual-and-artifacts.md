# 第五篇：视听多媒体、Note 笔记与终端交互物理学

音频通话、素材库、分栏、Note 笔记与原生 Diff/文件/终端遵循「原生重资产 + 工作台轻量协调」边界：重解码、实时 PCM、语法高亮与终端光栅留在 Rust 侧，工作台只持有结构化视图与调度指令。

## 5.1 原生音频管线与程序化音效

- **独占租约与串行队列（`apps/mac/src/platform/audio/`）**：AVFoundation C 桥接（`vv_audio_*`/`vv_pcm_*`/`vv_capture_*`）由容量 `64` 的 `audio-commands` 线程串行执行，经 `CALL_RESERVED` 与 `CallAudio` RAII 租约保证独占：`SpeechAudio` 或 `LiveVoice` 持有 `reserve_for_call()` 时，常规播放直接拒绝；`CallAudio` 析构时执行 `capture_stop()` 与 `stop()` 释放锁。
- **PCM 参数与语音状态机**：`PcmFormat` 限定采样率 `8,000–192,000 Hz`、`1–2` 声道 16-bit LE，Base64 分片上限 `2 MB`（`2 << 20`），麦克风采集缓冲 `640 * 10` 字节。朗读（`crates/media/src/voice/speech.rs`）维护四态 `Phase`（`Idle` → `Playing` → `Draining` → `Stopping`）并以 `Claim` 绑定 `SharedSpeechStreams`；双工通话（`crates/media/src/voice/live.rs`）由 `moss-live` 线程维护 WebSocket 语音、`Phase`（`Idle`/`Connecting`/`Live`/`Stopping`）、`muted` 与双轨字幕 `heard`/`said`。
- **程序化音效（`v/audio/src/synth.rs`、`apps/mac/ui/infra/sound.ts`）**：`Pen` 与 `compose()` 按 `32 kHz` 实时合成并缓存 WAV 字节，`play_sound()` 零磁盘 I/O 播放；`sound.ts` 经 `hostApi.playSound` 触发。

## 5.2 多模态媒体查看与素材库

- **灯箱与附件（`apps/mac/ui/design/Lightbox.tsx`、`AttachmentTile.tsx`）**：灯箱以 `bg-scrim z-30` 全屏浮层单张展示，支持 `left`/`right` 翻页、`ESC` 关闭与系统应用打开；附件按 SHA-256 去重并以磁贴展示缩略图、文件名与体积。
- **素材库三栏（`apps/mac/ui/features/media/`：`LibraryPage.tsx`、`Rail.tsx`、`Tiles.tsx`、`Inspector.tsx`、`libraryView.ts`）**：左侧 `Rail` 按 `ContentBucket` 筛选；中部 `Tiles` 由 `libraryView.ts` 管理多选、灯箱索引与删除确认（刷新后由 `reconcileSelection` 清理失效选中）；右侧 `Inspector` 分派 `ImagePanel.tsx`/`AudioPanel.tsx`/`SpeechPanel.tsx`/`UnderstandingPanel.tsx`/`JobFacts.tsx`。

## 5.3 双轨弹性分栏与 Note 笔记（3+1 原语）

- **工作台分栏（`apps/mac/ui/design/Splitter.tsx`、`apps/mac/ui/infra/state/prefs.ts`）**：`Splitter` 以 `1px` 线配扩宽热区，按 `side` 保证向外拖加宽、向内拖收窄；`usePaneWidth(pane, fallback, limits)` 经 `state/stored.ts` 落盘 `localStorage` 键 `vibevalley.prefs`，读取走 `orFallback(schema, default)` 字段级容错。
- **原生壳侧栏与多窗格（`apps/mac/src/shell/`、`panes.rs`）**：`/workspace` 左右栏默认 `280.0`（范围 `SIDEBAR_MIN = 180.0`–`SIDEBAR_MAX = 560.0`），窗宽 `< 1040.0px` 时自动隐藏右检查器；主区由 `vibevalley_workspace::Layout` 递归切分，`SplitBounds` 缓存矩形并按 `[0.0, 1.0]` 比例拖拽。
- **Note 工作台（`apps/mac/ui/features/note/`：`NotePage.tsx`、`BlockDocView.tsx`、`views/BaseView.tsx`、`views/CanvasView.tsx`、`views/MediaView.tsx`、`PresenterPage.tsx`、`store.ts`、`html.ts`）**：
  - `doc`（`BlockDocView`）：24 块文档，支持 `/`、`[[` 双链、GFM、`chart`/`diagram`/`preview`（无 `allow-same-origin` 沙箱）。
  - `base`（`BaseView`）：`table`/`board`/`gallery`/`timeline` 四视图、Row=Page 抽屉与批量 `agentAction`。
  - `canvas` / `media`（`CanvasView` 原生 `VvWhiteboard`、`MediaView` 音视频/转写/分镜/动效）：均支持 `NoteDirectoryView` 与 Loro CRDT 实时协同。
  - `/present`（`PresenterPage.tsx`）按 `pageBreak` 全屏分页演示；`/notes` 与 `/library` 同属 `content` 空间，侧栏并呈 `PageTree` 与 `ChannelSidePane`。

## 5.4 原生 Diff、文件查看、GPU 终端与内嵌代码图表

- **原生 Diff（`v/gpui/src/surfaces/diff/`）**：支持 `Mode::Unified` 与 `Mode::Split`（`Row::Pair`），以 `vibevalley_git::DiffLine::emphasis` 高亮字符改动，`Row::File` 折叠与二进制提示；原生逐 hunk 执行 `stage`/`unstage`/`discard` 后发 `DiffChanged`。
- **文件查看器（`v/gpui/src/surfaces/viewer/`）**：`MAX_BYTES = 8 * 1024 * 1024`（8MB）硬阈值，超限或二进制仅提示；后台线程执行 `prepare()` 语法高亮与 `clip_spans` 安全裁剪，支持 `scroll_to_line`、图片/Markdown 预览与 `$EDITOR` 打开。
- **GPU 终端与链接引擎（`v/gpui/src/surfaces/terminal/`、`v/term-vt/src/links/`）**：`terminal/element.rs` 窄字符批量步进 1 列、CJK/Emoji 独立定位于 `col * cell_width`；`RowCache` 按 `Arc<Row>` 增量缓存，`scroll_remainder` 按 `line_height` 折算整行滚动，`PADDING = 6.0`。`links.rs` 跨最多 `MAX_WRAP_ROWS = 32` 行拼接 URL 与引号路径（`MAX_QUOTED_PATH_BYTES = 512`），输出 `LinkTarget::Url` 与 `LinkTarget::File { path, line, col }`，结合 `cwd`/`project_root`/`HOME`（`LinkResolveContext`）点击直达查看器或浏览器。
- **内嵌块**：`apps/mac/ui/design/code/CodeBlock.tsx` 语法着色并超 16 行折叠；`apps/mac/ui/design/code/Diagram.tsx` 渲染 Mermaid 矢量图。
