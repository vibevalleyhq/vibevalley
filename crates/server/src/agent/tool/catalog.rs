//! Single-source declarative catalog of internal farm tools (orchestrator + helper),
//! with JSON Schemas generated directly from Rust types via `schemars::JsonSchema`.

use std::collections::HashMap;
use std::sync::LazyLock;

use serde_json::Value;
use vibevalley_protocol::mcp_input_schema;

use super::dispatch::{Run, Tool, parse_args};
use super::registry::{ToolRegistry, Who, Words};
use super::{chat, content, issue, memory, plan, schema, shared};

struct ToolEntry {
    op: &'static str,
    name: &'static str,
    orch_desc: Option<&'static str>,
    helper_desc: Option<&'static str>,
    orch_schema: fn() -> Value,
    helper_schema: Option<fn() -> Value>,
    run: Run,
}

macro_rules! typed {
    ($f:path) => {
        |tools: &ToolRegistry, who: &Who, words: &Words, raw_json: &str| {
            Box::pin(async move {
                let parsed = parse_args(&words.parameters, raw_json)?;
                $f(tools, who, parsed).await
            })
        }
    };
}

macro_rules! entry {
    ($op:literal, $name:literal, $schema:ty $(| $hschema:ty)? => $handler:path; both: $desc:literal) => {
        ToolEntry {
            op: $op,
            name: $name,
            orch_desc: Some($desc),
            helper_desc: Some($desc),
            orch_schema: mcp_input_schema::<$schema>,
            helper_schema: entry!(@hschema $($hschema)?),
            run: typed!($handler),
        }
    };
    ($op:literal, $name:literal, $schema:ty $(| $hschema:ty)? => $handler:path; orch: $odesc:literal, helper: $hdesc:literal) => {
        ToolEntry {
            op: $op,
            name: $name,
            orch_desc: Some($odesc),
            helper_desc: Some($hdesc),
            orch_schema: mcp_input_schema::<$schema>,
            helper_schema: entry!(@hschema $($hschema)?),
            run: typed!($handler),
        }
    };
    ($op:literal, $name:literal, $schema:ty => $handler:path; orch: $odesc:literal) => {
        ToolEntry {
            op: $op,
            name: $name,
            orch_desc: Some($odesc),
            helper_desc: None,
            orch_schema: mcp_input_schema::<$schema>,
            helper_schema: None,
            run: typed!($handler),
        }
    };
    ($op:literal, $name:literal, $schema:ty => $handler:path; helper: $hdesc:literal) => {
        ToolEntry {
            op: $op,
            name: $name,
            orch_desc: None,
            helper_desc: Some($hdesc),
            orch_schema: mcp_input_schema::<$schema>,
            helper_schema: None,
            run: typed!($handler),
        }
    };
    (@hschema $hschema:ty) => { Some(mcp_input_schema::<$hschema>) };
    (@hschema) => { None };
}

const ORCHESTRATOR_ORDER: &[&str] = &[
    "issue.list",
    "issue.get",
    "issue.create",
    "issue.update",
    "issue.status.update",
    "issue.comment.create",
    "issue.review",
    "issue.diff.get",
    "resource.read",
    "session.list",
    "session.stop",
    "channel.message.list",
    "channel.list",
    "channel.create",
    "channel.update",
    "issue.digest.get",
    "issue.triage.suggest",
    "repo.list",
    "cron.create",
    "cron.list",
    "cron.delete",
    "memory.search",
    "memory.create",
    "media.image.create",
    "media.understanding.start",
    "media.speech.create",
    "media.dialogue.create",
    "media.voiceDesign.create",
    "media.job.get",
    "media.job.cancel",
    "media.job.download",
    "media.job.list",
    "library.item.list",
    "library.item.add",
    "note.list",
    "note.get",
    "note.content.get",
    "note.create",
    "note.version.create",
    "note.tree.move",
    "note.link.list",
    "entity.link.list",
    "entity.link.upsert",
    "entity.link.delete",
    "note.doc.view",
    "note.doc.appendBlock",
    "note.base.create",
    "note.base.view",
    "note.base.mutateColumn",
    "note.base.mutateView",
    "note.base.mutateRow",
    "note.base.upsertRow",
    "note.base.runAgentColumn",
    "note.type.list",
    "note.type.read",
    "note.file.list",
    "note.file.get",
    "note.file.write",
    "note.file.delete",
    "note.suggestion.list",
    "note.suggestion.create",
    "note.cover.set",
    "note.asset.import",
];

