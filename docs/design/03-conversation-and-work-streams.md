# 第三篇：会话核心流、工单板与运行轨迹引擎

工作台三条核心业务线：田头群聊流（`gui/pages/channels/`、`gui/pages/projects/chat_*.go`）、运行中心与轨迹（`gui/pages/sessions/`）、工单看板与档案（`gui/pages/{board,agents,runtimes,projects}/`）。

## 3.1 会话消息流与 Composer

- **组件与视图装配（`gui/components/chat/`、`gui/pages/channels/`、`gui/pages/projects/`）**：
  - 25 个规范 Agentic UI 组件沉淀在 `gui/components/chat/` 并全部注册于 `/story` Group 07（对话与输入：`WelcomePrompts`/`MessageBubble`/`StreamingReply`/`PromptInput`/`ContextQuote`/`FollowUpList`/`SessionHistory`；思考与工具：`AgentLoading`/`ThoughtChain`/`ThinkingBlock`/`ToolUseBar`/`FileChangeTree`/`SearchSourceList`；任务与人机协同：`AgentTaskList`/`PlanReviewCard`/`ToolApprovalCard`/`AskUserCard`；工作区与验证：`AgentWorkspace`/`CommandRunCard`/`TestResultCard`/`CheckpointBar`；多代理与遥测：`AgentTeamPanel`/`SubagentTraceCard`/`ContextUsageBar`/`RunStatusAlert`）。`gui/pages/projects/` 直接装配这些规范组件与状态信号，`gui/desktop/` 仅保留极薄路由装配壳。
  - Agent 会话流在数据层（`BuildChatFeedEntries`）按时序 1:1 稳定保留步骤，在渲染层以左侧连续过程竖线与圆角树枝分叉串联 `ThinkingBlock` 与 `ToolUseBar`（运行中分支高亮 `water` 脉冲与流光），自动去工作区路径前缀并将快捷打开/差异按钮收至悬停显露；连续 2 个及以上同类文件修改聚合为可展开/折叠的二级树枝（`FileChangeTree`）；划词引用直接挂载为 `PromptInput` 顶部的 `ContextQuote` 条并在发送时前置合并。思考与工具详情默认折叠，助手回复与代码块完整直出，不截断或插入 `Show all` 折叠按钮。
- **输入栏（`gui/components/chat/composer.go`、`gui/pages/projects/chat_composer.go`）**：
  - 行首 `/` 展开指令浮层（`z-20`）；`@` 提及规则与服务端 `internal/core/channel.go` 一致，邮箱不误触发、中文后直连 `@` 可触发。
  - 拖拽/粘贴附件经 SHA-256 去重挂载；`Enter` 发送、`Shift+Enter` 换行、空栏 `Up` 编辑上条、`Esc` 退出引用。

## 3.2 运行中心（`/runs`）与瀑布轨迹

- **顶栏运行胶囊（`gui/shell/desktop/shell.go`）**：三态指示：`working`（活跃 `> 0`）用浅绿底绿环点加粗计数；`idle`（在线且为 `0`）用 `side` 底配实心绿点；`offline` 配 `idle` 灰点。
- **运行中心（`gui/pages/sessions/`、`gui/pages/projects/chat_swarm.go`）**：支持按会话/范围/档案/工单筛选；左侧搜索框与分段筛选（`all`/`active` 配 `water` 计数/`orchestrator`/`worker`）；详情区限宽展示七态运行徽标（`working`/`listening`/`resting`/`done`/`failed`/`interrupted`/`closed`）、活跃时间与待批审批栏。
- **瀑布时间线与工作日志（`internal/core/{chat_watch,trajectory_fold,tool_preview}.go`）**：按轮次横排，纵分 `asked` (`wheat`) / `model` (`leaf`) / `tool` 泳道（空泳道折叠）；长耗时差采用平方根阻尼分配宽度并设最小点击宽；服务端保留最近 `240` 步，重连按序号缝合历史与增量，连续 3 个及以上同类工具自动折叠，右侧下钻参数/输出/Diff。

## 3.3 工单看板、详情与档案额度

- **看板与详情（`gui/pages/board/`、`internal/core/{issue_model,moves}.go`）**：
  - 工具栏 `+ 新工单` 用 `primary`；四列为 `todo`/`working`/`waiting`/`closed`。卡片直接渲染服务端 `board` 切片；紧急度在左侧画 `3px` 语义条（`asking`/`reviewing` 用 `wheat`，`stuck`/`missing` 用 `berry`），余三边 `1px line`。
  - 点击工单切入详情，展示目标、运行跳链、修改文件、验收表进度、终端入口与关闭交付；新建工单带 `sendKey` 幂等提交，关闭弹窗按交付形态切常规关闭或宽幅差异审阅。
- **档案、农机与仓库（`gui/pages/{agents,runtimes,projects}/`）**：
  - 档案页采用管理限宽布局与角色分段筛选，主助手置顶、帮工居下；宽窗（`>= 680px`）共用右对齐栅格。配置页编辑模型、`effort`、驱动、技能与外观。
  - 环境与仓库页共用侧栏与计数顶头；环境额度映射为 9 档精力瓶（`energy-plenty-100`/`75`/`50`、`energy-low-40`/`25`、`energy-empty-10`/`0`、`energy-unknown`、余额型 `energy-gold`），低电量转琥珀或红告警。
