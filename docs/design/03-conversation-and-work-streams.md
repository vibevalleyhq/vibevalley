# 第三篇：会话核心流、工单板与运行轨迹引擎

工作台三条核心业务线：田头群聊流（`internal/desktop/views/channels*.go`、`chat_*.go`）、运行中心与轨迹（`internal/desktop/views/sessions.go`）、工单看板与档案（`internal/desktop/views/{board*,agents,runtimes,projects*}.go`）。

## 3.1 频道消息流与 Composer

- **消息流（`internal/desktop/views/channels.go`、`channels_chatui.go`、`chat_feed.go`、`chat_model.go`）**：
  - 全宽左对齐无气泡排布，靠左侧 `28px` 头像、名称与角色标签区分；同人连发折叠头，跨人/跨日/未读分界线恢复完整头；长消息超阈值自动折叠。
  - 正文走 `internal/client/rich/markdown.go`，内嵌高亮代码块（超 16 行默认折叠）、Mermaid 图（`kit/pele`）、附件磁贴与引用条；离底超 `240px` 时锁定滚动并浮现回底按钮。
- **输入栏（`internal/desktop/views/chat_composer.go`）**：
  - 行首 `/` 展开指令浮层（`z-20`）；`@` 提及规则与服务端 `internal/core/channel.go` 一致，邮箱不误触发、中文后直连 `@` 可触发。
  - 拖拽/粘贴附件经 SHA-256 去重挂载；`Enter` 发送、`Shift+Enter` 换行、空栏 `Up` 编辑上条、`Esc` 退出引用。

## 3.2 运行中心（`/runs`）与瀑布轨迹

- **顶栏运行胶囊（`internal/desktop/shell/shell.go`）**：三态指示：`working`（活跃 `> 0`）用浅绿底绿环点加粗计数；`idle`（在线且为 `0`）用 `side` 底配实心绿点；`offline` 配 `idle` 灰点。
- **运行中心（`internal/desktop/views/sessions.go`、`chat_swarm.go`）**：支持按会话/范围/档案/工单筛选；左侧搜索框与分段筛选（`all`/`active` 配 `water` 计数/`orchestrator`/`worker`）；详情区限宽展示七态运行徽标（`working`/`listening`/`resting`/`done`/`failed`/`interrupted`/`closed`）、活跃时间与待批审批栏。
- **瀑布时间线与工作日志（`internal/core/{chat_watch,trajectory_fold,tool_preview}.go`）**：按轮次横排，纵分 `asked` (`wheat`) / `model` (`leaf`) / `tool` 泳道（空泳道折叠）；长耗时差采用平方根阻尼分配宽度并设最小点击宽；服务端保留最近 `240` 步，重连按序号缝合历史与增量，连续 3 个及以上同类工具自动折叠，右侧下钻参数/输出/Diff。

## 3.3 工单看板、详情与档案额度

- **看板与详情（`internal/desktop/views/{board,board_drag,board_fsm}.go`、`internal/core/{issue_model,moves}.go`）**：
  - 工具栏 `+ 新工单` 用 `primary`；四列为 `todo`/`working`/`waiting`/`closed`。卡片直接渲染服务端 `board` 切片；紧急度在左侧画 `3px` 语义条（`asking`/`reviewing` 用 `wheat`，`stuck`/`missing` 用 `berry`），余三边 `1px line`。
  - 点击工单切入详情，展示目标、运行跳链、修改文件、验收表进度、终端入口与关闭交付；新建工单带 `sendKey` 幂等提交，关闭弹窗按交付形态切常规关闭或宽幅差异审阅。
- **档案、农机与仓库（`internal/desktop/views/{agents,runtimes,projects}.go`）**：
  - 档案页采用管理限宽布局与角色分段筛选，主助手置顶、帮工居下；宽窗（`>= 680px`）共用右对齐栅格。配置页编辑模型、`effort`、驱动、技能与外观。
  - 环境与仓库页共用侧栏与计数顶头；环境额度映射为 9 档精力瓶（`energy-plenty-100`/`75`/`50`、`energy-low-40`/`25`、`energy-empty-10`/`0`、`energy-unknown`、余额型 `energy-gold`），低电量转琥珀或红告警。
