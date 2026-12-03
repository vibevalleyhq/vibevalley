# Skills

本目录存放 VibeValley 仓库专属 skill（[AGENTS.md](AGENTS.md#怎么让-agent-做对) 第 3 层，`.claude/skills` 软链至此），由 `just docs-skills`（[skills.ts](scripts/docs/skills.ts)）校验结构与索引一致性。

| Skill | 什么时候用 | 核心产出 |
|---|---|---|
| [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) | 改了接口、服务、表结构、页面、纸雕场景或媒体链路，汇报前实机取证 | 隔离服务端 JSON、VDP 双主题截图与日志证据 |
| [create-verification-skill](.agents/skills/create-verification-skill/SKILL.md) | 一类改动尚无现成实机验收流程 | 在 `vv-acceptance/references/` 新增可复用分册 |
| [vv-pr](.agents/skills/vv-pr/SKILL.md) | 开、改、合 PR 或决定同批改动合并/拆分 | 符合 `commit-msg.ts` 与 `regression.ts` 的单 PR 交付 |
| [vv-comments](.agents/skills/vv-comments/SKILL.md) | 每次代码改动交卷前查新增注释（Rust + TS）或清理存量冗余注释 | 零 API 差量核查或批量初审后，只留删了会写错的约束注释 |
| [vv-docs](.agents/skills/vv-docs/SKILL.md) | 改完 `AGENTS.md`、`docs/`、`.agents/skills/` 或撞文档预算/预警时审查与重写 | 四档预算通过、全文+diff 减法审查无前后矛盾，必要时整篇重写 |
| [vv-simplify](.agents/skills/vv-simplify/SKILL.md) | 找冗余、透传层、死代码或执行激进减法瘦身 | 带证据与测试覆盖的简化清单（用户点选后再改） |
| [vv-review](.agents/skills/vv-review/SKILL.md) | 代码 diff 按 T0/T1/T2 分层审查、查 6 类退化或按需跑 6 份高危分册 | 仅留减法与可证伪缺陷证据，高危场景按对应分册核查 |
| [vv-governance](.agents/skills/vv-governance/SKILL.md) | 加静态防线/棘轮/hooks 或做事故复盘防复发沉淀 | 最低成本防线（带 `Fix:` 与挂掉证明），机检上线同批删旧文字 |
| [vv-arch-loop](.agents/skills/vv-arch-loop/SKILL.md) | 交互式跨模块架构重构、拆大文件、清锁热点/DAG 环/并发债 | 诊断 → 分诊 → 修复 → 验证 → 同批收紧 `xtask`/`clippy.toml` 棘轮 |
| [vv-patrol](.agents/skills/vv-patrol/SKILL.md) | 无人值守巡检（`/goal`、`/schedule`）或单模块零行为变更爬山 | 传感器选靶 → 单假设 Keep/Revert + 棘轮 + TSV/`Base` 台账 |
| [vv-tailwind](.agents/skills/vv-tailwind/SKILL.md) | 写、改或评审桌面（`nsh`）、移动（`nsh/mobile`）与官网（Tailwind v4）样式 | 遵循 `design/tokens.json` 单源令牌与双主题 VDP 核图 |
| [vv-typescript](.agents/skills/vv-typescript/SKILL.md) | 写、改或评审 TS 异步、错误边界、Zod 校验与测试 | `ApiError` / `AbortSignal` / Rust 生成 Zod 契约与离线单测 |
