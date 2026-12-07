---
name: base
description: 多维结构化数据库（Base）：行即 Page（noteId）单源模型、15 种强类型列与 BaseColumnConstraints 约束、Table/Board/Gallery/Timeline 全视图、书架/游戏库装修预设、以及完整 Base MCP 矩阵。
tags: [note, database, base]
---

# base：多维数据库与行即 Page 协同矩阵

`base` 是 VibeValley 的多维表格与结构化知识库原语，主入口为 `structure/base.json`，支持 15 种列类型、强 Schema 校验、行即一等 `doc` 页面（`BaseRow.noteId`）、书架/游戏库画廊装修与批量 Agent 执行列。

## 核心工具矩阵

1. **建库与模板（`vv_base_create` / `note_base_create`）**：按 `template`（`blank`、`book_shelf`、`game_library`、`acceptance`、`ui_review`、`watchlist`）或自定义 `sheets` + `decoration` 一键建库并绑定每行的隐藏子页面（`inTree: false`）。
2. **投影查询（`vv_base_view` / `note_base_view`）**：读取经 Rust 端计算的 `BaseViewSnapshot`（递归 `AND`/`OR` `filterGroup`、16 种 `BaseFilterOp`、多列排序、分组、9 种 `BaseSummaryOp`、`gallery` 与 `decoration`）。
3. **Schema 约束变更（`vv_base_schema_mutate` / `note_base_schema_mutate`）**：增删改或重排列，配置 `required`、`unique`、`strictOptions`、`allowCreateOption`、`min`/`max`/`precision`、`pattern`、`ratingMax`、`frozen` 与主键 `isPrimary`（不可删除）。
4. **视图与装修（`vv_base_view_mutate` / `note_base_view_mutate`）**：增删改 `table`/`board`/`gallery`/`timeline` 视图配置、表格行高 `rowDensity`（`compact`/`default`/`comfortable`）、卡片是否显示空字段 `showEmptyFields`（缺省不显示）、`gallery` 封面列与比例（`2:3`、`16:9`、`1:1`、`auto`）及 `sheetDecoration`（封面、`icon`、`accent`、`subtitle`）。
5. **行生命周期与校验（`vv_base_row_mutate` / `vv_base_upsert_row`）**：批量或单行增删改与重排，服务端严格校验 `BaseColumnConstraints` 并返回字段级诊断；自动维护 `BaseRow.noteId` 子页面标题双向同步、初始 `docBlocks` 与删行清理。
6. **Agent 执行列（`vv_base_run_agent_column` / `note_base_run_agent_column`）**：批量按 `promptTemplate` 派发工单并回写结果。

延伸参考：`note_type_read({ type: "base", reference: "format" })`。
