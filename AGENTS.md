# AGENTS.md

VibeValley 是本机原生 AI 编码 agent 工作台（纯 Go `mygo` 服务端/CLI/GPU 桌面端与 iOS/Android 移动端，坚守无 CGo 源码 `CGO_ENABLED=0` + macOS Swift 刘海灵动岛 `apps/island`），外层另有纯 Go `gui/engine` 3D Low-Poly 赛博江南机房农场皮肤（[概念](docs/concepts.md)）。改代码前按需看 [architecture.md](docs/architecture.md)。

## 目录

```
pkg/agent/ · audio/ · cache/ · canvas/ · chart/ · core/ · crdt/ · db/ · dolly/ · featureflags/ · genui/ · gfx/ · js/ · markdown/ · net/ · oar/ · pele/ · shiki/ · telemetry/ · vfs/ · voiceio/ · whiteboard/
gui/design/ · widgets/ · engine/ · components/ · state/ · host/ · shell/ · pages/ · desktop/ · mobile/
internal/agent/ · cli/ · client/ · core/ · env/ · game/ · media/ · note/ · protocol/ · server/ · store/
cmd/vibevalley/ · vibevalley-mobile/ · vibevalley-server/ · vibevalley-cli/ · ward/
apps/island/
assets/ · design/ · docs/ · locales/ · tests/ · .agents/skills/
```

## 命令

```bash
make check                                 # lint（go vet + mygo i18n/vet + ward all）+ team 构建 + go test ./...
make lint                                  # 仅跑静态检查（不跑单测）
make sqlc                                  # 生成 internal/store/{sqlite,postgres}/generated sqlc 代码
make build                                 # 编译全部 Go 二进制（CGO_ENABLED=0）
make dev                                   # 启动 MyGo 桌面端
make dev-server                            # 启动独立服务端
make mobile-build-sim                      # 构建 iOS Simulator 移动端 .app
make mobile-dev                            # 在 iOS 模拟器（默认 iPhone Duo）运行移动端
make island-build                          # 构建 macOS Swift 灵动岛
make island-test                           # 运行灵动岛单元测试
go test ./internal/<pkg>/...               # 单跑受影响 Go 包测试
make help                                  # 查看全部命令
```

## 红线（仅留机检拦不住的约束）

- **先做减法，内部不留兼容**：改名、改形状、改落盘格式直接改，不写兼容层或旧数据兜底（对外 HTTP `v1` 与首次公开发布后的前向数据库迁移除外）。
- **单一存储与切片投影**：持久化只经 `internal/store`（与客户端 `internal/store/client`），不直接消费 `internal/store/{sqlite,postgres}` 生成代码或维护内存影子库；桌面 UI 通过 `StateFeed` 6 路不可变切片直读，不折业务状态（[核心状态](docs/subsystems/core.md)）。
- **进门解码一次，深模块窄接口**：外部输入在边界一次解码为强类型 Go 结构体，门内不传弱类型 `map[string]any`、不为单实现抽接口；坚守 `CGO_ENABLED=0`（系统底层桥接统一走 `purego`）。
- **先有概念，再有皮**：代码和接口用真实业务概念，种地隐喻只留在农场皮肤与游戏模块（[用语表](docs/README.md#用语)）。
- **本地安全与密钥**：服务端默认仅听 `127.0.0.1`，执行会话只在工作区开工；`settings.json` 与真实密钥不进仓库、日志或文档。
- **两败验前提，先问边界再开工**：同一门禁基于同一前提连败 2 次强制停手证伪前提；失败策略、并发重复或规模上限不清时先问用户。
- **分层验收与双层 SSOT**：先跑最窄 `go test` 与 `make check`；分支与 PR 照 [vv-pr](.agents/skills/vv-pr/SKILL.md)。未上线规划放 Issue 看板，改行为同改 `docs/subsystems/`。

## 路由

- 文档与预算：[docs/AGENTS.md](docs/AGENTS.md) · Skills：[.agents/skills/README.md](.agents/skills/README.md)。
