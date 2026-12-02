# Note

Note（`Note`）是 VibeValley 的知识、块级文档与多维数据子系统，收敛为 3+1 原语（`doc`、`base`、`canvas`、`media`），以 `<storage>/note/<id>/` 目录、5 张笔记表 + 全局单向关联表 `entity_link` 与 Loro CRDT 实时协同为底座，连接块文档、多维表 `Base`、`PageTree` 与 `Issue`/`Channel`/`Project`。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 3+1 原语目录（`<storage>/note/<id>/{manifest.json,structure/,asset/}`）、不可变快照（`note_snapshot/<id>/<storage_id>/`）、派生 `.preview.json` 与 `.cover-*` | 底层 `StorageBackend` 与通用附件表（[附件](docs/subsystems/attachment.md)） |
| 5 张笔记表（`note`、`note_version`、`note_collab`、`note_change`、`note_suggestion`）、`entity_link` 与 `PageTree` | 6 路切片与 `Outbox`（[核心状态](docs/subsystems/core.md)） |
| Loro 1.18.0 CRDT（`note.collab.*`）、内存实时在场（`PresenceHub`）、按 `origin` 撤销（`note.history.*`）与建议分流（`note_suggestion`） | 执行会话轨迹与 Git worktree（[执行会话](docs/subsystems/session.md)、[仓库](docs/subsystems/repo.md)） |
| 30 块 `BlockKind` 文档内核（含 `SvgArtifact`、`Embed`、`MotionScene`、`MediaAnnotation`）、`note.asset.import`、封面、`note.export.html`（`crates/engines/export` 纯 Rust 导出，PDF 由浏览器打印）、Presenter 演示 | 桌面窗口外壳（[客户端](docs/subsystems/app.md)） |
| 多维表 Base（16 种 `BaseColumnKind`、4 种 `BaseViewKind`、Row=Page `page_note_id`、Rust 公式求值、`agentAction` 批量派工）与工单验收表 | 工单状态机与派活调度（[工单](docs/subsystems/issue.md)） |
| `entity_link` 三通道图谱（`parsed`/`explicit`/`agent`）、SEP-2640 技能（`skill://note/*`）与 `vv_note_*`/`vv_doc_*`/`vv_base_*` 工具 | 频道投递（[频道](docs/subsystems/channel.md)）、主助手提示（[助手](docs/subsystems/orchestrator.md)） |
| `crates/server/src/note/` 下并列的 `library` 与 `media/` 入口 | 媒体任务机与媒体库细则（[媒体和素材库](docs/subsystems/media.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/protocol/src/contract/note.rs`、`crates/protocol/src/contract/endpoints/note.rs` | 跨端契约：`NoteType`、30 种 `BlockKind`、`NoteCover`/`NoteAssetImport`/`NoteExportHtml`/`EmbedMeta`/`MediaAnnotation`、`DocView`（含 `annotationSummary`）、16 种 `BaseColumnKind`/4 种 `BaseViewKind`/`BaseAnnotationRef`、`EntityRef`/`EntityLink`/`RelationKind`/`LinkOrigin`、`note.*`/`entity.link.*` RPC 与 3 条 SSE 订阅（`note.follow`、`note.suggestion.follow`、`note.presence.follow`） |
| `packages/protocol/src/schema.gen.ts`、`packages/protocol/src/endpoints.gen.ts` | Rust 生成的前端 Zod Codec（`satisfies Codec<T.*>`）与端点表 |
| `crates/core/src/rules/link.rs`、`crates/note/src/{lib,acceptance,annotation,review,doc,base,links,manifest,path,preview,starter,edit_rules}.rs` | 纯领域内核：`CanonicalLink`、路径与大小护栏、Manifest、4 原语骨架、30 块 `Doc` 投影与 Markdown 往返、`MediaAnnotation` 归一化、验收表（`acceptance.rs`）与 `BaseEmbed × MediaAnnotation` 对账（`review.rs`）、Base 过滤/排序/分组/汇总/公式、双向链接解析与 `NotePreview` |
| `crates/note/src/collab/{doc,presence}.rs` | Loro 协同内核：`CollabDoc`（`texts`/`tree`/`entries`/`lists`/`entry_meta`）、`CommitMeta`、`TextRangeAnchor`、浅快照、按 `origin` 撤销与 `PresenceHub` |
| `crates/note/src/{host,storage}.rs`、`crates/note/src/service/{mod,collab_ops,doc_ops,base_ops,acceptance_ops,annotation_ops,asset_import}.rs`、`crates/server/src/note/{mod,export,types}.rs` | `NoteManager`（经 `NoteHost` 解耦，零 `SeaORM`/`Context`）与 `NoteStorage`：`OriginWriteBatcher`、目录与 Loro 双同步、建议分流、标注与验收表同步；`server/src/note/` 仅留 `ServerNoteHost`、HTML 导出与嵌入技能读取 |
| `crates/server/src/router.rs`、`crates/server/src/orchestration/note.rs` | 路由分发与 `NoteWorkflow`（`note.base.runAgentColumn` 派生工单、`entity.link.*` 主讨论串同步、频道 `NoteCard` 公告） |
| `crates/store-sql/src/db/entity/{note,note_version,note_collab,note_change,note_suggestion,entity_link}.rs`、`crates/store-sql/src/service/{note,link}.rs` | 一表一文件实体、迁移与 `NoteService`（`ctx.service.note`）、`EntityLinkService`（`ctx.service.link`） |
| `crates/server/src/agent/tool/{content,external/note,external/note_defs}.rs`、`crates/server/src/agent/mcp/mode.rs`、`crates/cli/src/domains/content/note.rs`、`crates/mcp/src/skills.rs` | 进程内工具、按模式读写门禁、CLI `vibevalley note`、17 枚 MCP 工具与 SEP-2640 `skill://note/*` |
| `crates/server/assets/note/types/`、`crates/rich/src/whiteboard/`、`apps/mac/ui/features/note/` | 4 原语双语 `SKILL.md`/`references/`；原生 `VvWhiteboard`；工作台 `/notes`、`/library`、`ContentShell`、`PageTree`、30 块编辑器、Base 四视图、Row=Page 抽屉、Presenter 与 Backlinks |

全部接口与权限见 [capabilities.md](docs/reference/capabilities.md)。

## 模型和不变量

### 1. 3+1 原语与架构映射

| `NoteType` | 定位 | 入口文件 | 默认目录 | 导出后缀 | 收敛原能力 |
|---|---|---|---|---|---|
| `doc` | 块级协作文档 | `"structure/doc.json"` | `structure`、`asset` | `.md` | `docs`、`outline`、`slides`（`pageBreak`）、`dashboard`（`kpi`+`chart`）、`diagram`、`prototype`（`preview`） |
| `base` | 多维表与 Agent 流水线 | `"structure/base.json"` | `structure`、`asset` | `.base.json` | 多表、四视图、公式列、Row=Page、`agentAction` |
| `canvas` | 自由画布与白板 | `"structure/board.json"` | `structure`、`asset` | `.canvas.json` | `VvWhiteboard` 白板与设计稿 |
| `media` | 媒体资产与时间轴 | `"structure/media.json"` | `structure`、`asset/{audio,video,image}` | `.media.json` | 动效、分镜、转写与生成媒体合集 |

- `type_spec()`（`crates/protocol/src/contract/note.rs`）单源声明入口文件；任意 `manifest.json` 的 `entry` 应位于 `structure/` 下。
- **数据与视图解耦**：`BaseSheet`（列与行）与 `BaseViewConfig`（`table`/`board`/`gallery`/`timeline`）正交分离；不执行动态 SQL DDL，模式与数据编码在 `"structure/base.json"`；查询与公式由 Rust `project_base_view` 统一计算，客户端不引入 WASM SQLite。
- **Row = Page**：`BaseRow.page_note_id` 指向同空间子 `doc` 笔记，行属性与子文档在侧边 Peek 抽屉中同屏读写。

### 2. 存储目录与 6 张表

`<home>/note/<note_id>/` 包含 `manifest.json`、`structure/`、`asset/` 与派生文件（`.preview.json`、`.cover.json`、`.cover-<seq>-<ts>.<ext>`）；不可变版本全量拷贝至 `<home>/note_snapshot/<note_id>/<storage_id>/`。

- **路径与体量护栏**：`validate_note_path` 仅放行 `manifest.json`、`structure/<rel>`、`asset/<rel>`，拒绝 `//`、`.`、`..`、反斜杠、控制字符、盘符与超 `PATH_MAX_LEN`（240 UTF-16）；禁止删除 `manifest.json`。上限：单笔记 `FILE_MAX_COUNT = 500`、`STRUCTURE_FILE_MAX_BYTES = 2 MiB`、`ASSET_FILE_MAX_BYTES = 32 MiB`、`TITLE_MAX_LEN = 200`。
- **写盘与并发**：`.json` 必经 `canonical_json` 校验，补丁走 RFC 7396；`expected_hash` 不匹配返回 `BizCode::NoteRefused`；写入经 `.tmp-<uuid_v7>` 刷盘后 `rename` 原子替换；以 `.` 开头的派生文件不入 `manifest.files`、`CollabDoc` 与快照，写封面不递增 `seq` 与 `version`。

| 表名 | 主键 | 关键列与约束 | 用途 |
|---|---|---|---|
| `note` | `id` | `title`、`note_type`（4 原语 CHECK）、`parent_id`、`sort_order`、`in_tree`、`preview_json`、`version`、`seq` | 元数据、`PageTree` 与单调协同序号 |
| `note_version` | `(note_id, version)` | `storage_id`、`size`、`note`（外键 `CASCADE`） | 不可变里程碑快照索引 |
| `note_collab` | `note_id` | `snapshot`（`BLOB`，外键 `CASCADE`） | Loro `CollabDoc` 持久化真源 |
| `note_change` | `(note_id, seq)` | `kind`（`files`）、`batch_id`（UNIQUE，Loro `Frontiers`）、`actor`、`targets`、`payload` | `note.follow` 增量回放（超 256 条下发 `NoteEvent::Reset`） |
| `note_suggestion` | `id` | `note_id`、`path`、`author`、`origin`、`at_rev`、`base_hash`、`change`、`cursor_start/end`、`status`（`open/accepted/rejected`） | 人机评审建议与持久 Loro 游标 |
| `entity_link` | `(source_kind, source_id, kind, target_kind, target_id)` | `origin`（`parsed/explicit/agent`）、`reason`、`created_by`；部分唯一索引 `idx_entity_link_primary_slot` | 全局规范单向跨实体图谱 |

### 3. Loro CRDT、在场与防覆盖

- **五容器 `CollabDoc`**：`"texts"`（字符级 `LoroMap<LoroText>`）、`"tree"`（`LoroTree`，启用分数索引）、`"entries"`（属性 `LoroMap<LoroMap>`，资产存 `"__vvAssetSha256:<sha256>"` 哨兵）、`"lists"` 与 `"entry_meta"`；每次提交把 `CommitMeta`（`author`/`agent`/`session_id`/`turn`/`origin`/`summary`/`at`）写入 `commit_msg`。
- **并发与微批**：`Manager::note_lock(note_id)` 串行化单笔记写事务；无 `expected_hash` 且 `announce = false` 的流式写入进 `OriginWriteBatcher`，按 `(note_id, origin)` 分桶（25 ms / 64 次上限），绝不跨 `origin` 合并。
- **增量同步**：`note.collab.export` 落后于 `shallow_since_vv` 或未传 `version_vector` 时回退 `snapshot: true`；`note.collab.import` 重投影差异、推进 `seq`、同事务刷新 `entity_link`（`parsed`）并广播 `NoteEvent::Files`。
- **纯内存 `PresenceHub`**：底层 `EphemeralStore`（TTL 30 s），不落库也不推 `seq`；单调毫秒补偿防同毫秒覆盖；支持 `cursor`/`selection`/`highlight`/`viewport` 及沙箱高亮脚本。
- **人机防覆盖（`note_suggestion`）**：路径曾由人类（`actor == "user"`，非 `manifest.json`）编辑时，非人类文本写入自动分流为 `SuggestionStatus::Open` 推送 `note.suggestion.follow`，以 `CollabDoc::anchor_text_range` 锚定范围；用户 `note.suggestion.accept` 后原子合入。
- **历史（`note.history.*`）**：支持 `list`、`preview`、`restore`、`fork`、`undoOrigin`（剥离单一 `origin` 改动并保留并发编辑）与 `compact` 浅快照压缩。

### 4. 30 块 Doc 与编辑器规范

`"structure/doc.json"` 存 `DocDocument { version: 1, blocks: Vec<DocBlock> }`。每块含稳定 `id`、封闭 `BlockKind`（`#[serde(tag = "type")]`）、可选 `collapsed` 与唯一嵌套容器 `children`。固定词表（`callout.tone`、`kpi.items[].tone`、`chart.kind`、`table.alignments[]`、`media.mediaKind`、`issueList.status`）均为契约枚举，`format.md` 词表由 `just gen-protocol` 生成。Markdown 往返（`markdownToBlocks`/`blocksToMarkdown`）、字数/幻灯片数、`list_ordinals`（`docListOrdinals`）与链接提取全在 Rust 执行，TS 不自解析。表格 `\|` 为字面竖线、反引号内竖线不切列、`<br>` 为换行。

| 分组 | `type` | 协议字段（camelCase） | 往返与渲染约定 |
|---|---|---|---|
| **Basic** | `prose` | `text` | 普通段落；提取 `[[...]]` 与 `#N` |
| **Basic** | `heading` | `level`（`1..=3`）, `text` | `#`–`###`；供 `toc` 与大纲收集 |
| **Basic** | `bulleted` | `text` | 一块一项，`- `/`\* `；子项在 `children`，标记 `•`/`◦`/`▪` |
| **Basic** | `numbered` | `text` | 一块一项，`1. `；编号由 Rust `list_ordinals` 算 |
| **Basic** | `todo` | `checked`, `text` | `- [ ] `/`[x] `；进大纲 `kind: "todo"` |
| **Basic** | `quote` | `text`, `attribution?` | `> ...` + `> — <attribution>`；左 `3px` 暖线 |
| **Basic** | `divider` | 无 | `---` / `***`；`1px` 水平线 |
| **Structure** | `toggle` | `title` | `<details>` 往返；正文在 `children` |
| **Structure** | `callout` | `tone`, `title?`, `text` | `CalloutTone`（`info/tip/warn/danger/note`） |
| **Structure** | `code` | `language?`, `code` | 围栏代码块，不提取链接；原生 `VvCodeBlock` |
| **Structure** | `table` | `headers`, `rows`, `alignments?`, `columnWidths?` | GFM 管道表；提取表头与单元格出链 |
| **Structure** | `bookmark` | `url`, `title?`, `description?` | 富链接卡；点击经宿主 `external` 打开 |
| **Structure** | `toc` | `maxLevel?` | `<!-- toc -->`；动态投影同文档 `heading`（默认 `1..=3`） |
| **Structure** | `math` | `expression`, `display?` | `$$...$$` / `$...$`；原生 `TextViewMath` |
| **Structure** | `columns` | 无 | `::: columns` 往返；`children` 全是 `column`（2–4 栏） |
| **Structure** | `column` | `widthRatio?` | 仅作 `columns` 子块，不进 `/` 菜单；`widthRatio` 归一 |
| **Structure** | `pageBreak` | `title?`, `speakerNotes?` | 幻灯片分页，每块使 `slide_count + 1` |
| **Data & VV** | `kpi` | `items: DocKpiItem[]` | 指标卡组（`tabular-nums`） |
| **Data & VV** | `chart` | `title?`, `kind`, `labels`, `series` | 原生 `vv_chart` |
| **Data & VV** | `diagram` | `title?`, `source` | Mermaid 围栏；原生 `vv_diagram` |
| **Data & VV** | `compare` | `title?`, `beforeLabel/afterLabel`, `beforeAsset/afterAsset`, `annotations?` | 前后对比卡；按 `side` 挂 `MediaAnnotation` |
| **Data & VV** | `media` | `mediaKind`, `src`, `caption?`, `annotations?` | 媒体块；支持 Lightbox 与 0..1 归一化 `MediaAnnotation` |
| **Data & VV** | `preview` | `entry`, `height?`, `title?` | `"structure/"` HTML 入口；无 `allow-same-origin`、`connect-src 'none'` 沙箱 |
| **Data & VV** | `baseEmbed` | `noteId`, `sheetId?`, `viewId?` | 内嵌 Base 视图；写 `RelationKind::Embed` 边 |
| **Data & VV** | `issueCard` | `issueId` | 内嵌工单卡；写 `RelationKind::Embed` 边 |
| **Data & VV** | `issueList` | `repo?`, `status?`, `tag?`, `limit?` | 由 Rust `issue_list_issues` 投影（默认未关、上限 10） |
| **Data & VV** | `svgArtifact` / `embed` / `motionScene` / `widget` | 见 `crates/protocol/src/contract/note.rs` | 交互式 SVG 画布（`VvSvgStage`+`VvGenUi`）、B站/YouTube/X/网页隐私门面（`note.embed.unfurl`）、2D+SVG 动效与对象 props 组件 |

编辑器交互硬约束：

- **斜杠与补全**：块首或空格后 `/` 弹出 3 类菜单（29 块，支持拼音/别名，段落/标题/列表/待办/引用/标注共用 `useInlineSlash`）；`[[` 补全笔记/工单、`![[` 插入嵌入、`#` 快选工单；菜单打开时协作者名牌让开。
- **缩进与回车规则**：`Tab`/`Shift+Tab` 缩进/移出（统一 `childIndentClass = pl-6` 24px）；回车与块首退格规则在 Rust `edit_rules.rs`（导出 `editRules.gen.json`）；首 H1 与标题重合 ≥ 0.8（`DocView.titleEchoBlockId`）时降为小字显示。
- **Markdown 快捷与零位移**：行首 `# `/`## `/`### `、`- `、`1. `、`- [ ] `、`> `、`---`、```` ``` ````、`$$` 即时转块；阅读与编辑态同构 `1px border-transparent` 防抖动；左侧悬停 `+`/`⋮⋮` 槽提供 `Turn Into`、上下移（`Alt+↑/↓`）、复制与拖拽分栏；Presenter Mode 隐藏侧栏按 `pageBreak` 翻页；页尾折叠展示 `note.link.list` Backlinks。

### 5. 多维数据库 `Base` 与验收表

| `BaseColumnKind` | 线缆名 | `BaseCellValue` (`_tag`) | 规则 |
|---|---|---|---|
| `Text` / `Url` | `text` / `url` | `Text { value }` | `url` 校验 http(s)；支持 `eq`/`neq`/`contains`/`empty`/`notEmpty` |
| `Number` / `Rating` | `number` / `rating` | `Number { value }` | 去 `.0` 最多 4 位小数；支持 `sum`/`avg`/`min`/`max`；星级读 `constraints` |
| `Select` / `MultiSelect` | `select` / `multiSelect` | `Text` / `Strings { items }` | 渲染 `options` 的 `label` 与语义色胶囊 |
| `Date` | `date` | `Text { value }` | ISO-8601 日期或范围，供 `timeline` 布局 |
| `Checkbox` | `checkbox` | `Bool { value }` | 数值转换 `true = 1.0`、`false = 0.0` |
| `Media` | `media` | `Text` 或 `Strings` | `"asset/"` 路径或附件 id，供 `gallery` 封面 |
| `IssueRef` / `AgentRef` / `NoteRef` | `issueRef` / `agentRef` / `noteRef` | 对应 `*Ref` | 关联工单/队友/笔记，`NoteRef` 写入 `entity_link` |
| `Progress` | `progress` | `Progress { current, total? }` 或 `Number` | 进度条，百分比参与汇总 |
| `Compare` | `compare` | `Compare { shots: [{ label, before?, after, annotations? }] }` | 一行多组 before/after，按 `label` 合并 |
| `Formula` | `formula` | 投影结果（不落盘） | `project_base_view` 纯 Rust 求值 |
| `AgentAction` | `agentAction` | `AgentRun { status, summary?, sessionId?, spawnedIssueId?, updatedAt }` | 读 `agent_config`，单行或全列批量派工 |

单元格读取与标注归一化统一走 Rust 原生绑定（`baseCellText`/`baseCellNumber`/`baseCellItems`/`baseDateBounds`/`baseRatingRange`/`baseRowTitle`、`normalizeAnnotationRect`/`nextAnnotationNumber`）。

#### 5.1.1 验收表（工单验收的唯一真源）

每张工单建单时带一张隐藏 `base` 子笔记（`inTree: false`），工单存 `acceptanceNoteId`，正文「验收标准」嵌入 `baseEmbed`。固定列 id 由 `crates/note/src/acceptance.rs` 定义，文案经 `server.acceptance.*` 本地化：

| 列（id） | 类型 | 通用 | UI 走查 | 规则 |
|---|---|---|---|---|
| `c_standard` | `text`（主列） | ✓ | ✓ | 派发后锁定：已派发工单不可改字、改型或删除 |
| `c_kind` | `select`：`standard`/`supplement`/`finding` | ✓ | ✓ | 派发后新增记 `supplement`；标注同步记 `finding` |
| `c_method` / `c_result` | `select`：`test/vdp/manual`；`pending/pass/fail/na` | ✓ | ✓ | `issue_report.checks` 按行 id 写，未知 id 整批拒绝 |
| `c_proof` / `c_media` | `text` / `media` | ✓ | ✓ | 证据文本与标注截图 |
| `c_compare` | `compare` | 按需补 | ✓ | `issue.evidence.attach`（`vv_issue_evidence`）导入截图挂至对应行组 |
| `c_module` / `c_severity` / `c_to_issue` | `text` / `select` / `agentAction` | | ✓ | 模块、严重度与走查发现转工单 |
| `c_verifier` / `c_verified_at` | `text` / `date` | ✓ | ✓ | 结果变更时由服务端自动填 |

- **两种预设**：`BaseTemplateKind::{Acceptance, UiReview}`；`note.base.syncReview` 缺表时自动创建 `ui_review`。
- **单门校验**：所有写入路径（`save_base_doc_async`、文件写/删、采纳建议、还原、撤销、协同导入）改到验收表 `base.json` 前均过 `settle_acceptance_*`，违反派发锁定即拒绝；`sync_note_links_in_tx` 同事务把 `acceptance_progress_of_files` 写回工单 `acceptance` 列。
- **走查器（`CompareReviewer`）**：支持并排/滑动/按住切换/变化遮罩（`VvRichExport.imageDiffMask` 离线程计算并按图对缓存）四种视图、同步缩放、快捷键（`←/→` `J/K`、`1–4`、`P`/`F`/`N`/`A`、`Esc`）；在改后图框选 `MediaAnnotation` 即生成 `fail` 走查发现行并双向关联 `baseRowId`。

#### 公式、四视图、批量派工与工具

- **公式与四步投影（`project_base_view`）**：支持 `{col}`、四则运算（除零降级不 panic）、`concat`、`count`、`if`，检测循环依赖并中断。顺序执行：列裁剪 → 行 `AND` 筛选 → 公式与多列排序（`created_at`/`id` 破平局）→ 分组与汇总。
- **四视图（`BaseViewKind`）**：`table`（冻结表头与首列、行高紧凑 28/默认 32/宽松 40、底部汇总）、`board`（按 `group_by` 分泳道拖拽，默认前 3 个非空字段，可切 `show_empty_fields`）、`gallery`（头图 + 前 4 个非空属性）、`timeline`（按 `date` 或 `created_at–updated_at` 渲染甘特条，今天 `accent` 线，支持拖拽写回）。
- **Row=Page 与 `agentAction`**：展开行时若 `page_note_id` 为空则建子 `doc` 并回填；`note.base.runAgentColumn` 渲染 `{{col}}`/`{{row_id}}` 模板，配置 `spawn_issue_repo` 时经 `Board::create_async` 派生工单并写回 `AgentRun`。
- **17 枚 MCP 工具与 SEP-2640 技能**：`vv_note_{list,get,create,read,write,patch,suggest,tree_move,link_list}`、`vv_entity_link_{list,create,delete}`、`vv_doc_{view,append_block}`、`vv_base_{view,upsert_row,run_agent_column}`，只读模式由 `agent/mcp/mode.rs` 禁写；4 原语双语技能按需经 `skill://note/<type>` 披露。

### 6. PKM + GTD 闭环

- **`PageTree`**：`note.tree.move` 在事务内回溯祖先链拒绝成环（`BizCode::NoteRefused`）；删父笔记时将直接子笔记 `parent_id` 置 `NULL` 提升至根层，不级联删子笔记。
- **`entity_link` 三通道**：写入/还原/协同导入同事务刷新 `origin = 'parsed'` 边（保留 `explicit`/`agent`）；工单正文 `Doc` 同步刷新工单 `parsed` 边；`entity.link.upsert` 经 `CanonicalLink` 校验主语-宾语锁、对称边序与 `agent` 必填 `reason`。
- **频道晋升**：消息「保存为笔记」附 `> [来自 #<channel> #<seq>](/chat/<channel>?m=<seq>)`，Rust `markdown_entry_content` 按原语写入口；`announce = true` 时 `NoteWorkflow` 向源频道投递 `NoteCard`。

## 怎么走

1. **创建与协同**：主助手或执行会话读 `skill://note/<type>` → `note.create` 初始化目录、切 `version = 1` 快照并单事务写 5 表与 `entity_link` → 人类经 `note.collab.{import,export}` 协同，光标走 `PresenceHub` → Agent 写入人类触碰路径时自动转 `note_suggestion`，用户 `accept` 后合入并重算解析边。
2. **Base 视图与派工**：前端调 `note.base.view` 取 `BaseViewSnapshot` → 编辑走 `note.base.upsertRow` → `agentAction` 调 `note.base.runAgentColumn` 经 `NoteWorkflow` 派生工单并写回 `AgentRun`。

## 和谁打交道

- `storage/`（`NoteStorage` 目录与镜像）、`service/`（`ctx.service.note`、`ctx.service.link`）、`crates/note` + `crates/core/src/rules/link.rs`（协同与领域内核）、`issue/`（`entity_link` 与验收表、派生工单）、`channel/`（`NoteCard` 与消息晋升）、`agent/tool/` & `/mcp`（17 工具与技能）、`library`/`media/`（[媒体和素材库](docs/subsystems/media.md)）。

## 为什么这样

- **3+1 原语替代 12 类产物**：减少重复渲染器，Agent 只需学 4 份技能即可稳定产出。
- **目录 JSON + Rust 投影替代动态 SQL DDL 与 WASM SQLite**：避免双后端 DDL 爆炸与前后端计算漂移，天然兼容 Loro CRDT。
- **按 `origin` 微批 + `note_suggestion` 防覆盖**：兼顾流式吞吐、按来源撤销与人类内容主权。
- **`.cover-*` / `.preview.json` 隔离于 CRDT**：避免可重算缓存污染 `seq` 与协同流。
- **不可信预览强沙箱**：`BlockKind::Preview` 无 `allow-same-origin`、`connect-src 'none'`，隔离宿主与本地文件。

## 还没做的

- `BaseRow.page_note_id`、`NoteRef`/`Formula` 与 Base 外链提取收尾：`#32`、`#40`。
- `/notes`、`PageTree`、编辑器、Base 四视图 / Peek 抽屉与频道晋升收尾：`#31`、`#38`、`#39`、`#128`、`#131`。
- `DocBlock` 1:1 映射 `LoroTree` + 每块独立 `LoroText` 与块级增量端点：`#39`。

## 怎么验证

- **自动化测试**：`crates/note/tests/{collab_loro,note_golden}.rs`、`crates/note/src/{doc,base,preview}.rs`、`crates/core/src/links.rs`、`crates/server/tests/{note,mcp}.rs`。
- **双主题 VDP 验收**（Light/Dark、宽窗 ≥ 1280px 与窄窗 < 768px，见 [应用验收](.agents/skills/vv-acceptance/references/app.md)）：
  - 四级表面 `bg-rail → bg-side → bg-page → bg-elevated` 无倒挂；`vpx scripts/audit/ui-tokens.ts` 零违规；无硬编码色与系统 emoji。
  - `doc` 居中 `max-w-3xl`，数值 `tabular-nums`，长文本 `min-w-0 truncate`；点击编辑零位移；`/`、`[[`、`#` 浮层、悬停槽、`Columns`、Presenter 与 Backlinks 正常。
  - Base 四视图、Row=Page 抽屉、`agentAction` 胶囊、`NoteSuggestion`、`HistoryPanel` 正常；`nsh test` 与 `app.log` 零错误。
