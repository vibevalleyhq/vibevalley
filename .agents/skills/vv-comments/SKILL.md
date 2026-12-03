---
name: vv-comments
description: 审查并剔除 VibeValley 代码 diff 或指定模块中无价值的注释（支持 Rust 与 TS 零 API 差量快查及 comment-review.ts 批量初审）。每次代码改动交卷前或清理存量注释时使用。
---

# 差量注释审查与清理

注释只留「不看就会写错」的约束与原因（[代码风格](docs/style/code.md#注释)）。分隔线与分段标题已由 `vibevalley/no-comment-divider` 拦截，本流程审查语义冗余注释。

## 1. 默认快路径：每次代码改动的零 API 差量审查（Rust + TS）

改完代码准备提交或交卷前，直接拉出本次 diff 新增注释（不依赖外部 API Key）：

```bash
vpx scripts/audit/comment-review.ts --dry-run                      # 本分支新增 TS 注释（含行号）
git diff -U0 -- crates apps/mac/src | rg '^\+[^+].*//'             # 本分支新增 Rust 注释
```

对着 diff 逐条核实（不动 `@ts-expect-error`、`oxlint-disable`、`#[allow(...)]`、`@internal` 等工具指令）：
1. **删掉它，下一个改代码的人会写错什么？** 说不出具体风险 → 当场删（连同多余空行与空 JSDoc）。
2. **能用代码自己表达？** 改局部变量/参数/私有函数名或收紧类型后删注释；导出符号与表字段改名不顺手做，记下汇报。
3. **代码表达不了？** 只留一句英文说明原因、锁/顺序、安全边界或联动约束。

## 2. 存量模块或大 Diff 批量初审（可选）

清理整个已有目录或大型 TS diff 时，可用脚本批量初审（`--all` 超 500 条先报数确认）：

```bash
vpx scripts/audit/comment-review.ts --all <目录> --dry-run
vpx scripts/audit/comment-review.ts [--all <目录>]                 # 需 DEEPSEEK_API_KEY
```

脚本按 `文件:行 delete|rewrite <规则>: <理由>` 输出，打开源码逐条复核后再改（模型误判保留并记理由）。

## 3. 验证与汇报

- TS 跑 `vp check --fix && vp check`，改了命名或类型补跑对应窄检查（`just check --only rust|ts|mac`）。
- 存量注释清理自成独立提交（[vv-pr](.agents/skills/vv-pr/SKILL.md) 第 1 节）。汇报删/改短/命名替代条数与人工保留项。
