# 第五篇：视听多媒体、Note 笔记与终端交互物理学

音频通话、素材库、分栏、Note 笔记与原生 Diff/文件/终端遵循「零 CGO 原生引擎 + 单向切片视图」边界：重解码、实时 PCM、语法高亮与终端光栅在 `kit/` 与 `internal/media/` 侧完成，桌面视图只持有结构化投影与调度指令。

## 5.1 原生音频管线与程序化音效

- **独占租约与串行队列（`kit/voiceio/`、`internal/desktop/platform/audio_devices.go`、`internal/desktop/shell/voice.go`）**：零 CGO 音频采集与播放由串行队列与独占租约保证互斥：通话或朗读持有通话租约时常规播放拒绝抢占，结束时自动释放采集与输出句柄。
- **PCM 参数与语音状态机（`internal/media/voice/`、`internal/media/moss/`）**：PCM 采样率限定 `8,000–192,000 Hz`、`1–2` 声道 16-bit LE，经纯 Go `purego` Opus（`internal/media/moss/opus.go`）压缩传输；朗读（`speech.go`）维护四态（`Idle` → `Playing` → `Draining` → `Stopping`）；双工通话（`live.go`）维护 MOSS Live 单 WebSocket 语音状态与双轨字幕（`heard`/`said`）。
- **程序化音效（`kit/audio/`、`kit/pixel/foley.go`）**：实时合成并缓存 WAV 拟音，零磁盘 I/O 播放。

## 5.2 多模态媒体查看与素材库

- **灯箱与附件**：全屏浮层（`z-30`）单张展示，支持左右翻页、`Esc` 关闭与系统应用打开；附件按 SHA-256 去重并以磁贴展示缩略图、文件名与体积。
- **素材库三栏（`internal/desktop/views/media.go`、`internal/desktop/views/video.go`）**：左侧按内容桶筛选；中部网格支持多选、灯箱索引与删除确认；右侧检查器分派图片、音频、语音、理解与任务元数据面板。

## 5.3 弹性分栏与 Note 笔记（3+1 原语）

- **工作区分栏（`internal/desktop/workspace/{layout,store,projection}.go`）**：工作区左右栏默认 `280px`（范围 `180–560px`），窗宽 `< 1040px` 自动隐藏右检查器；主区递归切分窗格并持久化比例。
- **Note 工作台（`internal/desktop/views/notes*.go`、`internal/note/`、`kit/crdt/`、`kit/whiteboard/`）**：
  - `doc`：块级文档，支持 `/` 菜单、`[[` 双链、GFM、图表（`kit/chart`）、Mermaid（`kit/pele`）与沙箱预览（禁 `allow-same-origin`）。
  - `base`：`table`/`board`/`gallery`/`timeline` 四视图、行详情抽屉与批量派工。
  - `canvas` / `media`：原生无限白板（`kit/whiteboard`）与音视频/转写/分镜视图，均支持目录视图与 `kit/crdt` 实时协同。
  - `/present` 按分页符全屏演示；`/notes` 与 `/library` 同属内容空间，侧栏并呈 `PageTree` 与频道侧栏。

## 5.4 原生 Diff、文件查看、终端与内嵌代码图表

- **原生 Diff 与 Git（`internal/desktop/views/projects_git.go`）**：支持 Unified 与 Split 双视图、字符级差异高亮、文件折叠与逐 hunk `stage`/`unstage`/`discard`。
- **文件查看器（`kit/ui/surfaces/viewer.go`）**：`8 MB` 硬阈值，超限或二进制仅提示；异步执行 `kit/shiki` 语法高亮，支持跳行、图片/Markdown 预览与外部编辑器打开（`internal/desktop/platform/editors.go`）。
- **GPU 终端与链接引擎（`kit/pty/`、`kit/term/`、`kit/termvt/`、`internal/desktop/views/projects_pty.go`）**：底层经 `purego` 加载 `libghostty-vt.dylib`，支持宽字符/CJK/Emoji 对齐与增量行缓存；自动识别跨行折行 URL 与文件路径，点击直达文件查看器或浏览器。
- **内嵌块（`internal/client/rich/`、`kit/ui/widgets/code*.go`）**：代码块语法着色并超 16 行折叠；Mermaid 由 `kit/pele` 布局渲染。
