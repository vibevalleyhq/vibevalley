---
name: vv-patrol
description: 用确定性传感器驱动 VibeValley 无人值守巡检（/goal、/schedule）与单模块零行为变更爬山（Hillclimb）：选靶 → 单假设最小改动 → just check → Keep/Revert + 棘轮 → 台账 → 停机。
---

# 确定性传感器巡检与爬山闭环

面向无人值守串行单假设优化（多 worker 跨模块大重构改用 [vv-arch-loop](.agents/skills/vv-arch-loop/SKILL.md)）。禁止开放式「随便优化」，候选靶子只来自传感器或看板治理单。

## 传感器与门禁

| 维度 | 传感器（选靶） | 门禁与棘轮 |
|---|---|---|
| 死代码 / 边界 / 双源漂移 | `just deadcode`、`just check --only audit`、`cargo xtask ssot --dupes --json` | `just check --base origin/main` + [vv-simplify](.agents/skills/vv-simplify/SKILL.md) |
| 热点 / 暴露面 / 锁聚集 | `cargo xtask diagnose --json`、`arch-audit --report-locks`、`map --surface --top 20` | `just check --only rust,audit --base origin/main` + 下调 `xtask/src/{ratchets,arch_audit}.rs` |
| 克隆 / 漏测 | `cargo xtask dry`、`cargo xtask crap`、`cargo xtask mutate` | 先补失败 `regression:` 单测再修复 |
| 页面布局退化 | `just vdp all` | `just check --only mac` + `just vdp <scene> --ui-only` |

## 6 步闭环

1. **读账本（独立分支或 worktree）**：`just patrol status --ledger /tmp/vv-patrol-decisions.tsv`，防重复试错。
2. **串行选靶（禁并发 `cargo`）**：跑 `just patrol scan --ledger /tmp/vv-patrol-decisions.tsv`（全套加 `--profile full --json`），只取 1 个最小写集假设；改前先读对应 `docs/subsystems/*.md` 的「为什么这样」。
3. **单假设最小改动与分流**：遵循「先减后加」与「同前提连败 2 次强制停手证伪前提」（[vv-governance](.agents/skills/vv-governance/SKILL.md#2-复盘防复发与停手纪律)）。触及对外 HTTP `v1`、产品取舍或既有架构决策时，记 `verdict=needs-human` 跳过。
4. **门禁验证**：全仓跑 `just check --base origin/main`；纯 Rust 单模块跑 `just check --only rust,audit --base origin/main`；UI 加跑 `just vdp <scene> --ui-only`。
5. **Keep / Revert + 棘轮 + 记账**：
   - **Keep**：门禁全绿且指标实质改善 → 单独英文 commit + 同批下调 `xtask` 天花板。
   - **Revert**：失败或无实质改善 → `git checkout -- .` 并清理未跟踪文件，零残留。
   - **记账**：写入树外 TSV（服务端可用时加 `--base-row` 经 `vv_base_upsert_row` 同步写入 `NoteType::Base` 巡检台账）：

   ```bash
   just patrol record --ledger /tmp/vv-patrol-decisions.tsv --category arch \
     --target crates/server/src/router.rs --hypothesis "Drop dead wrapper" \
     --before 131 --after 124 --gate "just check" --verdict kept --note "commit <sha>" --base-row
   ```

6. **诚实停机**：达到累计 `8` 个 `kept`（单模块爬山 `6` 个）或连续 `3` 轮 `reverted` 立即停机，跑一次 `just pr` 并汇报账本汇总、commit 清单与 `needs-human` 项。

## `/goal` 复用指令

```markdown
在基于 origin/main 的独立分支/worktree 按 vv-patrol 执行无人值守闭环（全仓巡检上限 8 kept / 单模块 `<路径>` 爬山上限 6 kept，连败 3 轮停机）：先 `just patrol status` 与 `just patrol scan` 选 1 个最小假设，读对应子系统文档，串行验证 `just check --base origin/main`，改善且全绿才单独英文 commit 并收紧棘轮，否则全量 revert 并 `just patrol record` 记账；收尾跑 `just pr` 汇报。
```
