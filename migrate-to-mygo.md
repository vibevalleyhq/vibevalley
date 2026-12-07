# VibeValley 全栈迁移至 MyGo（纯 Go + 原生 GPU UI）详细工程计划

> **目标形态**：将 VibeValley 从当前的「Rust（37 个 Cargo 包）+ GPUI + `nsh` TSX + Swift/ObjC/MSL + pnpm/Vite」多语言复合栈，**全量重构为基于 `github.com/egoist/mygo`（`mygo/ui` 原生 GPU 渲染）的纯 Go 单一技术栈**；彻底移除 WebView、TypeScript/TSX 构建链与 CGo 编译枷锁（坚守 `CGO_ENABLED=0`），一次性解锁 **macOS (Metal) + Windows (Direct3D 11) + Linux (OpenGL)** 原生跨平台交付，同时 **100% 无缝兼容存量 `server.db`（37 张表）、笔记托管目录以及 `/api/v1` + SSE + `/mcp` 对外协议**。

---

## 1. 现状盘点与架构减法总览

### 1.1 存量代码资产基线

基于当前仓库静态统计，全仓共计 **3,081 个文件、约 106.3 万行代码（97.9 万有效代码行）**：

| 存量技术域 | 目录范围 | 规模（总行数） | 当前职责与痛点 |
|---|---|---|---|
| **Rust 通用框架层** | `v/*`（25 个 crate） | ~332,400 行 | 几何、音频、缓存、运行时、SQL、PTY/VT、OAR/MCP、自研 Agent、高亮（Oniguruma）、Mermaid（`v/pele` 8.65 万行）、图表、白板、2D/3D 图形、Dolly 动效、Pixelcore 像素引擎、GPUI 组件与 `v/ward` 治理引擎 |
| **Rust 产品与服务端层** | `crates/*`（11 个 crate） | ~254,000 行 | 契约真源、L0 纯内核、Note（含 Loro CRDT）、Media（含 MOSS Live 语音）、Agent、双后端 `crates/store-sql`、富组件 `crates/rich`、8.66 万行 `crates/server` 与 `crates/cli` |
| **macOS 宿主与工作台** | `apps/mac` · `apps/island` · `apps/shim` | ~210,600 行 | GPUI 窗口壳、`objc2` AppKit/AVAudioEngine 绑定、4 个 Metal 着色器（1,254 行）、Swift 灵动岛/轻应用壳，以及 ~11.7 万行 `nsh` TSX 工作台视图 |
| **前端共享包与工具链** | `packages/*` · `scripts/*` | ~110,000 行 | 7.56 万行 Rust 生成的 TS 契约/Zod/客户端（`packages/protocol`）、词典（`packages/i18n`）、共享令牌（`packages/ui`）与 VDP 验收驱动（`packages/vdp`） |
| **独立保留消费者** | `apps/mobile` · `apps/site` | ~29,000 行 | 移动端通过受控远程门（HTTP `/api/v1` + Bearer + SSE `Last-Event-ID`）接入桌面/服务端；官网独立部署。**本轮靠协议兼容直接零改动衔接** |

### 1.2 为什么要迁向 MyGo 单栈（核心架构减法）

对照 [AGENTS.md](AGENTS.md) 第一红线**「先做减法，内部不留兼容」**，本次迁移不是把 Rust 和 TSX 机械翻译成 Go，而是借纯 Go 单栈砍掉跨语言裂谷：

1. **彻底消灭跨语言契约生成与进程内序列化桥**：
   - **现状**：`crates/protocol` 定义 Rust 类型 → `just gen-protocol` 生成 7.56 万行 TS/Zod → `apps/mac` 进程内通过 `HostChannel` / `VvCore` 传递字符串或消息帧 → TSX 再绑定状态。
   - **MyGo 形态**：Embedded Server、L0 投影内核与 `mygo/ui` 原生视图处于**同一 Go 进程地址空间**。`StateFeed` 直接发布不可变 Go 结构体指针（`atomic.Pointer[BoardSlice]`），桌面 UI 帧循环**零拷贝、零 JSON 编解码、零桥接胶水**直接读取强类型结构体，从根源上令「数据回旋镖」在物理上不可能发生；同一套 Go 结构体直接经 `encoding/json` 服务外部 HTTP `/api/v1` 与 SSE。
2. **彻底清退前端重工具链与平台私有胶水**：
   - 移除 `Cargo` + `pnpm` + `vite` + `vite-plus` + `nsh-bundler` + `SwiftPM` + `objc2` 多套构建系统，收敛为**单一 `go build`**（全量冷编译从分钟级降至秒级，增量编译 `< 1s`）。
   - 原本锁死在 macOS Metal / AppKit 上的桌面端、灵动岛浮窗与 Pixelcore 像素江南农场，借 `mygo`（窗口/菜单/托盘/快捷键/剪贴板/音频）与 `mygo/ui/shader`（Go 语法着色器交叉编译至 Metal / D3D11 / OpenGL）自动获得 **macOS + Windows + Linux 三端原生 GPU 加速能力**。
3. **坚守 `CGO_ENABLED=0` 纯血交叉编译**：
   - 任何一台开发机或 CI 容器无需安装 Xcode SDK、MinGW 或交叉 C 工具链，直接一条 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build` 产出约 15–25 MB 独立静态原生可执行文件。

### 1.3 架构拓扑演进对比（Before → After）

```mermaid
flowchart TB
  subgraph Before["迁移前：Rust + GPUI + nsh TSX + Swift 多栈"]
    direction LR
    B_UI["apps/mac/ui (11.7w TSX)<br/>+ packages/protocol (7.5w Gen TS)"]
    B_GPUI["apps/mac (GPUI + nsh-engine)<br/>+ objc2 + Swift island/shim + MSL"]
    B_SRV["crates/server + crates/core<br/>+ v/* (25 Rust Crates)"]
    B_DB[("crates/store-sql<br/>sqlx SQLite / PG")]
    B_UI <-->|"HostChannel / JSON & Frame Bridge"| B_GPUI
    B_GPUI <-->|"In-Process Tokio"| B_SRV
    B_SRV --> B_DB
  end

  subgraph After["迁移后：Go 1.25+ & MyGo 单一原生栈 (CGO_ENABLED=0)"]
    direction LR
    A_UI["internal/desktop + kit/ui<br/>(mygo/ui GPU 视图 + kit/pixel ui/shader)"]
    A_FEED["StateFeed<br/>(atomic.Pointer 6 路不可变 Go 切片)"]
    A_SRV["internal/server + internal/core<br/>+ kit/* (纯 Go 零业务底座)"]
    A_DB[("internal/storesql<br/>modernc/sqlite & pgx/v5 (-tags team)")]
    A_EXT["apps/mobile · cmd/vibevalley CLI · /mcp"]
    A_SRV --> A_DB
    A_SRV -->|"SliceMask 单航班投影"| A_FEED
    A_FEED -->|"零序列化直读指针"| A_UI
    A_UI -->|"强类型 Go 方法直调 Router"| A_SRV
    A_EXT <-->|"100% 兼容 /api/v1 + SSE + Bearer"| A_SRV
  end
