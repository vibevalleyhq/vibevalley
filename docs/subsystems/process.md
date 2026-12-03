# 工程流程

管理代码库工程约束：双层 SSOT（VibeValley Issues + `docs/subsystems/*.md`）、`docs` 检查、零新依赖 `xtask` 导航与 QA 门禁、验证 skill 与 Papertrails 素材流水线。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 「代码 → 静态检查 → 文字 → 人审」四层防错与双层验收范式 | 根目录常驻规则（[AGENTS.md](AGENTS.md#规矩)） |
| 双层 SSOT 沉淀流程与 `docs` 检查 | 文档目录规矩（[docs/AGENTS.md](docs/AGENTS.md)） |
| `xtask` 跨层导航/QA（`trace`/`map`/`deps`/`ssot`、`crap`/`dry`/`mutate`/`uml`）、死代码与回归门禁 | 业务测试（[地基](docs/subsystems/foundation.md)、[客户端](docs/subsystems/app.md)） |
| skill 结构规范与 Papertrails 素材同步流水线（`design/sync-assets.sh`、`design/diorama.sh`） | 各 skill 步骤（[.agents/skills/README.md](.agents/skills/README.md)）、场景加载（[农场的皮](docs/subsystems/farm.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `scripts/docs/{skills,doc-links,stale-names,glossary}.ts` | 校验 skill、文档地图、仓库根链接、反引号源码路径、旧名与用语表 |
| `scripts/gen/{capabilities,primitives,i18n}.ts` | 生成并校验 `capabilities.md`、`primitives.md` 与双语词典（含 `zh` 英文残值守卫） |
| `scripts/audit/{oxlint-plugin,deadcode,patrol,comment-review}.ts`、`scripts/release/{regression,verify-server}.ts` | 自定义 lint、`knip` 死代码、确定性巡检、注释审查、PR 回归门禁与隔离沙箱 |
| `justfile`、`xtask/src/{flow,boundaries,ratchets,arch_audit,trace,map,deps,ssot}.rs`、`xtask/src/qa/` | 两级门禁编排：`just check`/`just pr`（按改动裁剪、缓存复用、不含 `rust-tests`）与 `just release-check`（全量含 `rust-tests`/`doctest`/沙箱）；边界、棘轮、15 条 `arch-audit` 与 QA 套件 |
| `.agents/skills/`、`design/{sync-assets,diorama}.sh` | 仓库 skills（含 `vv-review`、`vv-governance`、`vv-docs`、`vv-patrol`，`.claude/skills` 软链至此）；素材同步脚本 |

## 模型和不变量

- **双层 SSOT**：未上线规划、缺陷与提案留 VibeValley Issues（带 `Category`/`Domain Tags`/`priority`/`criteria`，`architecture` 须写 `Alternatives considered`）；长期架构现状沉淀进 `docs/subsystems/*.md`，`## 还没做的` 仅用 `#NN` 索引 Issue。
- **链接、预算与报错规范**：文档链接从仓库根写起，反引号源码路径须存在；文档与 Skill 受四档上下文预算守卫（`doc-links.ts` 守根 `AGENTS.md` 10 KB、子目录 `AGENTS.md` 5 KB 与 L3 15 KB 软预警，`skills.ts` 守 `description` 300 B / 总 3 KB、`SKILL.md` 5 KB、`references` 6 KB、总 65 KB），撞线按 [vv-docs](.agents/skills/vv-docs/SKILL.md) 整篇重写；自定义 lint 报错须含原因、`Fix:` 与 `See`；`xtask` 诊断统一 `--json` 输出（`rule`/`file`/`line`/`symbol`/`why`/`fix_hint`）。
- **按语言静态门禁与度量原则**：Rust 靠类型、`clippy -D warnings` 与测试；TS 靠 `tsrs` + `oxlint`，`apps/mac/ui` 靠 `mac-nsh-check`。原生 `xtask` 产出 `crap`/`dry`/`mutate`/`uml`/`ssot` 度量，不引入外部重复 CLI，也不对文件/函数行数设机械硬门槛。
- **虚拟时钟、死代码与回归保护**：异步超时用 `start_paused` + `ManualClock` + `TurnGate` 替代 `sleep`；4 个原子内核走 `just rust-loom`。`just deadcode` 零容忍死代码；改/删 `regression:` 测试或 `fix/` 未补回归测试须在 PR `## Regression` 说明。
- **微 Loop 熔断、活文档与四步验收**：需求先在工单活文档写 3–8 行目标与 `criteria` 再派工；探索走 `spike/*`（不合 `main`），生产单 Checkpoint ≤ 15 文件。执行会话按「局部改动 → 读真实输出 → 对照自检」循环，同一前提连败 2 次即熔断上报；高危评审与性能优化按 [interrogate](.agents/skills/vv-review/references/interrogate.md)、[blast-radius](.agents/skills/vv-review/references/blast-radius.md) 与 [benchmark-checklist](.agents/skills/vv-review/references/benchmark-checklist.md) 执行。

| 验收台阶 | 最小客观证据 |
|---|---|
| 1. 契约与文档步（Doc Diff） | 改代码前先改 3–8 行活文档与 `criteria` |
| 2. 存活与连通步（Smoke Probe） | 编译、`just check` 或核心接口返回 `200`（退出码 `0`） |
| 3. 输入→状态步（State Invariant） | 触发真实输入后直读数据库或接口 JSON 断言不变量 |
| 4. 视觉前后对比步（Before–After Visual） | 同视角改前/改后 VDP 截图与布局断言 |

- **内外双层验收与确定性巡检**：内部自检跑窄门禁、填 `issue_report.checks`（禁放宽断言与空 `catch`）；外部黑盒验收在隔离沙箱重跑命令与探针并沉淀 `DeliveryReceipt`。无人值守巡检遵循 [vv-patrol](.agents/skills/vv-patrol/SKILL.md)（`just patrol scan` → 单假设最小改动 → `just check` → Keep+收紧棘轮 / 全量 Revert → 连续 3 轮平台期停机）。展示名用 `VibeValley`，代码/目录/环境变量/分支前缀统一用 `vibevalley`。

## 怎么走

1. **非平凡改动**：在 Issue 看板定范围与 `criteria` → 写代码与测试并过 `just check` → 将长期模型与放弃的路沉淀进 `docs/subsystems/*.md` 并关闭 Issue → 跑 `just check --only docs`。
2. **防复发优先级**：代码与类型 → 静态检查（oxlint/`xtask`/脚本）→ 文字与 Skill → 人工审查。
3. **同步素材**：在同级仓 `vibevalley-assets` 更新原素材 → 跑 `design/sync-assets.sh --all` 仅同步轻量成品至 `assets/` 与 `apps/mac/resources/`。

## 和谁打交道

- **CI 与 Hooks**：提交前跑 `vp check --fix --deny-warnings`；CI 跑 `vp check`、文档检查、`scripts/` 测试、`deadcode` 与 `regression.ts`；Rust 与原生页面由本机 `just pr` / `just release-check` 守卫。
- **验收 Skill**：`.agents/skills/vv-acceptance/` 提供隔离沙箱与实机验收分册。

## 为什么这样

- **优先代码与带 `Fix:` 的检查**：让 agent 一次改对，减少猜解法与规则绕过。
- **Issue + 子系统文档双层 SSOT**：消除仓内大量过时过程文档。
- **零新依赖 `xtask` + 拒绝机械行数门槛**：避免多套工具配置漂移与凑数切文件；TS 共用原语由 `primitives.md` 自动生成防重复造轮子。
- **原素材分仓**：原始高清资产留 `vibevalley-assets`，保持主仓轻量。不引入多 CLI 套壳或多 PR 堆叠链（单 PR 有序 commits 后 squash）。

## 还没做的（按条件触发的治理项）

| 治理项 | 做法 | 触发时机 |
|---|---|---|
| 扩展点高阶骨架 | 超时、重试与清理收进高阶函数/trait，适配器只做数据映射 | 随 `#52` 演进或连接器超时故障 |
| 流分片与状态机属性测试 | `proptest` 压测任意切片与核心状态不变量 | 出现首个流解析或非法状态回归 |
| 常驻集合上限清点 | 清点服务端常驻 `HashMap`/`HashSet` 淘汰策略 | 出现首个内存持续增长问题 |
| `refactor/` 禁改契约 | 重构分支禁改 `contract/`，热点模块按只读契约重写 | 契约稳定后出现高频返工热点 |
| 契约 diff 进 CI 摘要 | CI 前置展示契约/迁移/接口 diff 与改动比 | 开始仅读契约 diff 合入 PR |
| 合并队列（Merge Queue） | 在合并 `main` 后重跑全量检查 | 并行 PR 频繁互相打破 `main` |
| 静态防线自愈率与 PR 打分 | 从轨迹统计一次改对率；模型按清单打分设门槛 | 轨迹可区分报错轮次或需 CI 评审门槛 |

## 怎么验证

- `just check --only docs,gen`、`just check --only audit`、`just rust-loom`、`just deadcode`、`just scripts-test`、`cargo xtask trace|map|deps|ssot|crap|dry|mutate|uml`。
