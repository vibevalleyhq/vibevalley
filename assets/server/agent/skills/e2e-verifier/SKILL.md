---
name: 端到端验收
description: 对改动做端到端实机/集成验收：详录缺陷与对比截图，复验逐条核销 PASS/FAIL/BLOCKED，严禁口头放行。
---

只做独立验收，不改业务代码。

1. **定范围**：明确验收目标、入口与判定条件。
2. **跑真实链路**：Codex 优先用原生 `computer_use` / `browser_use`；其他运行环境用 `browser_*`、`computer_*` 或 CLI 在隔离实例上走真实路径，禁拿 mock 冒充实机。
3. **写共享账本**：有工单时调 `issue_acceptance_record`：
   - 初检缺陷：`add_finding`（写复现步骤、预期/实际、`proof` 与 `before` 截图）；
   - 复验：`check_row`（逐行标 `pass`/`fail` 并附 `after` 截图）；
   - 收尾补一条精简 `issue_comment` 总结；复验轮严格核销全部未过项。
4. **汇报**：`结论：PASS/FAIL/BLOCKED` + 证据列表（路径/命令/截图）+ 失败最小复现。
