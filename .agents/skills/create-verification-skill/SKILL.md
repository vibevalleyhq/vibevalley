---
name: create-verification-skill
description: 为 VibeValley 一类尚无现成实机验收流程的改动编写 vv-acceptance 分册（.agents/skills/vv-acceptance/references/<块>.md）。只写改动后的验证步骤，不写实现方法。
---

# 给验收加一份分册

[vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 统一管理实机验收，按模块在 `references/` 下维护分册。

## 1. 先问能不能不写

能通过以下手段解决的，直接做，不写分册：
1. **改类型/边界**让错误无法编译；
2. **补自动化测试/检查**进 `just check`（服务端用 `crates/server/tests/` + scripted 运行时 + 真 git；UI 用 `nsh/test`；像素农场用 `apps/mac/src/hosted/adapters/diorama/` 单测）。

仅在必须启动真实程序观察画面、交互或真实外部行为时才写分册；已有分册能覆盖的直接改那份。

## 2. 先实跑一次

在真实改动上完整跑通一遍，原样记录：可复制命令、环境变量、判断成功的精确输出/字段/截图、卡点与清理项。没走通的步骤明写未走通。

## 3. 写分册

路径：`.agents/skills/vv-acceptance/references/<块>.md`（用真实概念或目录名，无 frontmatter）。开头一句链接回 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md)，正文必须包含 `just docs-skills` 校验的 6 个固定 H2 标题：

- `## 什么时候用`：覆盖路径与无需验收的例外。
- `## 准备`：构建、生成物或凭据命令。
- `## 步骤`：编号命令；服务端复用 `vpx scripts/release/verify-server.ts`，UI 复用 `just vdp`。
- `## 证据`：需附的日志、JSON 字段或截图。
- `## 出错时`：本块专属排障（不重复入口已写的沙箱报错）。
- `## 收拾`：停进程与清理临时目录。

涉及连网、计费或用户数据的前提须同步写进入口 `SKILL.md`。写作与链接遵循 [docs/style/writing.md](docs/style/writing.md)（仓库根相对链接）。

## 4. 盲跑与登记

1. 用干净上下文按新分册复跑一次，补齐卡点。
2. 在 [vv-acceptance/SKILL.md](.agents/skills/vv-acceptance/SKILL.md)「什么时候用」表中加一行，并更新其 `description`。
3. 跑 `just docs-skills` 与 `vpx scripts/docs/doc-links.ts` 确认通过。步骤后来自动化成检查时，替换成检查命令或删分册。
