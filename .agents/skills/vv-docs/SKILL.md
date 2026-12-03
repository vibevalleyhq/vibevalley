---
name: vv-docs
description: 审查与重写 VibeValley 文档与 Skill（AGENTS.md、docs/、.agents/skills/）：核对四档预算、对全文加 diff 做只减不加的语义审查，撞预算或前提翻转时整篇重写；代码注释用 vv-comments。
---

# 文档预算、减法审查与整篇重写

专治 agent「搜段落打补丁」留下的旧前提化石、重复展开与体积膨胀。本 skill 只做**真伪核对与减法收敛**，严禁提出“补充例子、扩写背景、增加说明”等加法建议。

## 1. 跑确定性水位

```bash
vpx scripts/docs/doc-links.ts && vpx scripts/docs/skills.ts
```

查看 L1 / L1.5 / L2 硬上限与 L3 软预警（`docs/subsystems/` 8 KB、其余 L3 15 KB，详见 [docs/AGENTS.md](docs/AGENTS.md)）。

## 2. 全文 + Diff 减法审查

**禁止只看 diff**。对本次改动的每篇 `.md` 读出**完整原文**与 `git diff`（动了 Skill 时并读全部 Skill 的 `description`），按 [writing.md](docs/style/writing.md) 与 [docs/AGENTS.md](docs/AGENTS.md) 只输出以下 5 类裁决：

| 裁决 | 专查什么 | 动作 |
|---|---|---|
| `conflict` | 局部补丁导致前后矛盾、旧真源/旧命令/已删路径残留 | 修矛盾；同篇 ≥ 2 处升格 `rewrite_whole` |
| `duplicate` | 同一规矩多处展开，或已被 `clippy`/`oxlint`/`xtask`/`doc-links` 机检 | 删掉或改成一句链接 |
| `bloat` | 历史日期、过程流水账、通用教科书常识、AI 套词 | 删掉或压成一句现状 |
| `trigger_overlap` | Skill `description` 泛化、缺排除边界或与相邻 skill 抢触发 | 按「范围 + 动作 + 排除」收窄至 ≤ 300 B |
| `rewrite_whole` | 升级信号，叫停局部查找替换 | 触发第 3 步整篇重写 |

## 3. 何时必须整篇重写（禁局部凑字数）

满足任一条件即停止局部替换，通读全文按当前现状重排骨架：
1. **逼近或超预算**：文件或目录预算占用 ≥ 85% 或门禁红灯；
2. **核心前提翻转**：契约真源方向、主工具链或架构模型已变化；
3. **局部补丁串烧**：单篇命中 ≥ 2 处 `conflict`，或单条规矩被连续追加超 3 行 / 尾部挂满补充小节。

## 4. 验证与汇报

执行减法或整篇重写后跑 `just check --only docs`，汇报前后字节数变化、删除的重复/过时项及残留 L3 预警。
