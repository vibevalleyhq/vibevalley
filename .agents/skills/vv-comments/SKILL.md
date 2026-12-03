---
name: vv-comments
description: 审查并清理 VibeValley 代码里无价值的注释：用 scripts/audit/comment-review.ts 初审后逐条核实，删废话、用命名/类型替代或压缩到一句不可替代的约束。提 PR 前或清理指定模块注释时使用。
---

# 清理无价值注释

注释只留「不看就会写错」的约束与原因（[代码风格](docs/style/code.md#注释)）。分隔线与分段标题已由 `vibevalley/no-comment-divider` 拦截，本流程处理语义冗余注释。

## 1. 定范围并预估

```bash
vpx scripts/audit/comment-review.ts --dry-run                       # 当前分支新加注释（默认）
vpx scripts/audit/comment-review.ts --all <目录> --dry-run          # 指定模块全部注释
```

`--all` 超过 500 条先报数给用户确认；无新注释且未指定目录时先问用户。

## 2. 跑初审

```bash
vpx scripts/audit/comment-review.ts                                 # 需 DEEPSEEK_API_KEY
vpx scripts/audit/comment-review.ts --all <目录>
```

每条建议输出 `文件:行 delete|rewrite <规则>: <理由>`；有不该留的退出码为 1。脚本格式出错重跑一次。

## 3. 逐条核实

打开源码核实每条结果（不重审模型判 `keep` 的条目，不动 `@ts-expect-error` / `oxlint-disable` / `@internal`）：

1. **删掉它，下一个改代码的人会写错什么？** 说不出具体风险 → 删（连同多余空行、整段空 JSDoc）。
2. **能用代码表达？** 改局部变量/参数/私有函数名或收紧类型后删注释；导出符号与表字段改名不在此顺手做，记下汇报。
3. **代码表达不了？** 只留一句英文说明原因、锁/顺序、安全边界或联动约束。
4. **模型误判？** 保留并在汇报里记 `文件:行` 与一句理由。

## 4. 验证与汇报

- 跑 `vp check --fix && vp check`；若改了命名或类型，补跑对应窄检查（`just check --only rust|ts|mac`）。
- 重跑第 2 步复核改写后的注释；已人工确认保留的条目不再拉锯。
- 清存量注释自成独立提交（[vv-pr](.agents/skills/vv-pr/SKILL.md) 第 1 节）。汇报统计（审/删/改短/命名替代数）、人工保留项与发现的导出命名问题。
