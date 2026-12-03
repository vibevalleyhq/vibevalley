# 工程流程

管理 VibeValley 的工程防线与文档免疫系统：四层防错漏斗、双层 SSOT、四档文档/Skill 预算、零新依赖 `xtask` 门禁与实机验收闭环。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 「代码 → 静态检查 → 文字 → 人审」四层防线与两级门禁编排 | 根目录常驻红线（[AGENTS.md](AGENTS.md#规矩)） |
| 双层 SSOT、四档上下文预算（`doc-links.ts` / `skills.ts`）与文档/旧名检查 | 文档目录分工（[docs/AGENTS.md](docs/AGENTS.md)） |
| `xtask` 边界/棘轮/导航/QA 与 Papertrails 素材同步流水线 | 各 skill 具体步骤（[.agents/skills/README.md](.agents/skills/README.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `justfile`、`xtask/src/` | 两级门禁编排（`just check`/`just pr` 按改动裁剪缓存复用，`just release-check` 全量）与边界/棘轮/QA |
| `scripts/docs/`、`scripts/gen/`、`scripts/audit/`、`scripts/release/` | 文档预算/链接/技能/旧名校验、单源生成器、死代码/注释审查与隔离沙箱 |
| `.agents/skills/`、`rules/ast-grep/`、`design/` | 仓库 skills（`.claude/skills` 软链至此）、AST 规则包与素材同步脚本 |

## 工程防线与文档闭环

```mermaid
flowchart LR
  Change["Code / Doc Change"] --> L1["1. Types & Module Boundaries"]
  L1 --> L2["2. Deterministic Gates (clippy / xtask / ast-grep / oxlint / doc-links / skills)"]
  L2 -->|"T0/T1/T2 or budget hit"| L3["3. Subtractive Skills (vv-comments / vv-review / vv-docs)"]
  L3 --> L4["4. Real Acceptance (vv-acceptance: CLI / VDP)"]
  L4 --> SSOT["Dual SSOT: Close Issue -> docs/subsystems/"]
```

## 模型和不变量

- **双层 SSOT**：未上线规划与缺陷留在 VibeValley Issues（`architecture` 须写 `Alternatives considered`）；长期架构现状沉淀进 `docs/subsystems/*.md`，待办只用 `#NN` 索引。
- **四档上下文预算与强制重写**：`doc-links.ts` 守根 `AGENTS.md`（10 KB）、子目录 `AGENTS.md`（5 KB）与 `docs/subsystems/*.md` 8 KB / 其余 L3 15 KB 软预警；`skills.ts` 守 `description`（单条 300 B、合计 3 KB）、`SKILL.md`（5 KB）、`references`（6 KB）与总计 65 KB；撞预算或核心前提翻转按 [vv-docs](.agents/skills/vv-docs/SKILL.md) 整篇重写，禁局部凑字数。
- **报错即提示词与无机械行数门槛**：自定义 lint / `xtask` 报错须含原因、`Fix:` 与 `See`；不对代码行数/覆盖率设机械硬门槛防凑数。
- **两败验前提与回归保护**：同前提连败 2 次强制停手证伪前提；`just deadcode` 零容忍死代码；改/删 `regression:` 测试须在 PR `## Regression` 说明；高危审查按需加载 [interrogate](.agents/skills/vv-review/references/interrogate.md)、[blast-radius](.agents/skills/vv-review/references/blast-radius.md)、[benchmark-checklist](.agents/skills/vv-review/references/benchmark-checklist.md)。

## 怎么走

1. **非平凡改动**：Issue 定边界与 `criteria` → 代码与窄测试过 `just check` → 按 [vv-comments](.agents/skills/vv-comments/SKILL.md) / [vv-review](.agents/skills/vv-review/SKILL.md) 做减法自查 → 沉淀现状进 `docs/subsystems/` 并关闭 Issue → 跑 `just pr` 与 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md)。
2. **防复发**：优先代码类型与静态门禁，机检上线同批删掉 `AGENTS.md` 旧文字（见 [vv-governance](.agents/skills/vv-governance/SKILL.md)）。
3. **同步素材**：在同级仓 `vibevalley-assets` 更新原素材 → `design/sync-assets.sh --all` 仅同步轻量成品至 `assets/`。

## 为什么这样

- **机检带 `Fix:` + 上下文硬预算**：让 agent 一次改对，防止常驻规则与 skill 在局部补丁中无限膨胀。
- **双层 SSOT + 减法审查**：消除仓内过时过程文档，用只减不加的审查对抗 AI 加法偏置。
- **零新依赖 `xtask` + 原素材分仓**：避免多工具配置漂移，保持主仓轻量。

## 怎么验证

- `just check --only docs,gen,audit`、`just deadcode`、`just scripts-test`、`just rust-loom`。
