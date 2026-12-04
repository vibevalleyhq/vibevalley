# Skills

本目录存放 VibeValley 仓库专属操作型 skill（`.claude/skills` 软链至此），由 `just docs-skills`（[skills.ts](scripts/docs/skills.ts)）校验结构与预算。

| Skill | 什么时候用 | 核心产出 |
|---|---|---|
| [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) | 改了接口、服务、表结构、页面、纸雕场景或媒体链路，汇报前实机取证 | 隔离服务端 JSON、VDP 双主题截图与日志证据 |
| [create-verification-skill](.agents/skills/create-verification-skill/SKILL.md) | 一类改动尚无现成实机验收流程 | 在 `vv-acceptance/references/` 新增可复用分册 |
| [vv-pr](.agents/skills/vv-pr/SKILL.md) | 开、改、合 PR 或决定同批改动合并/拆分 | 符合 `commit-msg.ts` 与 `regression.ts` 的单 PR 交付 |