const HELPER_ORDER: &[&str] = &[
    "channel.message.send",
    "resource.read",
    "channel.message.list",
    "channel.unread.list",
    "session.list",
    "memory.search",
    "memory.create",
    "issue.list",
    "issue.get",
    "issue.split",
    "issue.report",
    "issue.pr.submit",
    "note.list",
    "note.get",
    "note.content.get",
    "note.create",
    "note.version.create",
    "note.tree.move",
    "note.link.list",
    "entity.link.list",
    "entity.link.upsert",
    "entity.link.delete",
    "note.doc.view",
    "note.doc.appendBlock",
    "note.base.create",
    "note.base.view",
    "note.base.mutateColumn",
    "note.base.mutateView",
    "note.base.mutateRow",
    "note.base.upsertRow",
    "note.type.list",
    "note.type.read",
    "note.file.list",
    "note.file.get",
    "note.file.write",
    "note.file.delete",
    "note.suggestion.list",
    "note.suggestion.create",
    "library.item.list",
    "library.item.add",
    "media.image.create",
    "media.job.get",
    "media.job.list",
    "media.job.cancel",
    "media.job.download",
    "note.cover.set",
    "note.asset.import",
];

fn entries() -> Vec<ToolEntry> {
    vec![
        entry!("issue.list", "issue_list", issue::ListArgs => issue::list; orch: "找任务、看一批任务：用户问「哪些在等我」（wantsUser）、「某个仓库有哪些」「卡住了哪些」、记一件事之前查有没有重复（text），都用它；看一张的全部用 issue_get。每行是编号、短标题、现在怎样、仓库、谁在做、等了多久。", helper: "查看工单列表：可按仓库（repo）、状态（status）、关键词（text）、是否只看等用户的（wantsUser）或是否包含已关闭工单（closed）筛选；每行显示编号、短标题、状态、仓库、执行者与附件数量。查看单张工单全文与附件本地路径用 issue_get。"),
        entry!("issue.get", "issue_get", shared::LooseIdArgs => issue::get; orch: "看一个任务的全部：要做的、验收表逐行做到哪了、在等用户什么、来龙去脉；有执行会话在做时加上它上一轮的完整汇报。", helper: "查看一张工单的完整信息：标题与说明、验收表进度（acceptanceNoteId 是验收表，可用 note_base_view 逐行看）、待回答问题、待修项、附件列表及其本地文件路径（可直接读取）、动态里程碑以及关联执行会话的上一轮汇报。"),
        entry!("issue.create", "issue_create", issue::CreateArgs => issue::create; orch: "记下一个任务。不填 start 就放进备选、不开工：用户说「记一下」「回头做」「先写下来」「让某某做、先别开始」时这样用。用户要马上做（「去做」「帮我改一下」）才填 start: true，记下就开工，没并发上限就排队。已经有任务的事不要再建：开工、接着做、换人用 issue_status_update。记之前先用 issue_list 的 text 查有没有差不多的，有就问用户是不是同一件。acceptance 写进它的验收表；draft 让执行会话读过代码把它写成标题、说明、验收标准（花钱），和 start 不一起用。"),
        entry!("issue.update", "issue_update", issue::UpdateArgs => issue::update; orch: "改一个任务：优先级、交付方式随时能改；标题、说明、仓库、谁来做、验收表的标准行只在派出去以前能改。只在用户叫你改时用：你自己看出来该改的，先在频道里问用户。"),
        entry!("issue.status.update", "issue_status_update", issue::StatusArgs => issue::status; orch: "挪一个任务的状态，和用户在看板上拖卡片一样：备选挪到待办就是开工（没并发上限就排队）；排着队的挪回备选是先别开工；等你看挪回待办是带一句话再干一轮；已完成、已取消挪回待办是带一句话重开；挪到待办时 agent 填另一个执行会话就是换人接手（在干的要先 session_stop）；等你看挪到已完成是收尾关单，可附带结构化 deliveryReceipt（pull_request / commit / note / answer），服务端不再代管 git worktree 或自动合并分支；挪到已取消是不做了、执行会话回家。只在用户叫你挪时用；挪不了时照回答里的原因跟用户说。"),
        entry!("issue.comment.create", "issue_comment_create", issue::CommentArgs => issue::comment; orch: "给在做一个任务的执行会话带话：发在任务话题里。它正在干就插进去（不能插话的 runtime 会排到这一轮之后），空闲就开新的一轮。"),
        entry!("issue.review", "issue_review", issue::ReviewArgs => issue::review; orch: "验收一张交回来的任务：先用 issue_diff_get 看改动，对着它的验收标准逐条看。过了（pass: true）就记下验过，完成仍等用户说；没过就把每条要修的写进 findings，执行会话会带着这些接着修一轮。"),
        entry!("issue.diff.get", "issue_diff_get", shared::LooseIdArgs => issue::diff; orch: "看完成一个任务会合进仓库什么：它的提交、改了哪些文件（加减行数）、没提交的改动、会不会冲突。用户问「改了什么」或者完成前想确认时用。"),
        entry!("resource.read", "resource_read", content::ResourceReadArgs => content::resource_read; both: "按 URI 分页读取完整资源。输入里只有摘要和 vv:// 指针时用；offset 是 UTF-16 字符偏移，第一页从 0 开始，后续照回答的 nextOffset 继续。同一会话从 offset 0 读到的动态内容会固定成快照。"),
        entry!("session.list", "session_list", shared::EmptyArgs => issue::sessions; orch: "列出在场的所有执行会话：在做什么、上一轮的结果。", helper: "现在谁在场：每个执行会话的编号、名字、引擎、在哪个仓库、在做什么。"),
        entry!("session.stop", "session_stop", shared::LooseIdArgs => issue::stop; orch: "叫停在做一个任务的执行会话正在做的这一轮：任务和改动都留着，带句话就接着做。"),
        entry!("channel.message.list", "channel_message_list", chat::ReadArgs => chat::read; both: "读一个频道或一个话题里说的话。id 写 #<频道>（比如 #general），或 #<频道>:<消息号>（一个话题），主助手读和用户的私聊写 @user；不填就是你正在回话的地方（执行会话是自己的任务话题）。unread 只读你还没读过的；before 填消息号往前翻。读过的算你看过了。"),
        entry!("channel.list", "channel_list", shared::EmptyArgs => chat::channels; orch: "列出频道：名字、哪个是默认的、是做什么的、默认仓库。频道是安排活的地方。"),
        entry!("channel.create", "channel_create", chat::OpenArgs => chat::open; orch: "开一个新频道：一件长期的事、一个仓库，单独一个地方说话、派活。name 是频道名（字母、数字、汉字、- 和 _），description 写它是做什么的，repo 是它的默认仓库（在这里派的活默认在这个仓库里干）。用户要求了才开。"),
        entry!("channel.update", "channel_update", chat::UpdateArgs => chat::update; orch: "改一个频道是做什么的（description），或它的默认仓库（repo，写空字符串就是不要默认仓库）。"),
        entry!("issue.digest.get", "issue_digest_get", issue::DigestArgs => issue::digest_get; orch: "获取三段式早报（Morning Digest）：（一）近期进展与待处理，（二）按服务端确定性规则计算的各仓库健康度（on_track / at_risk / off_track），（三）待用户点击确认的备选池梳理建议（triage）。用于回答早报/进度总结，绝不擅自改备选工单字段。"),
        entry!("issue.triage.suggest", "issue_triage_suggest", issue::TriageSuggestArgs => issue::triage_suggest; orch: "为备选池（backlog）工单提交一条梳理建议（改优先级、补仓库、关联重复、或建议转待办），只存入待确认列表，绝不直接覆盖工单字段；需要用户在界面或明确点击确认后才生效。"),
        entry!("repo.list", "repo_list", shared::EmptyArgs => plan::repos; orch: "列出工作区下的仓库（每个文件夹是一个仓库）、是不是 git 仓库，以及服务端计算的健康度（on_track / at_risk / off_track）。"),
        entry!("cron.create", "cron_create", plan::CronArgs => plan::cron_create; orch: "定一件按时间来的事：到点时频道里出现一条「⏰ 定时任务」消息，然后你收到它照着做；填了 agent 就直接派那个执行会话去做（任务就是 text），不经过你。when.kind：once（at 填 ISO 时间，带时区，比如 2026-10-13T09:00:00+08:00）、every（minutes 每隔几分钟，至少 1）、daily（time 填 HH:MM）、weekly（days 填周几，0 是周日，加 time）、cron（expr 填五段：分 时 日 月 周几，比如工作日 9 点是 0 9 * * 1-5，每月 1 号 10 点是 0 10 1 * *；前四种说不清的才用它）。text 写清楚到时候做什么、做完告诉谁。"),
        entry!("cron.list", "cron_list", shared::EmptyArgs => plan::cron_list; orch: "列出定时：编号、在哪个频道、什么时候、下次什么时候、到点做什么。"),
        entry!("cron.delete", "cron_delete", shared::LooseIdArgs => plan::cron_delete; orch: "删掉一个定时（编号从 cron_list 看）。"),
        entry!("memory.search", "memory_search", memory::Args | schema::MemorySearchHelperSchema => memory::search; orch: "在执行角色的记忆里找：它们记下的话、用户替它们记的、做过的活。agent 不填就找所有角色；repo 只找那个仓库的和所有仓库都用的。派活前想知道某个仓库有什么约定、谁做过类似的活时用。", helper: "在你的记忆里找：你和用户以前替你的角色记下的话、做过的活。不填 repo 只找这个仓库的和所有仓库都用的；repo 写空字符串也找别的仓库的。干到一半想知道「这个仓库的测试怎么跑」「上次这个坑怎么绕过去的」时用。"),
        entry!("memory.create", "memory_create", schema::MemoryCreateOrchSchema | schema::MemoryCreateHelperSchema => memory::create; orch: "替一个执行角色记一句，它以后派出去的执行会话开工时会想起。用户要某个执行会话以后都记得一件事时用；不填 repo 就是所有仓库都用。用户对你自己说的偏好用 remember。", helper: "往你的记忆里记一句，你的角色以后派出去的执行会话开工时会想起。不填 repo 记这个仓库的；repo 写空字符串记成所有仓库都用的。只记以后还用得上的：约定、坑、命令，不记这一次的进度。"),
        entry!("media.image.create", "media_image_create", schema::MediaImageSchema => content::image_for_who; orch: "替用户提交一次生图任务。只有用户明确要生成图片时使用；提示词会发给 MOSS，可能计费。id 用新的唯一请求编号，网络中断后重试必须保持同一编号和全部参数；不要为了重试换编号。text 为文生图，layout 为布局 JSON，尺寸须为 256–2048 的 16 倍数且总像素不超过 2097152。不支持参考图编辑。返回排队中的任务，不等生图结束；不要密集轮询。用用户的语言回答。", helper: "提交一次生图任务（非阻塞排队）。id 用新的唯一请求编号，重试必须保持同一编号和全部参数。text 为文生图，layout 为布局 JSON，尺寸须为 256–2048 的 16 倍数且总像素不超过 2097152。返回排队中的任务，用 media_job_get 查看进度，ready 后可用 note_asset_import 导入笔记。"),
        entry!("media.understanding.start", "media_understanding_start", shared::LooseIdArgs => content::understand; orch: "按任务 id 执行用户预先登记的图片或视频理解授权。只能在授权频道替用户执行；输入、问题、模型和输出上限已冻结，不能自报上传许可、换参数或提供服务器路径。过期、取消或重启后不能启动。重复同一 id 不重复上传或计费；用 media_job_get 看结果，勿密集轮询。用用户的语言回答。"),
        entry!("media.speech.create", "media_speech_create", schema::MediaSpeechSchema => content::speech; orch: "用户明确要求时生成一次 Flash 或 Pro 单人语音。输入文字、账号与 revision、该账号音色和音频格式，可选择 asynchronous 持久异步任务；文字会发给 MOSS，可能计费。id 与全部参数在重试时保持不变，unknown 不自动重做。返回本机任务，ready 后可用附件；非流式结果不会冒充流式播放，PCM 仅下载。用用户的语言回答。"),
        entry!("media.dialogue.create", "media_dialogue_create", schema::MediaSpeakersSchema => content::dialogue; orch: "用户明确要求时生成多人对话语音。给定唯一说话人 id 与该账号 voice 的映射，以及引用这些 id 的 segments。冻结 id、账号 revision、文字、格式；重复提交只读取同一任务，不重新计费。通过 media_job_get 查询，ready 后取得本机附件。不能替用户确认样本克隆授权。用用户的语言回答。"),
        entry!("media.voiceDesign.create", "media_voice_design_create", schema::MediaVoiceDesignSchema => content::voice_design; orch: "用户明确要求时，提交文字和音色描述生成预览语音。预览不是可复用 voice_id；保存为音色必须由用户在页面明确授权上传。保持同一请求 id 和参数，结果未知不能重复提交新请求。用 media_job_get 查询本机任务。用用户的语言回答。"),
        entry!("media.job.get", "media_job_get", shared::LooseIdArgs => content::job_get; orch: "读取一次媒体任务。图片和语音 ready 才有本机附件；理解结果保留文本和截断信息。unknown 表示厂商可能仍在执行或已计费，不要自动重做。用用户的语言回答。", helper: "查看一次媒体任务（生图/语音/理解）的当前进度与结果附件。"),
        entry!("media.job.cancel", "media_job_cancel", shared::LooseIdArgs => content::job_cancel; orch: "停止媒体任务的本机等待或撤销未执行授权，不保证厂商停止计算或计费。只有用户要取消时使用。用用户的语言回答。", helper: "停止媒体任务的本机等待或撤销未执行授权。"),
        entry!("media.job.download", "media_job_download", shared::LooseIdArgs => content::job_download; orch: "只重试已经生成的图片或语音结果的下载和本机保存，不重新生成；只有 canRetryDownload 为真才使用。用用户的语言回答。", helper: "重试已生成媒体结果的本机下载和保存（仅当 canRetryDownload 为真时使用）。"),
        entry!("media.job.list", "media_job_list", shared::EmptyArgs => content::job_list; orch: "查看最近 100 次媒体任务，包括授权、来源、结果、状态和可用操作。用用户的语言回答。", helper: "列出最近 100 次媒体任务，包括状态、来源与结果附件。"),
        entry!("library.item.list", "library_item_list", schema::LibraryListSchema => content::library_list; both: "列出媒体库：生成的图和声音、用户上传的文件、执行会话和主助手拿回来的文件，最近的在前。每行是 id、名字、类型、大小、来路。要用户以前给过的图或文件，先在这里找。"),
        entry!("library.item.add", "library_item_add", schema::LibraryAddOrchSchema | schema::LibraryAddHelperSchema => content::library_add; orch: "把一个值得留的文件放进媒体库，用户在媒体库页能看到、下载、发到频道：用户要你找的图和文件，或者干活时找到、以后还用得上的。给公网的 https 网址（url）。不要放中间产物、临时文件和代码。回答是它的 id，在消息里提到它用这个 id。", helper: "把一个值得留的文件放进媒体库，用户在媒体库页能看到、下载、发到频道：用户要你找的图和文件，或者干活时找到、以后还用得上的。给公网的 https 网址（url），或你工作区里的一个文件（path）。不要放中间产物、临时文件和代码。回答是它的 id，在消息里提到它用这个 id。"),
        entry!("note.list", "note_list", shared::NoteListArgs | schema::NoteListHelperSchema => content::note_list; orch: "列出笔记：在一个频道里说过的，或为一个任务做的；都不填列出最近的。每行包含 id、标题、noteType、parentId、最新版本号、协同 seq 与作者。", helper: "列出笔记：不填就是为你这个任务做的；channel 填 #<频道> 是在那里说过的。每行包含 id、标题、noteType、parentId、最新版本号、协同 seq 与作者。"),
        entry!("note.get", "note_get", shared::LooseIdArgs => content::note_get; both: "看一篇笔记：每一稿是谁做的、改了什么、层级父子信息，以及在对话里哪条消息。"),
        entry!("note.content.get", "note_content_get", content::NoteContentArgs => content::note_content; both: "读取一篇笔记主入口文件（structure/doc.json、structure/base.json、structure/board.json 或 structure/media.json）的当前或指定版本全文；读写具体文件请用 note_file_list / note_file_get / note_file_write。"),
        entry!("note.create", "note_create", schema::NoteCreateOrchSchema | schema::NoteCreateHelperSchema => content::note_create; orch: "创建一篇目录式实时协作笔记（支持 doc、base、canvas、media 四类）。动笔前先调 note_type_read 读规范。可挂在页面树 parentId 下或频道与任务下。", helper: "创建一篇目录式实时协作笔记（支持 doc、base、canvas、media 四类）。动笔前先调 note_type_read 读规范，再传 title 与 noteType（可附 parentId、主入口 content / 工作区 file 或 files 列表）。"),
        entry!("note.version.create", "note_version_create", schema::NoteVersionOrchSchema | schema::NoteVersionHelperSchema => content::note_version; orch: "为笔记切一个不可变版本快照：可附带更新主入口 content，也可直接对当前目录切版，并在频道发更新卡片。", helper: "为笔记切一个不可变版本快照：可附带更新主入口 content 或工作区 file，也可直接对当前目录切版，并在频道发更新卡片。"),
        entry!("note.tree.move", "note_tree_move", vibevalley_protocol::NoteTreeMoveRequest => content::note_tree_move; both: "移动笔记在页面树中的父节点（parentId 为 null 或空移回顶层）与排序值 sortOrder（自动拦截环形依赖）。"),
        entry!("note.link.list", "note_link_list", vibevalley_protocol::EntityLinkListRequest => content::note_link_list; both: "查询任意实体（笔记、工单、频道、消息、项目、会话、PR）的出链与反向引用。"),
        entry!("entity.link.list", "entity_link_list", vibevalley_protocol::EntityLinkListRequest => content::entity_link_list; both: "查询实体的全局单向关联边（含出链与反向引用），支持按关系类型与发现来源筛选。"),
        entry!("entity.link.upsert", "entity_link_create", shared::EntityLinkCreateArgs => content::entity_link_create; both: "记录 agent 发现的跨实体关联（origin 固定为 agent），必须附带简短依据 reason；禁止写入硬阻塞或系统主槽位。"),
        entry!("entity.link.delete", "entity_link_delete", schema::EntityLinkDeleteSchema => content::entity_link_delete; both: "删除一条全局关联边（对对称关系 automatically 按规范方向匹配）。"),
        entry!("note.doc.view", "note_doc_view", shared::LooseIdArgs => content::note_doc_view; both: "读取 doc 笔记投影后的结构化块树（DocView），含块列表、字数、分页数与提取出的双链。"),
        entry!("note.doc.appendBlock", "note_doc_append_block", vibevalley_protocol::NoteDocAppendBlockRequest => content::note_doc_append_block; orch: "向 doc 笔记的 structure/doc.json 追加或按 afterBlockId 插入一个 DocBlock。", helper: "向 doc 笔记的 structure/doc.json 追加或按 afterBlockId 插入一个 DocBlock（heading/prose/bulleted/numbered/todo/toggle/columns/code/table/chart/baseEmbed/issueCard 等）。"),
        entry!("note.base.create", "note_base_create", vibevalley_protocol::BaseCreateRequest => content::note_base_create; both: "用内置模板（blank、book_shelf、game_library、acceptance、ui_review、watchlist）或自定义列创建多维数据库 Base，并自动绑定行即 Page 子文档。"),
        entry!("note.base.view", "note_base_view", vibevalley_protocol::BaseViewRequest => content::note_base_view; both: "按指定 sheetId 与 viewId 读取经 Rust 计算投影的 BaseViewSnapshot（筛选/排序/分组/统计汇总与当前行数据）。"),
        entry!("note.base.mutateColumn", "note_base_schema_mutate", vibevalley_protocol::BaseColumnMutateRequest => content::note_base_schema_mutate; both: "增删改或重排 Base 的列（含 15 种列类型与 BaseColumnConstraints 强约束）。"),
        entry!("note.base.mutateView", "note_base_view_mutate", vibevalley_protocol::BaseViewMutateRequest => content::note_base_view_mutate; both: "增删改 Base 视图（table/board/gallery/timeline，含 AND/OR filterGroup、多列排序、分组、画廊设置与装修）。"),
        entry!("note.base.mutateRow", "note_base_row_mutate", vibevalley_protocol::BaseRowMutateRequest => content::note_base_row_mutate; both: "批量增删改或重排 Base 行（带强 Schema 校验、自动同步 Row=Page 子文档与封面图）。"),
        entry!("note.base.upsertRow", "note_base_upsert_row", vibevalley_protocol::BaseUpsertRowRequest => content::note_base_upsert_row; both: "在 base 笔记指定 sheet 中新增或更新一行（cells 映射 columnId -> BaseCellValue）。"),
        entry!("note.base.runAgentColumn", "note_base_run_agent_column", vibevalley_protocol::BaseRunAgentColumnRequest => content::note_base_run_agent_column; orch: "批量触发 base 笔记的 agentAction 列：按 promptTemplate 渲染每行任务，配置 spawnIssueRepo 时自动建工单并把执行摘要写回单元。"),
        entry!("note.type.list", "note_type_list", shared::EmptyArgs => content::note_type_list; both: "列出工作台支持的 4 种 NoteType 原语（doc、base、canvas、media）、各自简介、主入口路径及可用参考分册。"),
        entry!("note.type.read", "note_type_read", schema::NoteTypeReadSchema => content::note_type_read; both: "按需读取某一种 NoteType 的目录结构规范与创作技能（SKILL）或参考分册（reference）。动笔前先调它。"),
        entry!("note.file.list", "note_file_list", schema::NoteFileListSchema => content::note_file_list; both: "列出笔记目录（manifest.json、structure/*、asset/*）里的文件清单（路径、MIME、大小、SHA-256 hash 与协同 seq）。"),
        entry!("note.file.get", "note_file_get", schema::NoteFileGetSchema => content::note_file_get; both: "读取笔记目录里某一个文件的当前内容或指定历史版本文件内容，返回文本（utf8）或二进制（base64）及 SHA-256 hash。"),
        entry!("note.file.write", "note_file_write", schema::NoteFileWriteSchema => content::note_file_write; orch: "向笔记目录写入或更新一个或多个文件（支持 expectedHash 乐观并发校验；若目标文件由人类亲手改过，会自动转为审阅建议等待用户接受）。", helper: "向笔记目录写入或更新一个或多个文件（支持 expectedHash 乐观并发校验；若目标文件由人类亲手改过，会自动转为审阅建议而不会粗暴覆盖人类内容）。"),
        entry!("note.file.delete", "note_file_delete", schema::NoteFileDeleteSchema => content::note_file_delete; both: "删除笔记目录里不再需要的 structure/* 或 asset/* 文件（不能删除 manifest.json 或主入口文件）。"),
        entry!("note.suggestion.list", "note_suggestion_list", shared::LooseIdArgs => content::note_suggestion_list; both: "列出笔记上全部审阅建议（待用户确认 / 已接受 / 已拒绝）。"),
        entry!("note.suggestion.create", "note_suggestion_create", schema::NoteSuggestionCreateSchema => content::note_suggestion_create; orch: "对笔记里的某文件（或指定字符区间 startOffset..endOffset）提出审阅建议，等用户在界面点击接受或拒绝。", helper: "对笔记里的某文件（或指定字符区间 startOffset..endOffset）提出审阅建议，等用户在界面点击接受或拒绝（适合润色人类撰写的内容而不直接覆写）。"),
        entry!("note.cover.set", "note_cover_set", vibevalley_protocol::NoteCoverSetRequest => content::note_cover_set; both: "设置、调整纵向裁切焦点（focalY）或清除笔记封面图（支持 note 内的 asset/* 路径、preset:morning/day/evening/night/paper 预设，或 base64 图片数据）。"),
        entry!("note.asset.import", "note_asset_import", vibevalley_protocol::NoteAssetImportRequest => content::note_asset_import; both: "把本机图片、附件、已完成的生图任务（mediaJobId）或公网 HTTPS 图片导入笔记 asset/ 目录，并可选追加为 Doc 图片块（appendMediaBlock）或设为封面（setAsCover）。"),
        entry!("channel.message.send", "channel_message_send", chat::SendArgs => chat::send; helper: "在群聊里发一条消息。id 不填就是你自己的任务话题；#<频道> 是一个频道；#<频道>:<消息号> 是那条消息下面的话题。正文里写 @w3、@主助手、@用户 就是叫谁。目标里有你没看过的新消息时会先不发，把新消息给你看。"),
        entry!("channel.unread.list", "channel_unread_list", shared::EmptyArgs => chat::unread; helper: "列出你还没读的对话：在哪、几条、有没有提到你、最后是谁说的。"),
        entry!("issue.split", "issue_split", issue::SplitArgs => issue::split; helper: "把你手上这个任务拆成几个子任务，挂在它下面，马上派给几个执行会话分头做（有先后的按 needs 等）。读完代码觉得这件活一个人做太大、能分成几件各自独立交付和验证的事时用；一般三到六张，最多 12 张。父子工单只表达任务拆解与 DAG 阻塞关系，各子任务由对应执行会话自主管理分支/worktree 并提交各自的交付凭据。拆完你就别再改代码，汇报拆成了哪几步，这一轮结束。"),
        entry!("issue.report", "issue_report", issue::ReportArgs => issue::report; helper: "结构化报告当前任务的一轮：summary 是净结果；deliveryReceipt 记录本次交付凭据（pull_request / commit / note / answer）。prSubmit=true 提交 PR 后继续跟随 CI/评审；最终交给用户验收用 prSubmit=false。checks 按派活说明里验收表的行 id 逐行回写结果、证据和 before/after 对比（只能写这几列，不能改标准）；有问题或不通过的行则等用户。问题、验收结果和记忆只认这些字段，不从正文猜。用用户的语言填写。"),
        entry!("issue.pr.submit", "issue_pr_submit", issue::PrArgs => issue::pr_submit; helper: "在当前任务获用户明确授权、仓库启用 PR 且本地检查通过后，在本轮运行中推送分支并开立或更新 PR。summary 可填写这次实际改动，作为 PR 说明。它不会合并主分支或结束当前会话。"),
    ]
}

