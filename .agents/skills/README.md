# Skills

本目录存放 VibeValley 仓库专属操作型 skill（`.claude/skills` 软链至此），由 `go run ./cmd/ward docs` 校验链接与字节预算（单篇 `SKILL.md` ≤ 5 KB，全目录 ≤ 25 KB）。

| Skill | 什么时候用 | 核心产出 |
|---|---|---|
| [vv-acceptance](vv-acceptance/SKILL.md) | 改了接口、服务、表结构、桌面视图、像素农场或媒体链路，汇报前实机取证 | 隔离服务端 CLI 输出、VDP 状态与截图证据 |
| [create-verification-skill](create-verification-skill/SKILL.md) | 一类改动尚无现成实机验收流程 | 在 `vv-acceptance/references/` 新增可复用分册 |
| [vv-pr](vv-pr/SKILL.md) | 开、改、合 PR 或决定同批改动合并/拆分 | 符合规范并通过 `make check` 的单 PR 交付 |
| [vv-arch](vv-arch/SKILL.md) | 架构审查、深模块收敛、拔除冗余适配层与镜像 DTO | 接缝四分类裁决、收敛量化表与 `cmd/ward` 门禁咬合 |
| [mygo-maintenance](mygo-maintenance/SKILL.md) | 修改 MyGo 原生 UI、信号/生命周期、线程安全或升级 MyGo 版本 | 符合 MyGo 1.0 信号规范并通过 `make mygo-vet` |
