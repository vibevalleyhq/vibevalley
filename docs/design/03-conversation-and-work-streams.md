# 第三篇：会话核心流、工单板与运行轨迹引擎

工作台三条核心业务线：田头群聊流（`features/channel/`）、运行中心与轨迹（`features/session/`、`features/orchestrator/`）、工单看板与档案（`features/issue/`、`features/agent/`）。

## 3.1 频道消息流与 Composer

- **消息流（`apps/mac/ui/features/channel/`：`ChannelSidebar.tsx`、`MessageList.tsx`、`MessageParts.tsx`、`presence.tsx`）**：
  - 全宽左对齐无气泡排布，靠左侧 `28px` 头像、名称与角色标签区分；同人连发折叠头，跨人/跨日/未读分界线（`DayLine`）恢复完整头；高度超 `foldPx = 360` 自动折叠。
  - 正文走 `Markdown.tsx`，内嵌 `CodeBlock.tsx`（超 16 行默认折叠）、`Diagram.tsx`（Mermaid）、`AttachmentTile` 与引用条；`presence.tsx` 显示在线与 `ThinkingDots`；`MessageList.tsx` 离底超 `awayPx = 240` 时锁定滚动并浮现 `to-latest` 回底按钮。
- **输入栏（`apps/mac/ui/features/channel/views/Composer.tsx` 及 `commands.ts`、`composing.ts`、`mentions.ts`）**：
  - 行首 `/` 展开指令浮层（`z-20`）；`@` 提及使用 `mentions.ts` 前导断言 `(?<![\p{Script=Latin}\p{N}_@])`（与服务端 `crates/server/src/channel/words.rs` 一致），邮箱不误触发、中文后直连 `@` 可触发。
  - 拖拽/粘贴附件经 SHA-256 去重后以 `AttachmentTile` 挂载；`Enter` 发送、`Shift+Enter` 换行、空栏 `up` 编辑上条、`Esc` 退出引用。

## 3.2 运行中心（`/runs`）与瀑布轨迹

- **顶栏运行胶囊（`Shell.tsx` `desk-status`）**：`DeskRunState` 三态：`working`（活跃 `> 0`）用浅绿底绿环点加粗计数；`idle`（`live` 且为 `0`）用 `bg-side border-line` 配实心绿点；`offline` 配 `bg-idle` 灰点。
- **运行中心（`apps/mac/ui/features/agent/session/RunsPage.tsx`、`runsView.ts`）**：路由 `/runs`，支持 `?session=&scope=&agent=&issue=`（搜索词存本地）；左侧含搜索框与 `<Segmented testid="runs-scope">`（`all`/`active` 配 `water` 计数/`orchestrator`/`worker`）；`RunListRow` 将 `6px` 圆点放标签前不遮 `30px` 头像；详情区限宽 `w-full max-w-5xl`，展示 `RunStatusBadge` 七态（`working`/`listening`/`resting`/`done`/`failed`/`interrupted`/`closed`）、`runActivityAt` 与 `PendingApprovals.tsx` 待批栏。
- **瀑布时间线（`Trajectory.tsx` `WaterfallView`、`runs.ts`）**：按轮次横排（轮间 `4px`），纵分 `asked` (`tone("wheat")`) / `model` (`tone("leaf")`) / `tool` 泳道（`lane = 12px`、`gap = 3px`、轨道 `4px` `line` 色），空泳道折叠、无标记不画；宽度由 `waterfallWidths(durations, room)` 分配（极差比 `<= 8` 线性、`> 8` 按 `Math.sqrt(d)` 阻尼并保底 `minRunPx = Math.min(44, room / durations.length)`），单击色块（最小 `2px`）跳至对应步骤。
- **工作日志与子线程（`WorkLog.tsx`、`runs.ts`、`SubagentProgress.tsx`、`subagents.ts`）**：服务端留最近 `240` 步，重连按 `seq`/`revision` 缝合历史与增量；连续 3 个及以上同类工具自动折叠，右侧下钻参数/输出/Diff；子线程独立展示来源、最近动作、等待对象与终态。

## 3.3 工单看板、详情与档案额度

- **看板与详情（`apps/mac/ui/features/issue/`：`IssuesPage.tsx`、`Board.tsx`、`IssueDetail.tsx`、`NewIssue.tsx`、`CloseDialog.tsx`、`TodoDetail.tsx`、`overview.ts`、`cards.ts`、`closeFlow.ts`、`draftSubmit.ts`）**：
  - 工具栏 `+ 新工单`（`issue-toolbar-new`）用 `tone="primary"`；四列为 `todo`/`working`/`waiting`/`closed`。卡片直接渲染服务端 `BoardSlice`；`cardUrgencyTone` 在左侧画 `3px` 语义条（`asking`/`reviewing` 用 `wheat`，`stuck`/`missing` 用 `berry`），余三边 `1px` `border-line`（选中 `border-faint bg-selected`）。
  - 点击工单整页切至 `/issues/:id`（保留面包屑与 `Escape` 返回），展示目标、运行跳链、修改文件、`verified_merge` 检查、`OpenTerminal` 与关闭入口。`NewIssue.tsx` 经 `draftSubmit.ts` 的 `sendKey` 幂等提交；`CloseDialog.tsx` 经 `closeFlow.ts` 切常规关闭或 `wide` 差异审阅。
- **档案、农机与仓库（`AgentsPage.tsx`、`AgentConfig.tsx`、`AgentPage.tsx`、`OrchestratorPage.tsx`、`OrchestratorProfile.tsx`、`Memory.tsx`、`RuntimesPage.tsx`、`ReposPage.tsx`）**：
  - `AgentsPage.tsx` 用 `<PageBody width="manage">`（`max-w-5xl`）与 `<Segmented testid="agents-role-filter">`，`OrchestratorRow` 置顶、`WorkerRow` 居下；宽窗 `>= 680px` 共用右对齐栅格（`w-52` 状态/摘要、`w-28` 标签、`<Toggle bare>` 或 `w-7` 占位、`w-5` 箭头）。配置页编辑模型、`effort`、驱动、`SkillPicker`（复用 `Checkbox`）、`mcpTarget` 与外观；`WriteNote` 非按仓库模式将提示/报错（`min-w-0 flex-1`）与 `记下` 按钮同基线排布。
  - `RuntimesPage.tsx` 与 `ReposPage.tsx` 共用 `md:w-70` 边栏与 `ListCard bare` 计数顶头（不重复 `Desk` 顶栏简介）；农机额度映射为 `bottleSprite` 9 档精力瓶（`energy-plenty-100`/`75`/`50`、`energy-low-40`/`25`、`energy-empty-10`/`0`、`energy-unknown`、余额型 `energy-gold`），低电量转琥珀或红告警。