fn build(order: &[&str], for_helper: bool) -> Vec<Tool> {
    let by_op: HashMap<&'static str, ToolEntry> = entries().into_iter().map(|e| (e.op, e)).collect();
    order
        .iter()
        .map(|op| {
            let e = by_op.get(op).unwrap_or_else(|| panic!("missing catalog entry for {op}"));
            let description = if for_helper {
                e.helper_desc.unwrap_or_else(|| panic!("tool {op} missing helper description"))
            } else {
                e.orch_desc.unwrap_or_else(|| panic!("tool {op} missing orchestrator description"))
            };
            let parameters = if for_helper {
                (e.helper_schema.unwrap_or(e.orch_schema))()
            } else {
                (e.orch_schema)()
            };
            Tool::new(
                Words {
                    op: e.op.to_owned(),
                    name: e.name.to_owned(),
                    description: description.to_owned(),
                    parameters,
                },
                e.run,
            )
        })
        .collect()
}

static ORCHESTRATOR: LazyLock<Vec<Tool>> = LazyLock::new(|| build(ORCHESTRATOR_ORDER, false));
static HELPER: LazyLock<Vec<Tool>> = LazyLock::new(|| build(HELPER_ORDER, true));

pub(super) fn orchestrator_tools() -> Vec<Tool> {
    ORCHESTRATOR.clone()
}

pub(super) fn helper_tools() -> Vec<Tool> {
    HELPER.clone()
}