```

---

## 2. 依赖选型总表与深度取舍论证

### 2.1 依赖准入五条铁律

1. **`CGO_ENABLED=0` 硬门槛**：严禁引入任何包含 `import "C"` 的核心库。确需调用操作系统底层硬件能力（如麦克风硬件回声消除 AEC）时，统一使用与 MyGo 同源的 `github.com/ebitengine/purego` 动态符号绑定。
2. **Go 1.25+ 标准库优先**：标准库已原生胜任的能力（`net/http` 方法路由、`log/slog` 结构化日志、`testing/synctest` 确定性虚拟时钟、`crypto/*`、`unique` 字符串驻留、`weak` 弱引用、`archive/zip`、`image/png`）**一律零第三方依赖**。
3. **零反射黑魔法、零 ORM**：严禁 `gorm`、`ent`、`viper`、`dig`/`fx` 等运行时反射或隐式生命周期框架；保持 `createApp` 显式不可变组合根与显式 SQL。
4. **核心差异化能力「宁自研深模块，不拼凑半成品」**：对 VibeValley 强不变量领域（如 `CollabDoc` 4 容器按 `origin` 撤销 CRDT、流式 Markdown 修复器、Pixelcore 渲染核、`ward` 架构门禁），直接参考现有 Rust 实现编写纯 Go 深模块。
5. **许可证洁净**：仅准入 `MIT`、`Apache-2.0`、`BSD-2/3-Clause`、`0BSD`、`MPL-2.0`（文件级隔离无传染），严禁 `GPL` / `AGPL` 传染性依赖。

### 2.2 严选第三方依赖全景清单（共 18 个直接依赖组）

| 领域 | 选定 Go 依赖包 | 推荐版本基线 | `CGO=0` | 许可证 | 替代的存量依赖 | 选型核心理由 |
|---|---|---|---|---|---|---|
| **桌面宿主 & GPU UI** | `github.com/egoist/mygo`（含 `ui`、`ui/shader`、`audio`） | `latest` (锁 commit/tag) | 是 | MIT/Permissive | `gpui-fast`, `nsh-*` (5 包), `objc2-*` (4 包), `taffy`, `pnpm/vite/tsx` | 原生 Metal/D3D11/OpenGL GPU 渲染，内置虚拟化 `List`/`Table`/`Tree`、IME 输入、离屏 `Canvas`、Go 语法跨端着色器 `ui/shader`、系统菜单/托盘/全局快捷键与无 CGO 混音器 `mygo/audio` |
| **OS 动态桥（仅底层）** | `github.com/ebitengine/purego` | `v0.8+` | 是 | Apache-2.0 | `libc`, `objc2`, `block2` | MyGo 底层已间接依赖；显式用于 `kit/voiceio` 调用 OS 原生硬件 AEC 语音单元及 macOS `FSEvents` 目录监听，保住 `CGO_ENABLED=0` |
| **SQLite（必选底座）** | `modernc.org/sqlite` | `v1.37+` | 是 | BSD-3-Clause | `sqlx` (`sqlite`) | 官方 SQLite C 源码经 `ccgo/v4` 纯 Go 转译，支持完整 WAL、FTS5、JSONB 与 `_txlock=immediate`，CPU 密集写入与投影吞吐优于 Wasm 沙箱方案，且内存归口 Go pprof 统一观测 |
| **PostgreSQL（仅 Team）** | `github.com/jackc/pgx/v5` | `v5.7+` | 是 | MIT | `sqlx` (`postgres`) | Go 生态事实标准纯 Go PG 驱动，二进制协议零分配优化与 `pgxpool` 高并发连接池；严格用 `//go:build team` 隔离在服务端 |
| **WebSocket** | `github.com/coder/websocket` | `v1.8+` | 是 | ISC | `tokio-tungstenite`, `axum` (`ws`) | 原 `nhooyr.io/websocket`，原生深度集成 `context.Context` 与 `net/http`，并发读写与优雅关闭语义远比 `gorilla/websocket` 严谨精简 |
| **CLI 参数解析** | `github.com/alecthomas/kong` | `v1.9+` | 是 | MIT | `clap` (`derive`) | 基于 Go Struct Tag 的强类型声明式子命令解析器，哲学与 Rust `#[derive(Parser)]` 1:1 对齐，彻底告别 `cobra` 的全局变量与弱类型 `Flags()` |
| **JS 能力沙箱** | `github.com/dop251/goja` | `v0.0.0-2025+` | 是 | MIT | `rquickjs` (`quickjs-jit`), `nsh-js` | Grafana k6 同款纯 Go ES6+ 虚拟机，原生支持 `vm.Interrupt` 抢占式超时熔断、调用栈上限与零全局 IO 注入，Go↔JS 绑定零 FFI 拷贝 |
| **Wasm 纯 Go 沙箱** | `github.com/tetratelabs/wazero` | `v1.9+` | 是 | Apache-2.0 | 原生 C 编解码静态库 | 零 CGO 纯 Go WebAssembly 运行时（支持 AOT 编译加速），用于在单二进制内嵌运行 `libopus.wasm`（支撑 MOSS Live 实时低码率语音编解码），免除跨端携带动态库 |
| **语法高亮** | `github.com/alecthomas/chroma/v2` | `v2.15+` | 是 | MIT | `v/shiki` (1.72 万行含 Oniguruma) | 纯 Go 词法分析器，内置 250+ 语言与 XML/TextMate 主题映射，直接输出 Token 颜色流交 `mygo/ui` 绘制，省去维护 C 正则引擎 |
| **Markdown AST** | `github.com/yuin/goldmark` | `v1.7+` | 是 | MIT | `v/markdown` 静态块解析部 | 纯 Go CommonMark + GFM（表格/任务列表/删除线）零外部依赖解析器，与自研流式增量边界扫描器 `kit/markdown` 配合 |
| **Unix 伪终端 (PTY)** | `github.com/creack/pty` + `golang.org/x/sys` | `v1.1.24+` | 是 | MIT / BSD | `v/pty`, `nix` | Unix 侧用 `creack/pty` 封装 `openpty`/`TIOCSWINSZ`；Windows 侧直接用 `golang.org/x/sys/windows` 调用原生 `CreatePseudoConsole` (ConPTY) |
| **VT/ANSI 状态分词** | `github.com/charmbracelet/x/ansi` | `v0.8+` | 是 | MIT | `alacritty_terminal` 解析层 | Charm 团队出品纯 Go 零分配 DEC ANSI/CSI/OSC/DCS 状态机解析器，上层承接自研 `kit/termvt` 屏幕网格、选区与 Shell Hooks |
| **Unicode 字素与宽度** | `github.com/rivo/uniseg` | `v0.4.7+` | 是 | MIT | `unicode-segmentation`, `unicode-width` | 完整实现 UAX #29 字素簇（Emoji 组合/CJK）、换行边界与等宽终端列宽计算，是原生代码编辑器、终端与图表文本测量的共同基石 |
| **字体度量与图像扩展** | `golang.org/x/image` | `v0.25+` | 是 | BSD-3-Clause | `ttf-parser`, `image` (`webp`) | 官方扩展库，`font/sfnt` 与 `font/opentype` 纯 Go 解析 TTF/OTF 字形度量与 Kerning，`webp` 解码附件图片 |
| **SVG 离线栅格化** | `github.com/srwiley/oksvg` + `github.com/srwiley/rasterx` | `latest` | 是 | BSD-3-Clause | `resvg`, `usvg`, `roxmltree` | 纯 Go SVG 路径解析与抗锯齿扫描线光栅化（仅用于显式 PNG/HTML 导出；实时 UI 图标直接走 `mygo/ui` 的 `ui.Path` GPU 矢量绘制） |
| **音频容器解码** | `hajimehoshi/go-mp3` · `jfreymuth/oggvorbis` · `mewkiz/flac` · `abema/go-mp4` | 各稳定版 | 是 | Apache/MIT/0BSD | `symphonia` | 纯 Go 拆分替代 `symphonia` 的 MP3 / Ogg / FLAC / MP4 容器校验、时长提取与 PCM 解码（WAV 由 `kit/audio` 标准库自处理） |
| **文件监听 & UUID & TOML** | `fsnotify/fsnotify` · `google/uuid` · `BurntSushi/toml` | `v1.8+` / `v1.6+` / `v1.5+` | 是 | BSD / MIT | `notify`, `uuid` (v4/v7), `toml` | `google/uuid` 原生支持 RFC 9562 `NewV7()` 时间有序主键；`BurntSushi/toml` 解析 `ward.toml` |
| **治理 AST & 属性测试** | `golang.org/x/tools` + `pgregory.net/rapid` | `v0.30+` / `v1.2+` | 是 | BSD / MPL-2.0 | `syn`, `quote`, `proptest`, `loom` | `go/packages` 支撑 `cmd/ward` 毫秒级全仓类型与依赖图静态门禁；`rapid` 提供状态机属性缩减测试（重点轰炸 `kit/crdt` 与 L0 规则） |

> [!IMPORTANT]
> **直接由 Go 1.25+ 标准库原位替代、彻底清零的三方依赖（共省去 20+ 个原 Cargo/npm 包）**：
> - `axum` / `reqwest` / `rustls` / `url` / `percent-encoding` → **`net/http`（Go 1.22+ 增强 `ServeMux`）、`crypto/tls`、`net/url`**
> - `tokio` / `tokio-util` / `tokio-stream` / `futures-util` / `parking_lot` / `arc-swap` → **Go Runtime Goroutine / `context` / `sync` / `sync/atomic.Pointer[T]`**
> - `tracing` / `tracing-subscriber` → **`log/slog`（自研零分配 `TimelineHandler` 直出 Perfetto JSON 与脱敏滚动文件）**
> - `serde` / `serde_json` / `quick-xml` / `base64` / `hex` / `sha2` / `hmac` / `subtle` / `zip` / `png` / `regex` / `jiff` / `tempfile` → **`encoding/json`、`encoding/xml`、`encoding/base64`、`encoding/hex`、`crypto/{sha256,sha512,hmac,subtle}`、`archive/zip`、`image/png`、`regexp`、`time`（含 `time/tzdata`）、`testing`**
> - `tokio::time::pause` / `ManualClock` → **Go 1.25 `testing/synctest` 确定性并发测试泡 + `-race` 竞态检测器**

### 2.3 明确拒绝的「反模式」依赖清单（Anti-Dependencies）

以下 Go 社区常见库在 VibeValley 中由 `cmd/ward` **静态封禁**：

| 封禁依赖 | 封禁原因 | VibeValley 替代方案 |
|---|---|---|
| `gorm.io/gorm` / `entgo.io/ent` | 反射重、隐式关联查询难审计、无法精确对齐存量 37 张表列级校验与 `PostCommitHooks` + `SliceMask` 事务语义 | `kit/db` 薄 `SqlPool` + 类型化查询构建器 `qb` + 显式 `VerifySchema` |
| `github.com/mattn/go-sqlite3` | 强依赖 `CGO_ENABLED=1`，直接摧毁全平台静态交叉编译能力并拖慢 5–10 倍构建速度 | `modernc.org/sqlite`（预留 `ncruces/go-sqlite3` 驱动热切槽位） |
| `github.com/gin-gonic/gin` / `gofiber/fiber` | `fiber` 基于 `fasthttp` 割裂标准 `net/http` 与 SSE 流控；`gin` 的 `gin.Context` 易诱发门内透传弱类型上下文 | 标准库 `net/http.ServeMux` + 编译期穷尽注册表 `EndpointTable` |
| `github.com/spf13/cobra` + `spf13/viper` | `viper` 依赖树极其臃肿且大小写隐式折叠极易篡改用户配置键；`cobra` 鼓励包级可变全局状态 | `alecthomas/kong` + 严格类型解码 `internal/env` / `setting.go` |
| `go.uber.org/zap` / `rs/zerolog` | Go 标准库 `log/slog` 已提供同级零分配结构化 `Attr` 抽象，引入双日志生态会导致三方库适配撕裂 | 标准库 `log/slog` + `kit/telemetry` 自定义 `slog.Handler` |
| `github.com/aws/aws-sdk-go-v2` | 仅用 S3 对象上传下载却引入庞大生成代码包体 | `kit/net/s3` 纯标准库 AWS SigV4 轻量客户端（~350 行） |

---

## 3. 六大深水区专项架构决断（Build vs Buy vs FFI）

### 3.1 Note 协同内核：放弃 Loro FFI，自研纯 Go `kit/crdt`（~3,000 行）

审查存量代码可见，全仓仅 [crates/note/src/collab/doc.rs](crates/note/src/collab/doc.rs)（1,481 行）与缓存层调用了 `loro`，且用途高度收敛于固定的 **4 容器文档模型**：
1. `"texts"`：按 `block:<id>` 索引的可合并字符级富文本序列 + 持久游标锚点 `TextRangeAnchor`（支撑 `note_suggestion` 人机防覆盖）；
2. `"tree"`：带分数索引（Fractional Indexing `order_key`）的无环可移动块级树 / 白板分组树；
3. `"entries"` 与 `"entry_meta"`：结构化路径与白板图元属性的并发键值 Map；
4. **因果历史与按 `origin` 选择性撤销（`undoOrigin`）**：记录 `CommitMeta`（`user` vs `session:<sid>:turn:<n>`），支持仅剥离某个 Agent 会话轮次的改动而不回滚并发人类编辑。

**为什么坚定选择自研纯 Go `kit/crdt` 而非绑定 `loro-ffi`？**
- 若引入 Rust `loro` 动态库 FFI，每次击键、光标解析与块快照投影都要跨 Go↔C 栈拷贝字符串，且必须在 macOS/Windows/Linux 三端分发并签名 `.dylib`/`.dll`/`.so`，彻底破坏单文件交付。
- 上述 4 容器模型由经典正交算法即可在 **~3,000 行零依赖纯 Go** 内精确闭环：
  - **因果底座**：`(PeerID uint64, Counter uint32)` OpID + 游程编码（RLE）`VersionVector` + `Frontiers` + 带 `CommitMeta` 的不可变批处理 `OpLog`；
  - **文本容器 (`TextCRDT`)**：采用 **FugueMax**（Weidner et al., 2023 树状左右起源非交错序列 CRDT，RLE 连续字符切片压缩），原生提供 `Anchor(OpID, SideLeft|SideRight)` 稳定游标解析；
  - **层级容器 (`MoveTreeCRDT`)**：采用 **Kleppmann et al. (2021) 无环可移动树算法**（对乱序并发 Move 操作基于全序 Lamport 日志执行局部 Undo-Apply-Redo，数学保证任意并发移动绝不成环）+ Base62 抖动免疫分数索引 `OrderKey`；
  - **属性容器 (`LWWMapCRDT`)**：字段级 `(Lamport, PeerID)` 决胜 LWW-Element-Map；
  - **按 `origin` 选择性撤销与历史检出**：因每条 Commit 均落盘因果区间与前值快照摘要，`UndoOrigin(origin)` 直接生成反向补偿 Op 批次追加至 OpLog，完美保留交错的其他 `origin` 编辑。
- **存量笔记零损衔接**：VibeValley 笔记的磁盘真源本就是托管目录（`manifest.json`、`structure/`、`asset/`，参见 [docs/subsystems/note.md](docs/subsystems/note.md)）。切换至 Go 版后，首次加载存量笔记直接由目录真源冷启动初始化 `kit/crdt` 状态机（若需保留旧 Loro 细粒度历史提交时间线，可在切流前用一次性离线导出子命令转存为通用 JSONL OpLog）。

### 3.2 双后端数据库：`modernc.org/sqlite` + `pgx/v5` 的单写多读模型

为 100% 兼容存量 `~/.vibevalley/server.db`（30 张业务表 + 2 张机制表 + 6 张 Durable Agent 表，见 [docs/architecture.md](docs/architecture.md)）：
- **SQLite 读写双连接池隔离（复刻 `v/db` 核心不变量）**：
  - Go 的 `database/sql` 若对同一 SQLite 库并发开启多个读写事务，极易因锁升级触发瞬时 `SQLITE_BUSY`。
  - `kit/db` 在打开 SQLite 时**物理拆分为两个 `*sql.DB` 池**：
    - `writePool`：`SetMaxOpenConns(1)`，DSN 强制开启 `_txlock=immediate&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)`，在 Go 侧天然串行化写事务，零锁升级死锁；
    - `readPool`：`SetMaxOpenConns(max(4, runtime.NumCPU()))`，DSN 设 `_pragma=query_only(ON)`，吃满 WAL 多读者零阻塞并发投影。
- **事务提交钩子与脏掩码**：`db.Tx(ctx, func(tx *Tx) (SliceMask, error))` 仅在底层 `COMMIT` 成功后按 FIFO 触发 `PostCommitHooks` 并向 `StateFeed` 投递合并后的 `SliceMask`。
- **Team 模式硬隔离**：`pgx/v5` 驱动适配器文件标注 `//go:build team`。默认桌面端、CLI 与 Solo Server 编译时不带 `-tags team`，二进制内物理不存在任何 PostgreSQL 客户端代码，由 `cmd/ward` 的 `team-server-only` 规则静态守护。

### 3.3 实时语音全双工（MOSS Live）：唯一准入 `purego` 系统 FFI 的边界

审查 [docs/subsystems/voice.md](docs/subsystems/voice.md) 可见，`mygo/audio` 虽已完美解决跨平台无 CGO **音频混音与播放**（直接承接 29 组 UI 合成音效、Pixelcore 16-bit 拟音与旁白播报），但 **MOSS Live 实时全双工语音通话**必须同时采集 16kHz 麦克风流并播放助手语音——**若无操作系统级硬件回声消除（AEC），扬声器声音会灌入麦克风导致助手无限自我打断**。

**工程决断（精准分层，不妥协 `CGO_ENABLED=0`）**：
1. **硬件 AEC 全双工采集/播放 (`kit/voiceio`)**：使用 `github.com/ebitengine/purego` 在运行时直接绑定三大操作系统内置系统级语音 DSP（**零第三方外部动态库依赖，全部为 OS 出厂自带系统库**）：
   - **macOS**：`purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox")` 启动 `kAudioUnitSubType_VoiceProcessingIO`（VPIO 原子全双工图，与当前 `apps/mac` 能力完全等价，但无需 `objc2` 或 CGo）；
   - **Windows**：`purego` / `syscall.NewLazyDLL` 调用系统 `mmdevapi.dll` / WASAPI `AudioClient` 开启内置 Voice Capture DSP；
   - **Linux**：`purego.Dlopen("libpipewire-0.3.so.0")`（回落 `libpulse-simple.so.0`）挂载系统 `echo-cancel` 源，未安装音频服务时平滑降级为单向播报/按键说话（PTT）。
2. **Opus / MLD1 实时编解码 (`internal/media/moss`)**：将官方 `libopus` 编译为约 180 KB 的 `opus.wasm`（经 `go:embed` 内嵌进二进制），由纯 Go `tetratelabs/wazero` AOT 模式执行。单路 16kHz 单声道 20ms 帧编码耗时 `< 0.15ms`（CPU 占用 `< 0.8%`），既避免手写数万行心理声学编码器，又彻底省去三端打包 `.dylib/.dll/.so` 的运维包袱。（若专有 MLD1 超低码率扩展仅有厂商预编译原生动态库，则在 `AudioCodec` 接口后提供可选 `purego` 动态加载槽位。）

### 3.4 原生 GPU 界面、Pixelcore 像素农场与 8.6 万行 Mermaid 引擎

全面转向 `github.com/egoist/mygo/ui` 后，图形链路做如下架构整合：
1. **Pixelcore 江南像素农场 (`kit/pixel`) 与 GPU 着色器**：
   - 存量 `apps/mac` 含 4 个 Metal 着色器文件（1,254 行 MSL）及 `v/pixel`（4,460 行纯同步等距像素引擎）。
   - 迁移至 `mygo/ui/shader`：用 Go 语法编写统一片元着色器（2D 深度平面视差、动态点光源阴影遮挡、水面波纹、昼夜色温与泛光），由 MyGo 自动编译为 **Metal / Direct3D 11 / OpenGL** 原生 GPU 指令；像素农场离屏图层绘制在 `ui.NewCanvas(w, h)` 上，每帧作为纹理输入着色器合成，空闲无动画时利用 MyGo 事件驱动休眠机制将闲置 CPU 压至 **0%**。
2. **Mermaid 引擎 (`v/pele` 86,502 行 → `kit/pele`) 的务实迁移策略**：
   - 盘点 `v/pele` 内部结构：核心分层布局引擎 `layout/` 仅 5,558 行，`svg/` 与 `text/` 共 5,432 行，其余 66,380 行是 **31 种完全独立、纯同步无 IO 的图表子模块**。
   - **架构升级（砍掉 SVG 二次解析开销）**：存量架构先把 Mermaid 排成 SVG 字符串，再用 `resvg` 重新解析 XML 光栅化上屏。Go 版 `kit/pele` 抽象统一的 2D 绘制后端 `RenderTarget`：
     - **交互态直绘后端**：直接调用 `mygo/ui` 的 `ui.Painter` 与 `ui.Path` 在 GPU 上矢量直绘，支持 120fps 无损缩放平移与节点悬停高亮；
     - **导出态 SVG 后端**：直接序列化为标准 SVG 字符串供 Note HTML/PNG 导出复用。
   - **分批优先级**：首期先迁移 `layout/` + 核心高频 8 类图（`flowchart`、`sequence`、`state`、`class`、`er`、`mindmap`、`xychart`、`agentflow`，合计约 2.7 万行确定性算法代码），剩余 23 类长尾专业图（`wardley`、`cynefin`、`railroad` 等）对照存量 Golden SVG 测试集分批自动化转译对拍。
3. **即时模式（Immediate-Mode）下的富文本与流式渲染性能优化**：
   - `mygo/ui` 采用每帧求值 `*ui.Context` 的声明式即时布局模型。面对长对话流式 Markdown、无限白板（`kit/whiteboard`）与块级文档编辑器，**绝不能每帧重新解析 AST 或重算全部段落折行**。
   - 在 `kit/ui` 建立**「留存布局缓存层（Retained Layout Cache）」**：以 `(NodeID, ContentRevision, ViewportWidthBucket, ThemeHash)` 为键，在 `kit/cache` 有界字节权重 LRU 中缓存预排好坐标的 `ShapedParagraph` 与代码块高亮 Token 行；`ui.List` 虚拟化滚动仅向 `ui.Painter` 提交当前视口可见行的绘制指令，确保万行轨迹与大文档稳定跑满 120fps。

### 3.5 终端与大仓库文件系统（补齐 Windows ConPTY 与 macOS FSEvents）

- **跨平台终端 (`kit/pty` + `kit/termvt` + `kit/term`)**：`kit/pty` 按 `GOOS` 编译文件拆分（`pty_unix.go` 走 `creack/pty`，`pty_windows.go` 走 `golang.org/x/sys/windows` 原生 ConPTY），配合 `charmbracelet/x/ansi` 分词与自研 `kit/termvt` 屏幕缓冲区（完整迁移 Scoped Shell Hooks、OSC-7 目录追踪、OSC-8 文件行号超链接点击），在 `mygo/ui` 中按同行同属性 Glyph Run 批处理直绘。
- **macOS 巨型仓库监听防句柄耗尽 (`kit/vfs`)**：标准 `fsnotify` 在 macOS 上基于 `kqueue`（需为每个被监听子文件/目录打开文件描述符，面对 10 万文件级 Monorepo 极易撞上 `ulimit -n` 上限）。`kit/vfs` 在 Linux/Windows 使用 `fsnotify`（`inotify` / `ReadDirectoryChangesW` 均支持目录树句柄复用），而在 `darwin` 上通过 `purego` 轻量绑定系统 `CoreServices.framework` 的 `FSEventStreamCreate`（仅占 1 个系统流句柄即可递归监听整棵工作区树），兼顾零 CGO 与工业级稳健性。

### 3.6 单一真源守护引擎：Go 版 `cmd/ward` 先行

迁移最忌「旧约束松绑后新代码迅速腐化」。在写第一行业务代码前，先用 Go 标准库 `go/ast`、`go/types` 与 `golang.org/x/tools/go/packages` 重写治理引擎 **`cmd/ward`**（读取延续自现有体系的 `ward.toml` 与棘轮锁文件）：
- **毫秒级全仓 DAG 守卫**：强制 `kit/*` 零依赖 `internal/*`；`internal/protocol` 与 `internal/core` 零 IO/零 `net/http`/零 `database/sql`/零 `goroutine`（Go 版 `core-purity`）；`internal/{note,media,agent}` L1 业务域严禁横向互导；`internal/storesql` 内部表结构严禁外泄。
- **Go 语言坏味道清零棘轮**：
  - 门内生产包严禁出现 `map[string]any`、`any` 弱类型载荷透传（边界解码器除外）；
  - 严禁裸写 `go func`（必须经 `kit/core.TaskGroup.Go` 托管上下文取消与 Panic 栈捕获）；
  - 严禁裸调 `fmt.Print*` / `log.Print*`（统一走 `kit/telemetry` 受控 `slog`）；
  - 严禁生产路径直调 `time.Now()`（统一经注入的 `Clock.Now()` 获取，保障 `testing/synctest` 与确定性重放）；
  - 严禁忽略 `error` 返回值或用 `fmt.Errorf("%v", err)` 抹除强类型 `BizCode` 错误链。

---

## 4. Go 单栈目标目录拓扑与全模块 1:1 映射

### 4.1 目标仓库目录结构（单 `go.mod` 工作区）

采用标准 Go 单模块布局（`module vibevalley.dev/vibevalley`，`go 1.25`），利用 Go 编译器原生 `internal/` 可见性隔离叠加 `cmd/ward` 细粒度 DAG 校验：

```text
vibevalley/
├── go.mod                          # 单一 Go 模块定义（Go 1.25+，CGO_ENABLED=0）
├── go.sum
├── justfile                        # 统一命令入口（check / pr / gen / test / vdp / package）
├── ward.toml                       # 声明式分层边界、禁用 API 与数目字棘轮配置
├── ward.lock                       # 单向收紧治理水位锁
├── cmd/                            # 可执行入口根（仅做参数解析与不可变装配）
│   ├── vibevalley/                 # 桌面 + 内置服务端一体主程序（MyGo GPU 应用，支持无头 CLI 子命令路由）
│   ├── vibevalley-cli/             # 纯命令行轻量二进制（无 GPU/UI 依赖，供跨机远程执行节点部署）
│   ├── vibevalley-server/          # 独立无头服务端（唯一允许启用 `-tags team` PostgreSQL 的二进制入口）
│   └── ward/                       # 代码库四角色静态治理引擎（guard / doctor / clean / tend）
├── kit/                            # Ring 0 零业务依赖通用框架与引擎层（原 v/*，严禁导入 internal/*）
│   ├── geom/                       # 纯 2D/3D 几何原语（Rect, Vec2, Affine2D, Color）
│   ├── cache/                      # 纯同步泛型有界 LRU / 分片 LRU / 字节权重缓存（含 weak 引用支持）
│   ├── audio/                      # PCM16 WAV 编解码、29 组 UI 合成器与 DSP（对接 mygo/audio 输出）
│   ├── voiceio/                    # purego 跨平台硬件 AEC 全双工语音采集/播放驱动（VPIO / WASAPI / PipeWire）
│   ├── core/                       # 应用生命周期、ErrorClass/BizError、Secret[T]、Clock、TaskGroup、KeyLock、Git 异步封装
│   ├── telemetry/                  # slog 脱敏滚动日志、Perfetto TimelineHandler、卡顿黑盒与枚举无锁指标数组
│   ├── net/                        # HTTP 中间件、零分配 SSE 编解码、coder/websocket 封装、SSRF 守卫与轻量 S3 SigV4
│   ├── db/                         # 双后端 SqlPool（SQLite 读写池分离 + team PG）、qb 查询构建器、CAS、PostCommitHooks、Outbox
│   ├── crdt/                       # 自研确定性 4 容器协同内核（FugueMax 文本 + MoveTree + LWWMap + Origin 选择性撤销）
│   ├── vfs/                        # 文件索引、并发 gitignore 扫描、行数统计与跨平台监听（macOS purego FSEvents + fsnotify）
│   ├── pty/                        # 跨平台 OS 伪终端进程控制与 Scoped Shell Hooks（Unix creack/pty + Win ConPTY）
│   ├── termvt/                     # 纯同步 VT 状态机（基于 charmbracelet/x/ansi）、网格回滚、选区与 OSC 链接语义
│   ├── term/                       # 组合 kit/pty + kit/termvt 的终端会话编排器
│   ├── js/                         # 基于 dop251/goja 的超时受控、零环境泄漏 JS 能力沙箱
│   ├── oar/                        # 外部编码 Agent（Claude / Codex / ACP）会话驱动与 MCP 协议栈
│   ├── agent/                      # 自研 Durable Agent 引擎（三协议族模型路由、六阶段状态机、SQL 崩溃恢复、Deep Search、Grader）
│   ├── markdown/                   # O(n) 流式 Markdown 边界扫描、半成品 JSON 补全 + goldmark AST 桥接
│   ├── shiki/                      # 基于 chroma/v2 的多语言增量语法高亮与主题令牌映射
│   ├── canvas/                     # JSON Canvas 1.0 无头排版与渲染指令生成
│   ├── chart/                      # 类 ECharts 纯同步交互图表计算与绘制引擎
│   ├── pele/                       # Mermaid 31 类图表排版与双后端渲染引擎（mygo/ui Painter GPU 直绘 + SVG 导出）
│   ├── genui/                      # 声明式 JSONL 增量 UI 状态机
│   ├── whiteboard/                 # 无限白板 IR、编解码、命中测试、镜头导引与渲染核
│   ├── gfx/                        # 2D 手绘笔触 marks、CSS/SVG 样式解析、矢量路径辅助与 3D geo3d 投影核
│   ├── dolly/                      # Dolly 时间轴缓动、2D 场景树布局、goja 脚本运行时与海报确定性渲染
│   ├── pixel/                      # Pixelcore 2:1 等距像素江南农场引擎（对接 mygo/ui/shader 与 ui.Canvas）
│   └── ui/                         # 基于 mygo/ui 的零业务三层跨端原生组件库（components / widgets / surfaces + 留存布局缓存 + 114 矢量图标）
├── internal/                       # VibeValley 产品业务层（编译器强制外部不可导，严格遵循 L0 -> L1 -> L2 -> L3 -> L4 DAG）
│   ├── env/                        # L0: $VIBEVALLEY_HOME、$VIBEVALLEY_WORK_ROOT、server.json、auth.json (0600)
│   ├── protocol/                   # L0: 纯数据契约单源（6 路切片结构体、EndpointId 穷尽枚举、能力权限表、HostOp、错误信封）
│   ├── core/                       # L0: 纯同步确定性业务规则（6 路投影 projection、排期、轨迹折叠、双向链接、收件箱、农场帧计算、cron、中英词典真源）
│   ├── note/                       # L1: 3+1 笔记原语（doc/base/canvas/media）、原子目录存储、Base 公式/四视图/验收表锁、CollabDoc、PresenceHub
│   ├── media/                      # L1: 媒体容器校验、11 状态媒体任务机、语音运行时与 MOSS Live 单连接双通道协议栈（wazero opus.wasm）
│   ├── agent/                      # L1: 角色档案、记忆宿主、执行机池（machine/pool）与工作区解析接口
│   ├── storesql/                   # L2: 独占 37 张 SQL 表定义、前向迁移、启动列级校验 VerifySchema 与纯持久化 Service
│   ├── workspace/                  # L2.5: 本机/远程工作区文件树投影与差异对比服务
│   ├── rich/                       # L2.5: VibeValley 富内容业务组件绑定（实体引用/工单芯片 Markdown、GenUI 宿主、VvWidget、拼音检索）
│   ├── server/                     # L3/L4: 扁平全单数服务端（app/boot/router 穷尽分发、StateFeed、Outbox/Inbox、gateway HTTP+SSE+Remote+InProc、MCP、各业务域与 L4 orchestration/）
│   ├── cli/                        # L3: Kong 声明式命令行客户端实现（本地/远程双模、配对登录、诊断导出）
│   └── desktop/                    # L3: MyGo 原生桌面客户端（严格 4 层：platform 自更新/托盘/灵动岛浮窗 <- bridge 进程内零拷贝连接/远程门切换 <- shell 单一层栈/乐观意图/快捷键 <- views 全工作台与像素农场视图 + VDP 调试门）
├── assets/                         # go:embed 静态资源（中文模型提示词、内置技能模板、字体回退子集、opus.wasm）
└── docs/                           # 架构与子系统文档 SSOT
```

### 4.2 存量模块 → Go 目标包全量处置决策表

| 存量模块 | 存量规模 | Go 目标路径 | 处置动作与技术要点 |
|---|---|---|---|
| `v/geom` · `v/cache` | 1.2k 行 | `kit/geom` · `kit/cache` | **1:1 纯 Go 直译**；利用 Go 泛型 `Cache[K comparable, V any]` 与 Go 1.24+ `weak.Pointer` 消除手动引用计数 |
| `v/audio` | 10.9k 行 | `kit/audio` | **直译合成器与 WAV 核**，底层音频设备输出直接托管给 `github.com/egoist/mygo/audio` |
| `v/core` · `v/telemetry` · `v/net` | 26.2k 行 | `kit/core` · `kit/telemetry` · `kit/net` | **按 Go 惯用并发模型重写**（约缩减 50% 样板代码）：用 `context.Context`、`TaskGroup`、`slog`、`net/http` 与 `coder/websocket` 收口 |
| `v/db` · `crates/store-sql` | 21.5k 行 | `kit/db` · `internal/storesql` | **重写持久化层并严格对齐 37 张表 DDL/列名/索引**：SQLite 走 `modernc.org/sqlite` 读写双池，Team 模式走 `-tags team` `pgx/v5` |
| `crates/protocol` · `packages/protocol` | 100.2k 行 | `internal/protocol` | **重大减法（10 万行压至 ~6,000 行）**：删除全部 TS 代码生成与 Zod 孪生 Schema，保留唯一纯 Go 契约结构体与端点权限枚举表 |
| `crates/core` · `packages/i18n` | 43.8k 行 | `internal/core` | **纯函数直译 + Golden 快照 100% 对拍**：保留中英词典单源，UI 与服务端直接调用强类型词典函数，砍掉 TS 词典导出链路 |
| `loro` + `crates/note` | 26.4k 行 | `kit/crdt` + `internal/note` | **自研 `kit/crdt`（~3k 行）+ 完整移植 `internal/note`**（3+1 原语目录护栏、`note_suggestion`、Base 公式与验收表锁、`PresenceHub`） |
| `crates/media` + `apps/mac` 音频层 | ~19k 行 | `kit/voiceio` + `internal/media` | **`purego` OS 硬件 AEC + `wazero` `opus.wasm` + 纯 Go 音频容器解码库**，完整保留 MOSS Live 单 WS 双通道与打断 `played_audio_ms` 精度 |
| `v/pty` · `v/term-vt` · `v/term` | 8.6k 行 | `kit/pty` · `kit/termvt` · `kit/term` | **跨平台升级**：Unix `creack/pty` + 新增 Windows ConPTY；基于 `charmbracelet/x/ansi` 重构 `termvt` |
| `v/oar` · `v/agent` · `crates/agent` | 71.9k 行 | `kit/oar` · `kit/agent` · `internal/agent` | **核心状态机高保真移植**：完整保留三协议族故障转移、6 张 Durable SQL 表崩溃恢复、`Safe`/`Unsafe` 工具重放保护、`goja` `codemode` 与 Grader |
| `v/shiki` · `v/markdown` | 20.1k 行 | `kit/shiki` · `kit/markdown` | **大幅瘦身**：`chroma/v2` 替代 1.7 万行 Oniguruma；保留 2.8k 行流式边界扫描并接 `goldmark` |
| `v/gfx` · `v/dolly` · `v/pixel` + MSL | 46.5k 行 | `kit/gfx` · `kit/dolly` · `kit/pixel` | **GPU 跨端化**：MSL 着色器统一改写为 `mygo/ui/shader` Go 着色器，配合 `ui.Canvas` 与 `ui.Painter` 一次跑通 Metal/D3D11/OpenGL |
| `v/chart` · `v/canvas` · `v/genui` · `v/whiteboard` · `v/pele` | 123.6k 行 | `kit/{chart,canvas,genui,whiteboard,pele}` | **纯同步算法移植 + 直绘加速**：全部改为直接向 `mygo/ui` `ui.Painter` 提交矢量绘制指令（导出时走 SVG/PNG 后端），省去 SVG 中转开销 |
| `v/gpui` · `v/component` · `crates/rich` · `packages/ui` | 47.8k 行 | `kit/ui` · `internal/rich` | **统一为单一 `mygo/ui` 三层组件体系**：合并原本分裂在 Rust `v-gpui`、`v-component` 与 TS `@vibevalley/ui` 的三套令牌与组件 |
| `crates/server` · `crates/workspace` · `crates/cli` | 102.3k 行 | `internal/{server,workspace,cli}` | **保持扁平单数架构与 L4 `orchestration/` 收口**；新增 `InProcTransport` 供桌面 UI 零序列化直调 |
| `apps/mac` (含 11.7w TSX) · `apps/island` · `apps/shim` | 210.6k 行 | `internal/desktop` · `cmd/vibevalley` | **全面重写为纯 Go `mygo/ui` 原生桌面端**（预计收敛至 ~4.5 万行高内聚 Go 视图代码）；灵动岛改为 MyGo 无边框置顶透明 GPU 窗；轻应用 HTML 预览直接按需调 `mygo.NewWindow` 系统沙箱 WebView |
| `v/ward` · `packages/vdp` · `scripts/*` | ~20k 行 | `cmd/ward` · `internal/desktop/vdp` | `cmd/ward` 接管全仓静态门禁；VDP 调试门内建于 `internal/desktop/vdp`（支持 GPU 帧回读离屏截图 `shot:<png>` 与语义树断言，砍掉 Node VDP 脚本栈） |
| `apps/mobile` · `apps/site` | ~29k 行 | 原位保留（或独立子仓） | `apps/mobile` 通过 100% 兼容的受控远程门（`/api/v1` + SSE）零感知直连新 Go 服务端，不阻塞桌面与服务端主干切换 |

---

## 5. VibeValley 核心架构红线在 Go + MyGo 中的落地规范

### 5.1 单向数据流与零 GC 抖动的 `StateFeed`

在 Rust 中通过 `Arc<Slice>` + `tokio::sync::watch` 实现切片共享；在 Go + `mygo/ui` 120fps 渲染循环中，必须严防高频分配触发 GC 毛刺与跨线程竞态：

```go
// SliceSnapshot 在构建完成后视为深度不可变（只读约定 + cmd/ward 禁止外部写字段）
type SliceSnapshot[T any] struct {
    Seq  uint64
    Data T          // 强类型切片结构体（桌面端 UI 零拷贝直读）
    JSON string     // 单航班预编码 JSON（用 unique.Make 或不可变 string 供外部 HTTP/SSE 零重复编码直推）
}

type WatchTopic[T any] struct {
    latest atomic.Pointer[SliceSnapshot[T]]
    mu     sync.Mutex
    subs   map[chan struct{}]struct{} // 仅发空信号唤醒，不排队积压旧帧（天然脏合并）
}
```

- **桌面端渲染线程**：每帧直接调用 `feed.Board().Load()`（一次无锁原子指针读取，开销 `< 2ns`，**零堆分配、零 JSON 反序列化**），并在数据 `Seq` 变化时调用 `window.Wake()` 唤醒 MyGo 渲染循环；无状态变化且无动画时，MyGo 窗口进入系统级休眠（0% CPU）。
- **乐观意图防回弹**：完全保留存量乐观结算协议——桌面端交互发起写入时携带 `RequestKey`，本地乐观态挂起直至观察到 `slice.Seq >= reply.Seq` 才自动消解，杜绝界面闪烁回弹。
- **单一可关闭层栈 (`LayerStack`)**：在 `kit/ui` 顶层维护唯一 `LayerStack`（Popover、Modal、ContextMenu、CommandPalette 统一登记），每帧仅栈顶弹层消费外部点击与 `Esc` 键（一次仅关一层）。

### 5.2 进门解码一次、强类型错误与 `Secret[T]`

- **边界一次解码**：HTTP 请求体在 `router.go` 入口通过泛型分发器使用 `json.NewDecoder`（开启严格字段校验或显式版本容错）一次性解码为 `internal/protocol` 强类型 Request Struct；门内业务函数签名严禁出现 `any`、`map[string]any` 或 `json.RawMessage`。
- **强类型错误链**：严禁返回无分类的裸 `errors.New` 字符串。`kit/core` 定义统一错误载体：
  ```go
  type BizError struct {
      Code    BizCode    // 精确映射现有协议错误码（如 NoteRefused, Unauthorized, Conflict）
      Class   ErrorClass // Validation / NotFound / Conflict / RateLimit / Internal / External
      Msg     string
      Cause   error
      Attrs   []slog.Attr
  }
  ```
  路由出口统一由 `ReportToAPI(err)` 穷尽转换为与存量字节级一致的 HTTP Envelope（携带 `x-trace-id`）。
- **密钥防泄漏 (`Secret[T]`)**：所有 API Key、Bearer Token 与配对码必须包裹在 `kit/core.Secret[string]` 中——该类型同时实现 `fmt.Stringer`、`fmt.GoStringer`、`slog.LogValuer` 与 `json.Marshaler`，默认一律输出 `"[REDACTED]"`，唯有显式调用 `.Expose()` 才可取出明文（`cmd/ward` 扫描并限制 `.Expose()` 仅允许出现在出站鉴权头构造处）。

---

## 6. 分阶段无停机迁移执行路线图（M0 – M7）

为严守**「两败验前提」**与**「分层验收」**，整场迁移拆解为 **8 个严格闭环、每阶段均可独立自动化验收的里程碑**。在 M0–M6 期间，新 Go 代码在 `cmd/`、`kit/`、`internal/` 下并排生长并直接复用存量 Golden 夹具与真实 `server.db` 对拍；待 M7 全量验收通过后，一次性斩断并清退全部 Rust 与 TS/nsh 旧代码。

```mermaid
flowchart LR
  M0["M0: 地基 + cmd/ward<br/>+ 契约/DB 金标夹具"] --> M1["M1: kit 底座 + L0 内核<br/>+ storesql 37 表对拍"]
  M1 --> M2["M2: 自研 kit/crdt<br/>+ Note / Media 领域核"]
  M2 --> M3["M3: Durable Agent + OAR<br/>+ 全量 Server & CLI 跑通"]
  M3 --> M4["M4: mygo/ui 三层组件库<br/>+ GPU 终端 + 桌面壳层"]
  M4 --> M5["M5: 核心业务工作台视图<br/>(看板/会话/频道/笔记/设置)"]
  M5 --> M6["M6: 重图形与 Pixelcore 农场<br/>+ MOSS 实时语音 + 跨端打包"]
  M6 --> M7["M7: VDP 全场景取证<br/>+ 旧 Rust/TS 栈清零收口"]
```

### M0：工程地基、`cmd/ward` 治理先行与兼容性金标冻结
- **核心交付**：
  1. 初始化 `go.mod`（Go 1.25+，`CGO_ENABLED=0` 构建脚本集成入 `justfile`）。
  2. 完成 **`cmd/ward`** Go 版静态治理引擎（实现包依赖 DAG 校验、`CGO` 嗅探、`team` 标签越界拦截、`map[string]any`/裸 `go func`/裸 `time.Now()` 拦截与 `ward.lock` 棘轮）。
  3. **冻结兼容性金标（Compatibility Harness）**：基于当前 Rust 服务端导出三套权威对拍基准：① 空库与满载夹具下的 `server.db` 37 张表完整 SQLite Schema 与样本数据快照；② 全部 6 路切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）在标准事件流下的 Golden JSON 输出；③ 全量 HTTP `/api/v1/*` 端点请求/响应信封录制集。
- **准出红线**：`CGO_ENABLED=0 go build ./cmd/ward` 通过，`ward guard` 在 CI/本地秒级跑通。

### M1：Ring 0 基础底座、L0 纯内核与 37 表双后端持久化对齐
- **核心交付**：
  1. 完成 `kit/geom`、`kit/cache`、`kit/core`（含 `Clock`、`TaskGroup`、`Secret[T]`、`BizError`、`KeyLock`、异步 Git 封装）、`kit/telemetry`（`slog` + Perfetto `TimelineHandler`）、`kit/net`、`kit/db`（`modernc.org/sqlite` 读写双池 + `-tags team` `pgx/v5` + `PostCommitHooks` + `Outbox`）。
  2. 完成 `internal/env`、`internal/protocol`（全量契约结构体、端点枚举与权限矩阵）及 `internal/core`（6 路切片投影、排期、轨迹折叠、双向链接、收件箱、农场帧计算、Cron 与双语词典）。
  3. 完成 `internal/storesql`：实现全部 37 张表读写服务与启动期 `VerifySchema` 列级强校验。
- **准出红线**：
  - Go 版 `internal/storesql` **直接挂载 M0 导出的真实 Rust `server.db` 文件**，`VerifySchema` 零差异通过；
  - Go 版 `internal/core` 跑通全部存量投影 Golden 测试，输出的 6 路切片 JSON 与 Rust 版**字节级（Canonical JSON）100% 一致**。

### M2：自研 `kit/crdt` 协同内核、Note 3+1 原语与富文本/媒体领域核
- **核心交付**：
  1. 完成自研纯 Go **`kit/crdt`**（FugueMax 文本 + MoveTree 分数索引无环树 + LWWMap + `CommitMeta` + `UndoOrigin` 选择性撤销 + `TextRangeAnchor` 游标解析）。
  2. 完成 `internal/note`（`doc`/`base`/`canvas`/`media` 原子目录读写、`expected_hash` 乐观锁、`note_suggestion` 人机防覆盖、Base 公式引擎/四视图投影/工单验收表锁、`entity_link` 图谱提取、`PresenceHub` 与纯 Go HTML 导出）。
  3. 完成 `kit/markdown`（流式边界扫描 + `goldmark`）、`kit/shiki`（`chroma/v2`）、`kit/audio` 与 `internal/media`（媒体校验、11 状态任务机、MOSS Live 协议状态机与 `wazero` `opus.wasm` 编解码集成）。
- **准出红线**：
  - `kit/crdt` 通过 `pgregory.net/rapid` **10,000 轮多节点随机网络分区、乱序移动成环攻击与交错 `origin` 撤销收敛性属性测试**（`-race` 零告警）；
  - 直接读取存量 `<storage>/note/<id>/` 真实笔记目录，Markdown 往返与 Base 视图投影结果与 Rust 金标完全一致。

### M3：自研 Durable Agent、OAR 编排与全量无头 Server + CLI 贯通
- **核心交付**：
  1. 完成 `kit/js`（`goja` 沙箱）、`kit/oar`（Claude / Codex / ACP 进程驱动与 MCP 协议栈）、`kit/agent` 与 `internal/agent`（三协议族模型故障转移、6 阶段 Durable SQL 状态机、`Safe`/`Unsafe` 工具崩溃恢复、上下文压缩、Deep Search SSRF 守卫、无工具 Grader 验收、执行机池）。
  2. 完成 `internal/workspace`、`internal/server`（不可变组合根 `app.go`、穷尽路由 `router.go`、`StateFeed` 6 路推送、HTTP `127.0.0.1` 主门、Tailscale/LAN 受控远程配对门、`/mcp` 网关与 L4 `orchestration/` 全跨域流程）。
  3. 完成 `cmd/vibevalley-server` 与 `cmd/vibevalley-cli`（`alecthomas/kong` 驱动，100% 兼容 `server.json` 与 `auth.json`）。
- **准出红线（关键架构拐点）**：
  - **真机替换服务端大考**：停掉原 Rust 服务端，在真实 `~/.vibevalley` 家目录拉起 Go 版 `vibevalley-server`：
    1. 存量 `apps/mobile` 客户端扫码配对与断线 `Last-Event-ID` 续读 SSE **零修改完美工作**；
    2. 真实派发工单拉起 Git worktree、执行编码会话、调用 `/mcp` 笔记与验收表工具、崩溃重启自动恢复全链路跑通。

### M4：`mygo/ui` 原生设计系统、GPU 终端与桌面窗口外壳
- **核心交付**：
  1. 建立 `kit/ui` 三层原生 GPU 组件体系（复刻 VibeValley 设计令牌、亮暗主题切换、弹簧/缓动曲线、`VIBEVALLEY_NO_ANIMATION=1` 静默开关、114 枚 `ui.Path` 矢量图标、留存文本布局缓存、虚拟化 `List`/`Table`/`Tree`、锚定浮层与全局唯一 `LayerStack`）。
  2. 完成跨平台 GPU 终端组件：`kit/pty`（Unix + Windows ConPTY）+ `kit/termvt` + `kit/term` + `kit/ui/surfaces/terminal`（120fps 字形批处理渲染、IME 中文输入、选区复制、OSC 超链接跳转）。
  3. 完成 `internal/desktop` 4 层宿主外壳：
     - `platform`：MyGo 主窗口、系统菜单栏、状态栏托盘、全局快捷键、置顶无边框透明灵动岛浮窗（替代 Swift `apps/island`）及纯 Go HTTP `Range` + SHA-512 + 签名校验原子自更新器；
     - `bridge`：`Mode::Embedded`（进程内直连 `StateFeed` 原子指针与 `Router`）与 `Mode::Remote`（连远端 HTTP+SSE）一键热切，外壳自身布局写入独立 `state.db`；
     - `vdp`：内建 VDP 自动化验收调试门（`VIBEVALLEY_DEBUG_PORT` + `0600` 随机令牌 `debug.json`，支持路由驱动、控件语义检索与离屏 GPU 帧回读 PNG 截图）。
- **准出红线**：macOS、Windows、Linux 三端交叉编译均一次产出原生桌面窗口，冷启动首帧 `< 80ms`，闲置静止时 CPU `< 0.2%`，GPU 终端通过 vttest 核心转义序列与中文 IME 输入实测。

### M5：业务工作台全量原生视图点亮（彻底替代 11.7 万行 `nsh` TSX）
- **核心交付**：在 `internal/desktop/views` 与 `internal/rich` 上基于 `kit/ui` 完成全部核心业务页面：
  1. **看板与工单域**：工单状态机流转、显式拖拽状态机、排期视图、工单芯片与隐藏验收表进度联动；
  2. **会话、轨迹与代码审查域**：6 阶段 Agent 实时流式轨迹树、流式 Markdown / 代码高亮渲染、Git Worktree 文件树与并排/内联 GPU Diff 查看器；
  3. **频道、主助手与统一收件箱域**：多模态 Composer、乐观发送防回弹、`NoteCard` 卡片、收件箱批处理；
  4. **Note 块级文档与 Base 四视图域**：`/notes` 页面树、块级富文本协同编辑器（接入 `kit/crdt` 实时游标、`note_suggestion` 采纳/拒绝批注条、按 `origin` 一键撤销 Agent 改动）、Base 表格/看板/画廊/列表四视图与公式单元格；
  5. **设置、模型路由与远程访问域**：供应商密钥配置、13 厂商三协议族连接测试、LAN/Tailscale 二维码/一次性配对码管理、DevTools 诊断面板（`VIBEVALLEY_DEBUG=1`）。
- **准出红线**：桌面端不启动任何 WebView 进程（系统活动监视器确认零 WebKit/WebView2 辅助进程），全工作台交互经 VDP 脚本自动化跑通。

### M6：重图形引擎、Pixelcore 像素江南农场、实时语音与三端打包
- **核心交付**：
  1. **Pixelcore 江南像素农场 (`kit/pixel`)**：将 2:1 等距像素农场、开场画、角色工位动画（`plays` 瞬态拼入 `farm` 切片）与 2D 光影全部跑在 `mygo/ui/shader` + `ui.Canvas` 上，衔接 `kit/audio` + `mygo/audio` 16-bit 拟音。
  2. **白板、图表、画布与 Dolly 动效 (`kit/{gfx,whiteboard,chart,canvas,pele,dolly,genui}`)**：全部接入 `mygo/ui` `ui.Painter` 矢量直绘；打通语音助手 `CanvasGuidance`（`focus` / `highlight`）经 `NotePresence` 驱动白板平滑镜头跟随。
  3. **MOSS Live 实时全双工语音 (`kit/voiceio`)**：接通 `purego` 系统硬件 AEC 麦克风采集/播放互斥租约、100ms 切片 `played_audio_ms` 打断上报、网络闪断 3 次自动 `resume` 与 5 分钟静音保护。
  4. **三端分发流水线**：纯 Go 打包脚本生成 macOS `.app`/DMG（含 Developer ID 签名与公证）、Windows `.exe`/MSIX 安装包、Linux AppImage/tar.zst。
- **准出红线**：农场场景在 Mac (Metal) 与 Windows (D3D11) 稳定 60/120fps 且开启 `VIBEVALLEY_NO_ANIMATION=1` 可一键静默；实时语音全双工外放不自激打断。

### M7：全量实机取证、旧栈清零与棘轮锁死（Cutover & Purge）
- **核心交付**：
  1. 对照 `.agents/skills/vv-acceptance/SKILL.md` 在隔离实例上跑完服务端 CLI、全场景 VDP 离屏截图与语音/媒体沙箱全套验收取证。
  2. **执行彻底减法**：单次原子提交删除 `Cargo.toml`、`Cargo.lock`、`v/`、`crates/`、`apps/mac/`、`apps/island/`、`apps/shim/`、`packages/{protocol,ui,i18n,vdp}/`、`pnpm-workspace.yaml`、`package.json`、`vite.config.ts`（若 `apps/mobile` 与 `apps/site` 仍留同仓则收拢至独立子目录，否则仓库彻底变为 100% 纯 Go 仓）。
  3. 更新根 [AGENTS.md](AGENTS.md)、[docs/architecture.md](docs/architecture.md) 与 `docs/subsystems/*.md` 全部文档地图，收紧 `ward.lock` 棘轮水位。

---

## 7. 数据与对外协议零损兼容清单

迁移全过程严守**「内部重构翻天覆地，外部资产纹丝不动」**：

| 兼容维度 | 存量格式 / 契约 | Go 版保障措施与自动核验手段 |
|---|---|---|
| **主数据库 `server.db`** | SQLite WAL（30 业务表 + 2 机制表 `outbox_item`/`seq_counter` + 6 Durable 表）及可选 PG | **不改任何表名、列名、主键格式或外键语义**。严格注意 SQLite 类型细节：时间戳精确对齐存量毫秒/秒级整数或 ISO8601 文本编码，布尔列对齐 `0/1` 整数，`seq_counter` 单调递增不断号；M1 编写双向读写交叉测试（Rust 写 → Go 读改 → Rust 再读校验通过） |
| **桌面壳状态 `state.db`** | `~/Library/Application Support/VibeValley/state.db` | macOS 延续原路径无缝继承窗口尺寸、分栏比例与最近工作区；Windows 落 `%AppData%\VibeValley\state.db`，Linux 落 `$XDG_STATE_HOME/vibevalley/state.db` |
| **家目录与安全凭据** | `~/.vibevalley/{server.json, auth.json, config.json, settings.json}` | JSON 键名（`camelCase` / `snake_case` 标签逐字段核对）100% 一致；写文件强制 `0600` 权限 + 同目录临时文件原子 `os.Rename` |
| **Note 托管目录** | `<storage>/note/<note_id>/{manifest.json, structure/, asset/}` | 保持目录结构、哈希算法（`expected_hash`）与 `.` 前缀派生缓存（`.preview.json`）隔离规则不变；`kit/crdt` 快照单独存为 `.collab.v2`，首次打开旧笔记发现无 `.collab.v2` 时自动从 `manifest.json` + `structure/` 无损构建初始协同树 |
| **HTTP / SSE / MCP / 远程门** | `POST /api/v1/<path>`、`GET /api/v1/slice/{name}`、`Last-Event-ID`、`/mcp`、`vibevalley://pair` | 保持全部端点路径、Bearer 鉴权头、SSE `event:`/`id:`/`data:` 帧格式、错误信封（`code`/`bizCode`/`message`/`traceId`）字节级兼容，确保外部 CLI 与 `apps/mobile` 免升级直连 |

---

## 8. 核心技术风险识别与对冲预案

| 风险项 | 严重度 | 触发根因 | 工程对冲方案（前置于对应里程碑） |
|---|---|---|---|
| **1. Go GC 在 120fps GPU UI + 流式 Token 洪峰下的帧时间抖动** | 高 | 即时模式每帧构建布局树或高频 Markdown 流式切片若产生大量短命堆对象，可能引发 GC 辅助标记（Mark Assist）卡顿 | ① `kit/ui` 引入每帧复用的线性分配器 `FrameArena`（帧末 `Reset()` 零 GC 扫描）；② `StateFeed` 按帧节拍（16ms/8ms）合并脏推送；③ 桌面进程启动默认注入调优 `GOMEMLIMIT` 并监控 `kit/telemetry` 帧耗时直方图（超 16ms 自动记入卡顿黑盒） |
| **2. `mygo/ui` 在复杂富文本块编辑、中日韩 IME 候选窗定位与双向混排上的边界缺陷** | 高 | 原生自绘 UI 脱离浏览器排版引擎后，多行富文本跨块选区拖拽、CJK 输入法光标跟随与字体回退链（Fallback Chain）最易踩坑 | **在 M4 首周做「破坏性原型（Spike）」**（先不写业务页面，直接用长篇中英 Emoji 混排 + 搜狗/系统拼音输入法 + 跨块选区压力轰炸 `mygo/ui`）：若内置 `ui.TextArea` 不足以承载多块协同富文本，立即在 `kit/ui/editor` 基于 `uniseg` + `x/image/font/sfnt` + MyGo IME 钩子自建块级文本排版视图，绝不带病进入 M5 |
| **3. 自研 `kit/crdt` 在极端并发移树与选择性 `UndoOrigin` 下的状态分叉** | 中高 | 树移动防环与局部来源撤销交织时，边界条件极易遗漏因果依赖 | ① 严格实现学术界已形式化证明的 FugueMax 与 Kleppmann 2021 Move-Tree 论文原版不变量，不做拍脑袋魔改；② 在 M2 用 `rapid` 跑千万次随机操作序列模糊测试（断言任意排列投递后所有副本 `DocSnapshot` 严格相等） |
| **4. `modernc.org/sqlite` 在高频并发写入下的锁竞争或转译器边缘差异** | 中 | 纯 Go 转译版单连接原始 CPU 吞吐约为原生 C 的 40%–60% | ① 严格执行 `writePool(1)` + `readPool(N)` + `WAL` + `Outbox` 微批合并；② `kit/db` 底层完全面向标准接口编程，保留 `ncruces/go-sqlite3`（基于 `wazero` 运行官方未修改 C SQLite）作为单行构建标签热备切换方案 |
| **5. Windows / Linux 首次原生交付的系统差异（字体缺失、路径分隔符、音频驱动）** | 中 | 存量代码存在 macOS 假设（POSIX 路径、Apple 字体名、AppKit 概念） | ① `cmd/ward` 封禁硬编码 `"/"` 路径拼接（强制 `filepath.Join` 与 `path` URL 分隔分离）；② `assets/` 内嵌开源等宽与 UI 基础字体子集并建立三端 CJK 系统字体自动探测回退表（苹方 → 微软雅黑 → Noto Sans CJK） |

---

## 9. 完工交付硬证据标准（对照 `AGENTS.md` 重构红线）

在 M7 提请最终切流合并时，必须随同交付以下 **4 项可机检硬证据**：

1. **Before / After 真实模块拓扑图**：由 `cmd/ward` 基于真实 `go.mod` 与包导入图自动导出 `kit/*` → `internal/{protocol,core}` (L0) → `internal/{note,media,agent}` (L1) → `internal/storesql` (L2) → `internal/{server,cli,desktop}` (L3/L4) 零环 DAG 证明。
2. **静态归零与量化对比表**：
   - 旧栈残留归零：`.rs` / `.tsx` / `.ts` / `.swift` / `.m` / `.metal`（除保留的独立 `apps/mobile`、`apps/site` 外）文件数 `= 0`；`CGO` 依赖数 `= 0`（`go list -f '{{.CgoFiles}}' ./...` 全空）；
   - 工程效能对比：全仓总代码行数预期从 **~106 万行收敛至 ~32–38 万行纯 Go**（净减 >60% 跨栈胶水与生成物），三方直接依赖收敛至 **~18 个纯 Go 包**，全量冷编译 `< 15s`，桌面冷启动达可交互态 `< 100ms`。
3. **防回退门禁棘轮锁死**：`ward.toml` 与 `ward.lock` 全量接管 Go 代码库（分层禁令、禁 `CGO`、禁门内 `any`/`map[string]any`、禁裸 `go func`、禁裸 `fmt.Print*`、禁 `team` 驱动下渗桌面/CLI，违规基线全部锁死为 `0`）。
4. **全分层测试与实机 VDP 验收证据**：
   - `CGO_ENABLED=0 go test -race ./...` 全绿（含 `testing/synctest` 虚拟时钟并发测试与 `rapid` 属性测试）；
   - 挂载真实存量 `server.db` 跑通服务启动、工单执行、Note 协同、`apps/mobile` 远程联调，以及全场景 VDP 实机 GPU 帧回读截图对照报告。
