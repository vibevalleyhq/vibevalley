---
name: vv-governance
description: 在 VibeValley 新增工程防线（类型边界、clippy、xtask 棘轮、ast-grep、oxlint、doc-links、hooks）与事故复盘防复发沉淀；代码 diff 与高危审查用 vv-review，文档审查用 vv-docs。
---

# 工程防线与复盘防复发

日常改动默认 3 步：**改前对齐边界 → 改后跑最窄检查与 `just check` → 顺手清死代码、冗余新注释与过时文档**。代码 diff 与高危审查用 [vv-review](.agents/skills/vv-review/SKILL.md)，瘦身/大重构/巡检分别用 [vv-simplify](.agents/skills/vv-simplify/SKILL.md)、[vv-arch-loop](.agents/skills/vv-arch-loop/SKILL.md)、[vv-patrol](.agents/skills/vv-patrol/SKILL.md)。

## 1. 加防线（按成本从低到高）

1. **类型与模块边界**：Rust 强类型、带数据 `enum`、窄接口与包边界。
2. **确定性机检**：`clippy -D warnings`、`xtask/src/boundaries.rs`、`xtask/src/ratchets.rs`、`xtask/src/arch_audit.rs`、`rules/ast-grep/`（`just audit-ast`）、`scripts/audit/oxlint-plugin.ts`、`scripts/docs/doc-links.ts`、`scripts/docs/skills.ts`、`regression:` 单测与 `hooks.json`。
3. **局部文字与 Skill**：机检写不成的取舍放子目录 `AGENTS.md`、子系统「为什么这样」或按需 Skill。
4. **人工审查**：最后兜底。

新增防线 4 条铁则：**同类错 ≥ 2 次才立**；**报错带原因 + `Fix:` + `See` 文件**（[代码风格](docs/style/code.md)）；**必须有挂掉证明**且只棘轮不可刷计数（不对行数/覆盖率设硬门槛）；**机检上线同批删掉 `AGENTS.md` 旧文字**。

## 2. 复盘防复发与停手纪律

1. **归类防复发**：从 commits、reverts 与评审意见归类错因，同类错 ≥ 2 次优先补静态防线或 `regression:` 测试，禁止往根 `AGENTS.md` 堆细则（受 10 KB 上限守卫）。
2. **先减后加**：改前先删死代码与单调用方包装层，再做最小实现。
3. **两败验前提**：同一门禁基于同一前提连败 2 次强制停手，写明前提并用最小观测直接证伪，禁止盲打第 3 个补丁。
