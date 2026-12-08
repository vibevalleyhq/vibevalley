# AGENTS.md：文档规矩与预算

仓库采用**双层 SSOT**：未上线规划放 Issue 看板，已上线架构与取舍沉淀进 `docs/subsystems/*.md`。

## 一个事实一个家

| 层 | 负责 | 不放 |
|---|---|---|
| 根 [AGENTS.md](../AGENTS.md) | 全局红线、高频命令与路由 | 目录细节、已机检细则、例子与故事 |
| 本文件（[docs/AGENTS.md](AGENTS.md)） | 文档层规矩与上下文预算 | 根目录已有的红线 |
| [docs/README.md](README.md) | 唯一手工文档地图与用语表 | 文档正文与第二份索引 |
| [architecture.md](architecture.md) · `docs/subsystems/*.md` | 分层地图与子系统现状（边界、不变量、取舍） | 历史日期、过程流水账、待办计划 |
| `docs/design/`、`docs/style/`、`docs/reference/` | 设计系统、写法规范与参考表 | 业务实现细节 |

## 上下文预算（由 `go run ./cmd/ward docs` 机检）

| 层级 | 范围 | 上限 | 执法 |
|---|---|---|---|
| **L1 常驻** | 根 `AGENTS.md` | ≤ **5 KB** | 硬门禁 |
| **L1.5 目录** | `docs/AGENTS.md` | ≤ **3 KB** | 硬门禁 |
| **L2 Skill** | `.agents/skills/*/SKILL.md` / 全目录 | 单篇 ≤ **5 KB**（5,120 B），全目录 ≤ **25 KB**（25,600 B） | 硬门禁 |
| **L3 参考** | `docs/subsystems/` / 其余 `docs/` | **8 KB** / **15 KB** | 软预警 |

## 写法与检查

- **只写现状**：不写历史日期或过程流水账；改代码同步改文档；本地 Markdown 链接一律使用相对当前文件的有效相对路径，避免断链与失效锚点。
- **Agent 入口约定**：根目录 `CLAUDE.md` 仅作指向 `AGENTS.md` 的薄入口，`.claude/skills` 软链至 `.agents/skills`，所有操作型 Skill 统一维护在 `.agents/skills/`。
- **检查命令**：改完文档或 Skills 后运行 `go run ./cmd/ward docs` 与 `just check`。
