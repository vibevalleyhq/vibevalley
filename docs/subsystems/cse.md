# 代码自省引擎（`cse`）

`pkg/cse` 与 `cmd/cse`（Code Self-Examination）是仓库的零 CGO 七维反熵增自省引擎，用静态图论、AST/`go/types` 度量、深模块 `doc.go` + `api.go` 海关与单向棘轮抑制 AI 编码的结构退化。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 四类策略治理、七维反熵增与深模块防穿透门禁（`guard`/`modernize`/`docs`/`doctor`/`metrics`/`all`） | `sqlc` 代码生成与启动表列核验（[地基](foundation.md) `internal/store`） |
| 依赖图、同层子系统回环、传递爆炸半径与自注册规则自省（`graph`/`rules`） | 词典生成与 MyGo 视图检查（`mygo i18n/vet`，[客户端](app.md)） |
| 15 命名空间高水位单向棘轮（`cse.lock`）与声明式边界配置（`cse.toml`） | Swift 灵动岛构建与测试（`make island-test`，[客户端](app.md)） |
| 发版通道元数据与 `.app` 归档安全核验（`cse pkg`） | 隔离真实进程、VDP 与媒体沙箱实机验收（`vv-acceptance`） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/cse/` | Ring 0 通用自省深模块（自举 `doc.go` + `api.go`）：`Snapshot`、拓扑与同层 SCC、深模块海关与防穿透、分角色复杂度、接缝与 C4 豁免、Uber 命名与词汇围栏、`modernize`、文档预算与统一棘轮 |
| `cmd/cse/` | VibeValley 与 MyGo 单轨规则、`pkg/x/*` 纯度、GUI 能力绕过守卫、CLI 与 `pkg` 发版辅助 |
| `cse.toml`、`cse.lock` | 四类模块角色、`[[deep_modules]]` 边界与弹性包络、四级文档预算、`[package_docs]` 与 15 维棘轮账本 |
| `Makefile`、`.github/workflows/ci.yml` | 构建 `build/tools/cse`，在 `make lint`、`make check` 与 CI 执行 `cse all --strict` |

## 四类治理策略与深模块防穿透模型

```mermaid
flowchart LR
  CFG["cse.toml + cse.lock"] --> SNAP
  REPO["Go 源码 · 构建标签 *.go · *_test.go · locales · docs"] -->|"1x packages.Load + 1x Walk"| SNAP["Immutable Snapshot"]
  SNAP --> T1["1. 全局零容忍<br/>DAG · 同层子系统环 · pkg/x 纯度 · 伪分片名 · doc.go 纯度 · 皮肤围栏 · 深模块穿透"]
  SNAP --> T2["2. 分角色弹性范围<br/>算法/图形深模块按需放宽 CC/包体量 · 默认 CC<=25 / 嵌套<=5 / 文件<=1500L"]
  SNAP --> T3["3. 明确提倡的模式<br/>pkg/x 与设计/协议高扇入单源 · 组合根集中扇出 · C4 窄接口豁免"]
  SNAP --> T4["4. 深模块 doc.go + api.go 海关<br/>非 api.go 零导出 · 句柄零可变公开字段 · 禁子包穿透 · 禁底层类型过境 · Uber 命名"]
  T1 & T2 & T3 & T4 --> JUDGE["双模式裁决<br/>硬不变量 0 容忍 + 存量指标 cse.lock 单向棘轮"]
```

## 模型和不变量

- **单遍不可变快照（`Snapshot`）**：`LoadSnapshot` 剥离宿主陈旧 `GOROOT`/`GOTOOLDIR` 并强制 `CGO_ENABLED=0`，只做 1 次 `go/packages` 类型加载与 1 次磁盘遍历，并发复用 AST、`TypesInfo`、非当前 OS 构建标签 `*.go` 与 `*_test.go`。
- **① 全局零容忍防线**：
  - **回环与边界**：Ring 0 → L4 `layer-dag`、5 域与跨页横向隔离、移动端隔离、`dead-package`；按 `(Layer, Subsystem)` 同层跑 Tarjan SCC 将同层子系统回环（`subsystem-cycle`）升为 0 容忍硬门禁；UI 层禁 `render`/`OnHover`/`myui.Effect` 自写信号环。
  - **纯度与能力边界**：`zero-cgo`、`banned-dep`、`core-purity`、`pkg-x-purity`（`pkg/x/*` 零包级 `var`/协程/`os.*`/`time.Now()`/非 `pkg/x` 本地依赖）、`deep-capability-bypass`（`gui/design`、`gui/components/*`、`gui/pages/*` 禁止绕过 `gui/host/*` 直调 `os/exec`/`database/sql`/`fsnotify`）、`no-unguarded-purego-register` 与单一存储 `WriteTx` / SSOT。
  - **卫生与词汇**：`no-shard-filename`（零容忍拦截 `*2.go`/`*_extra.go`/`helpers.go`/`ux_polish.go`）、`doc-go-purity`（`doc.go` 仅含 `// Package <name>` 注释，零 `import`/声明）、`uber-naming`（全局零容忍 `*Impl` 与 `I*` 接口前缀）、`lexicon-forbidden-term` / `lexicon-skin-leak` / `no-ui-glyph-chars`、`modernize/*`、`AGENTS.md` 硬字节预算与孤儿/归属文档检查。
- **② 分角色弹性范围**：单文件放宽至 `1,500` 行，默认函数 `CC ≤ 25`、嵌套 `≤ 5`、单包 `≤ 15,000` 行 / `30` 文件、单结构体方法散落 `≤ 10` 文件；对 `[[deep_modules]]` 中声明的算法/编译器/图形内核（如 `pkg/pele`、`pkg/motion`、`pkg/canvas`、`internal/note`）开放合理的内部 `max_func_cc`/`max_pkg_lines`/`max_pkg_files` 弹性包络，不再把核心算法误判成债。
- **③ 明确提倡的模式**：
  - `global_utility`（`pkg/x/*`）与 `contract_vocab`（`internal/protocol`、`pkg/sessionmodel`、`gui/design`、`gui/components/*`、`gui/state`）的高扇入 `Ca` 作为正向单源健康度展示；
  - `composition_root`（`internal/server`、`internal/cli`、`gui/desktop`、`gui/mobile`、`cmd/*`）允许高扇出 `Ce` 集中装配；
  - `advocated_c4_seam_prefixes` 中的 C4 外部/硬件/传输窄接口（`≤ 4` 方法）从 `single_impl_interfaces` 豁免，只拦截业务内部 C1 假接口。
- **④ 深模块 `doc.go` + `api.go` 海关与四防穿透**：
  - `deep-subpackage-penetration`（零容忍）：外部禁绕过根门面直导未列入 `public_subpackages` 的深模块内部子包；
  - `deep-facade-strict` / `ratchet/deep-non-facade-exports`：`strict_facade = true` 深模块（首批认证 `pkg/cse`、`pkg/pele`、`pkg/motion`、`gui/host/workspace`）强制 `doc.go` + `api.go` 且非 `api.go` 零顶层导出；存量深模块锁入棘轮只降不升；
  - `deep-opaque-handle`：`api.go` 有状态句柄结构体禁导出可变 `sync`/`atomic`/`chan`/`map` 字段；
  - `deep-signature-leak` / `ratchet/deep-signature-leaks`：类型防火墙扫描公开签名，阻断被封装底层包类型过境（如 `internal/store` 封装 `pkg/db`）；
  - `uber-naming` / `ratchet/uber-naming`：`strict_facade` 的 `api.go` 零容忍包名口吃、缩略词混写、`*Manager`、不合规 `Error`/`Err*` 与内存 `Get*`；存量锁入棘轮。

## 怎么验证

- `go test ./pkg/cse/... ./cmd/cse/...`
- `go run ./cmd/cse all --strict`
- `go run ./cmd/cse metrics`、`go run ./cmd/cse rules --json`、`go run ./cmd/cse graph --json`
