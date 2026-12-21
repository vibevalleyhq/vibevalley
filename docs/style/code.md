# 代码风格

适用于全仓库 Go 1.27 代码（`cmd/`、`internal/`、`pkg/`、`gui/`、`tests/`）；Swift 灵动岛代码（`apps/island/`）遵循 Swift 6 惯例，叫法与注释原则相同。命名另见 [naming.md](naming.md)。

## 格式与静态检查

- Go 格式交 `gofmt`（`make fmt`），静态检查交 `go vet ./...`、`mygo vet .`、`go run ./cmd/ward guard` 与 `go run ./cmd/ward modernize`（统一收口在 `make check` / `make lint`）。
- Markdown 表格写 `|---|`，本地链接使用相对当前文件的有效相对路径，由 `go run ./cmd/ward docs` 校验。
- 坚守 `CGO_ENABLED=0`；系统底层桥接统一走 `purego`，不在生产包导入 `"testing"`。

## 叫法

- 代码、接口与服务端文档用实际概念（`Issue`、`Session`、`Repo`，[概念](../concepts.md)），不用农场皮肤隐喻；种地隐喻只留在 `gui/pages/farm/farm.go`、`gui/engine/`、`internal/game/` 与 `internal/server/domain_game.go`。
- 用户文案放 `locales/zh-Hans.json` 与 `locales/en.json`，改后跑 `make i18n-gen` 生成 `locales/catalog_gen.go` 并经 `make i18n-check` 校验；用语照 [用语表](../README.md#用语)；代码注释用英文。

## 空值与边界解码

- 外部输入（HTTP JSON、CLI 参数、`settings.json`、MCP 工具载荷）在边界一次解码为强类型 Go 结构体，门内不传 `map[string]any`（[模块设计](module-design.md)）。
- 可选字段使用指针 `*T` 或显式枚举类型，避免用模糊字符串或零值掩盖「未提供」与「显式为空」的区别。
- 闭合词集定义为命名 Go 字符串类型 + 常量集合（如 `protocol.IssueStatus`、`protocol.InstallationStatus`），不依赖子串匹配判断枚举值。

## 注释

只写不看就会改错的信息；代码能说清的不写。每条一两句，直接陈述事实，不用「This function …」。改代码时同步更新或删除失效注释，不复述文档。

### 宜写

| 类别 | 例子 |
|---|---|
| 为什么 / 不显然的坑 | `// A worktree with changes stays where it is: removing it would lose them.` |
| 顺序、锁与安全边界 | `// Release mu before git subprocess so UI reads never block on disk I/O.` |
| 格式、单位、特殊值与跨处同步 | `// 0..1, 0.5 is noon.` / `// Must match ReleaseManifest in gui/host/updater/updater.go.` |
| 门禁豁免与原因 | `//ward:allow <rule> -- <reason>` |

### 不宜写

不写复述名字/代码、文件头废话、大段分隔线、测试旁白、历史出处或旧技术栈叫法；属于架构推理的说明应放入 [文档地图](../README.md) 或 [子系统文档](../subsystems/README.md)。
