# AGENTS.md：文档规矩与预算

仓库采用**双层 SSOT**：未上线规划放 Issue 看板，已上线架构与取舍沉淀进 `docs/subsystems/*.md`。

## 一个事实一个家

| 层 | 负责 | 不放 |
|---|---|---|
| 根 [AGENTS.md](AGENTS.md) | 全局红线、高频命令与路由 | 目录细节、已机检细则、例子与故事 |
| 子目录 `AGENTS.md`（[crates/AGENTS.md](crates/AGENTS.md)、[apps/AGENTS.md](apps/AGENTS.md)、本文） | 仅属该目录的机检外规矩 | 根目录已有的 |
| [docs/README.md](docs/README.md) | 唯一手工文档地图与用语表 | 文档正文与第二份索引 |
| [architecture.md](docs/architecture.md) · `docs/subsystems/*.md` | 分层地图与子系统现状（边界、不变量、取舍） | 历史日期、过程流水账、待办计划 |
| `docs/design/`、`docs/style/`、`docs/reference/` | 设计系统、写法规范与生成参考表 | 业务实现细节 |

## 上下文预算（由 `doc-links.ts` 与 `skills.ts` 机检）

| 层级 | 范围 | 上限 | 执法 |
|---|---|---|---|
| **L1 常驻** | 根 `AGENTS.md` / Skill `description` | `AGENTS.md` ≤ **5 KB**；单条 ≤ **300 B**，合计 ≤ **1.2 KB** | 硬门禁 |
| **L1.5 目录** | `crates/`、`apps/`、`docs/` 的 `AGENTS.md` | 单文件 ≤ **3 KB** | 硬门禁 |
| **L2 Skill** | `.agents/skills/*/SKILL.md` / `references` / 全目录 | 单篇 ≤ **5 KB** / **6 KB**，全目录 ≤ **25 KB** | 硬门禁 |
| **L3 参考** | `docs/subsystems/` / 其余 `docs/` | **8 KB** / **15 KB** | 软预警 |

## 写法与检查

- **只写现状**：不写历史日期或过程流水账；改代码同步改文档；链接一律从仓库根起（禁 `../`、`./`、`/`）。
- **检查命令**：改完跑 `just check --only docs`（涵盖 `doc-links.ts`、`skills.ts`、`glossary.ts`）。
