# AGENTS.md：文档的规矩

本文定义文档放在哪、怎么写。约定照 [DeepSeek Harness 的文档规矩](https://github.com/deepseek-ai/deepseek-harness/blob/master/docs/AGENTS.md)，按 VibeValley 的大小删减；理由见[工程流程](docs/subsystems/process.md#为什么这样)。仓库采用**双层 SSOT（VibeValley Issues + `docs/subsystems/*.md`）**：待做的非平凡规划与提案留在 VibeValley Issue 看板，已上线的架构与长期理由沉淀进 `docs/subsystems/*.md`。

## 一个事实一个家

每个事实只放在负责它的那一层，别处链接过去。

| 层 | 负责 | 不放 |
|---|---|---|
| 根目录 [AGENTS.md](AGENTS.md) | 常驻规矩：每次会话都要放在上下文里的全局红线与路由表，受 `doc-links.ts` 的 10 KB 上限守卫；已机检的条文应及时删除 | 故事、例子、局部目录细节、已由 lint/clippy/xtask 拦住的细则 |
| 子目录 `AGENTS.md`（[crates/AGENTS.md](crates/AGENTS.md)、[apps/AGENTS.md](apps/AGENTS.md)、本文） | 只对那个子目录的规矩 | 根目录已经有的 |
| [README.md](docs/README.md) | 唯一的手工文档地图和用语表 | 文档内容本身、另一份子系统或参考清单 |
| 教程：[guide.md](docs/guide.md)、[development.md](docs/development.md) | 照着做走到一个结果：使用、开发、素材生成和切图 | 完整的清单和表（链接到参考）、理由 |
| [architecture.md](docs/architecture.md) | 按顺序的地图：分层、核心状态、事件流、接口和存储；改 `apps/`、`packages/` 之前读 | 各子系统的细节、决策理由 |
| `subsystems/` 下的各篇（[写法](docs/subsystems/README.md)） | 一个子系统沉淀下来的样子，从架构的角度：边界、在哪、模型和不变量、流程、和谁打交道、为什么这样、放弃了哪些路 | 教学步骤（→ 教程）、过程和日期、计划（→ VibeValley Issue）、另一份子系统索引 |
| [concepts.md](docs/concepts.md) 和 `reference/` 下的各篇 | 概念，和查的东西：还没拆成子系统的行为、生成的表（[capabilities.md](docs/reference/capabilities.md)、[primitives.md](docs/reference/primitives.md)） | 子系统已经写了的（→ 链接过去）、教学步骤、理由、计划 |
| `design/` 下的各篇（[README.md](docs/design/README.md) 索引 `01`–`09`） | 设计系统、五载体令牌、原子组件、像素渲染、页面清单与 Agent 审查准则 | 某个子系统内部服务端实现 |
| `style/` 下的各篇（[module-design.md](docs/style/module-design.md)、[rust-async-concurrency.md](docs/style/rust-async-concurrency.md)、[code.md](docs/style/code.md)、[nsh-tsx.md](docs/style/nsh-tsx.md)、[naming.md](docs/style/naming.md)、[writing.md](docs/style/writing.md)） | 模块边界、Rust 异步并发、代码、NSH TSX 响应式与文字怎么写 | 某个子系统的行为 |
| VibeValley Issue 看板 | 具体的未上线计划：要做什么、怎么做、怎么算做完；做的过程里的决定 | 做完以后仍然成立的（→ 沉淀进子系统并关闭 Issue） |
| 包的 README（`apps/*/README.md`、`packages/*/README.md`） | 这个包的对外约定：管什么、导出什么、依赖谁、不变量、测试 | 别的包的事、代码注释的复述 |
| 代码注释（[写法](docs/style/code.md#注释)） | 这段代码的约定和不显然的约束 | 推理过程、测试流程、远处的行为、概述和历史 |

`docs/` 里只放文档：教程、子系统、参考和写法。子系统的「为什么这样」就是沉淀下来的理由；还没做的大事和正在做的计划 → VibeValley Issue 看板（打好 `Category`: `feature` | `bug-fix` | `architecture` | `simplification` | `process` | `testing`、`Domain Tags`、`priority`、`criteria`，`architecture` 类 Issue 须写清 `Alternatives considered`）。包的约定 → 包 README；常驻规矩 → 根目录 `AGENTS.md`，附上理由的链接。

每篇文档要么是教程，要么是参考：教程按顺序带人走到一个结果，每一步只讲这一步要的；参考按主题查，写现在的行为，不讲顺序。两种内容都有时分开写，小的那部分加标题标明。

## 怎么写

- **只写现状。** 历史在 git 里；文档里不写「2026-10-09 起」「以前」「以后」。还没做的事在子系统「还没做的」一节用纯文字 `#NN` 索引对应 Issue。
- **改代码的同一个改动里改文档**：受影响的参考文档、包 README 和注释一起改；改了架构决策同步更新对应 Issue 或子系统文档。
- **用农场的叫法**（[用语表](docs/README.md#用语)）；代码名第一次出现时加上。
- **直接写**：说清是谁、做什么、什么时候、出错怎样。不写推理过程，不复述代码。
- **链接从仓库根写**：`[工单](docs/subsystems/issue.md)`，不写 `../`、`./`，也不以 `/` 开头（读起来像磁盘上的绝对路径）；一个文件不管从哪链过去都是同一个写法，挪了它搜一个字符串就能改完。`vp run docs:verify` 拒绝别的写法，并检查它们都能打开。
- **怎么写**照 [style/writing.md](docs/style/writing.md)：用中文写，结论和证据在前，一件事只写在一处，用用语表里的词。

## 检查清单

改文档时顺手找这些：

- 同一条规则写在两处：留一处，另一处改成链接。
- 历史或状态写在了参考文档里（「已实现」「将来」「状态：」）：改成现状，待办只用 `#NN` 指向 Issue。
- 手抄的清单（接口、字段、环境变量、测试列表）和代码对不上：以代码为准，能链接就链接。
- 一段塞了好几条规则：拆开。
- 到处加粗：只给改变行为的那一句。
- 已上线的规划仍挂在「还没做的」里：沉淀进对应 `docs/subsystems/*.md` 现状与「为什么这样」，更新或关闭对应 Issue。

## 检查命令

```bash
vp run docs:verify      # 文档地图覆盖，加上所有 Markdown 里的链接（从仓库根写）、skill、用语与生成物
```
