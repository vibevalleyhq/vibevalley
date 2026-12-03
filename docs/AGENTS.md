# AGENTS.md：文档规矩与预算

本文件定义文档放哪、写什么及四档上下文预算。仓库采用**双层 SSOT**：未上线规划放 VibeValley Issue 看板，已上线架构与取舍沉淀进 `docs/subsystems/*.md`（理由见 [工程流程](docs/subsystems/process.md#为什么这样)）。

## 一个事实一个家

| 层 | 负责 | 不放 |
|---|---|---|
| 根 [AGENTS.md](AGENTS.md) | 全局红线、高频命令与路由表 | 局部目录细节、已机检细则、例子与故事 |
| 子目录 `AGENTS.md`（[crates/AGENTS.md](crates/AGENTS.md)、[apps/AGENTS.md](apps/AGENTS.md)、本文） | 仅属该目录的规矩 | 根目录已有的 |
| [docs/README.md](docs/README.md) | 唯一手工文档地图与用语表 | 文档正文与第二份索引 |
| 教程：[guide.md](docs/guide.md)、[development.md](docs/development.md) | 按步骤走到结果 | 全量参考表与设计理由 |
| [architecture.md](docs/architecture.md) | 分层、状态流、接口与存储地图 | 子系统细节 |
| `docs/subsystems/*.md`（[模板](docs/subsystems/README.md)） | 子系统现状：边界、位置、不变量、流程、为什么这样、放弃的路 | 过程日期、教学步骤、待办计划（只用 `#NN` 索引 Issue） |
| `docs/concepts.md`、`docs/reference/` | 概念与生成参考表（`capabilities.md`、`primitives.md`） | 已有子系统正文 |
| `docs/design/`、`docs/style/` | 设计系统（[README](docs/design/README.md)）与写法规范 | 业务实现细节 |
| 包 `README.md` 与代码注释 | 包对外约定；代码不显然的约束（[code.md](docs/style/code.md#注释)） | 复述代码与推理过程 |

## 文档预算与重写触发

| 层级 | 范围 | 预算上限 | 执法 |
|---|---|---|---|
| **L1 强常驻** | 根 `AGENTS.md`<br>Skill `description` | `AGENTS.md` ≤ **10 KB**<br>单条 ≤ **300 B**，全仓合计 ≤ **3 KB** | 硬门禁（`doc-links.ts`、`skills.ts`） |
| **L1.5 目录常驻** | `crates/`、`apps/`、`docs/` 的 `AGENTS.md` | 单文件 ≤ **5 KB** | 硬门禁（`doc-links.ts`） |
| **L2 按需 Skill** | `.agents/skills/*/SKILL.md`<br>`references/*.md`<br>`.agents/skills/` 总量 | `SKILL.md` ≤ **5 KB**<br>`references` ≤ **6 KB**<br>全目录 ≤ **65 KB** | 硬门禁（`skills.ts`） |
| **L3 深度参考** | `docs/subsystems/`<br>其余 `docs/{style,design}/` 与顶层文档（除 `README.md`） | 子系统 **8 KB**<br>其余单篇 **15 KB** | 软预警（只报不拦） |
| **L4 机器生成** | `docs/reference/`、`docs/upstream/` | 豁免 | 不设限 |

撞预算、核心前提翻转或出现前后矛盾时，**禁止局部凑字数打补丁**，照 [vv-docs](.agents/skills/vv-docs/SKILL.md) 通读全文做减法重写。

## 怎么写与验证

- **只写现状**：不写历史日期、「以前/以后」或过程流水账；改代码同一改动同步改文档。
- **仓库根相对链接**：一律写 `[工单](docs/subsystems/issue.md)`，禁 `../`、`./` 或 `/` 开头。
- **文风与用语**：照 [writing.md](docs/style/writing.md) 与 [用语表](docs/README.md#用语)，结论在前，只给改变行为的句子加粗。
- **检查命令**：改完文档或 Skill 跑 `just check --only docs`（涵盖 `doc-links.ts`、`skills.ts`、`glossary.ts`）。
