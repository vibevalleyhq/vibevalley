//! What a call says to a model (`voice/prompt`).

use std::sync::LazyLock;

use serde::Deserialize;

#[derive(Deserialize)]
pub(crate) struct VoicePrompts {
    pub(crate) spoken: String,
    pub(crate) moss_tail: String,
    pub(crate) moss_greeting: String,
    pub(crate) call_name: String,
    pub(crate) asr_name: String,
    pub(crate) ring_more: String,
    pub(crate) how_brief: String,
    pub(crate) how_merged: String,
    pub(crate) how_many: String,
    pub(crate) ring_line: String,
    pub(crate) on_call_line: String,
}

static PROMPTS: LazyLock<VoicePrompts> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../assets/voice/prompt.json")).expect("valid voice/prompt.json"));

pub(crate) fn prompts() -> &'static VoicePrompts {
    &PROMPTS
}

/// What a MOSS call's own model is told: how to open, and that farm work
/// goes through the orchestrator.
pub fn moss_instructions(greeting: &str) -> String {
    let p = prompts();
    if greeting.is_empty() {
        p.moss_tail.clone()
    } else {
        p.moss_greeting.replace("{greeting}", greeting).replace("{tail}", &p.moss_tail)
    }
}

/// Persona used when MOSS Live is started inside an active Whiteboard Meeting.
pub fn whiteboard_meeting_persona(title: &str) -> String {
    let board = if title.trim().is_empty() { "当前白板" } else { title.trim() };
    format!(
        "你是 VibeValley 白板实时会议助手，正在和用户一起对着白板「{board}」进行头脑风暴与方案评审。\
         你说话自然、简短、直奔主题，像坐在旁边的资深架构师搭档；不要提及农场、帮工或与当前白板无关的角色。"
    )
}

/// Scenario-driven tool-calling rubric injected for Whiteboard Meeting sessions.
pub fn whiteboard_meeting_instructions(title: &str, note_id: &str) -> String {
    let board = if title.trim().is_empty() { "当前白板" } else { title.trim() };
    format!(
        "当前活跃白板：「{board}」（noteId={note_id}；调用白板工具时可省略 noteId，默认作用于当前白板）。\n\
         【工具调用时机】\n\
         1. 读取白板：用户问画板上有什么、或你还不清楚画布内容时，先调用 `whiteboard_snapshot`。它是同步快工具，拿到结果后直接讲重点，不要说“稍等一下/正在读”。\n\
         2. 镜头引导与高亮：当你们讨论某个具体卡片、风险或分区时，主动调用 `whiteboard_focus` 把画面平滑缩放过去，并调用 `whiteboard_highlight` 高亮对应元素（讲完或切话题时可 clear）。\n\
         3. 即时记录与标注：达成结论、识别风险或拆出待办时，直接调用 `whiteboard_add_sticky` 贴便签，或用 `whiteboard_annotate` 在目标元素旁挂轻量标注。\n\
         4. 整理与模板：需要铺设会议分区或整理画布时调用 `whiteboard_apply_template`。\n\
         5. 后台派发：只有需要画复杂流程图、生成图片或查代码库时，才调用 `whiteboard_dispatch_agent` 或 `ask_orchestrator`。\n\
         【口语风格】每次回答控制在 2-4 句，先给结论再补关键点，绝不念出工具名或 JSON 字段。"
    )
}

/// What the MOSS model reads of its one tool.
pub const ASK_ORCHESTRATOR: &str =
    "Consult the farm's orchestrator whenever the user asks about farm status, issues, helpers, memories, notes, or wants work dispatched.";
pub const ASK_ORCHESTRATOR_QUESTION: &str = "The user's exact request or question for the orchestrator.";

/// Dictation-only persona/instructions so MOSS Live streams input transcripts without replying aloud.
pub const ASR_PERSONA: &str = include_str!("../../assets/voice/asr_persona.txt");
pub const ASR_INSTRUCTIONS: &str = include_str!("../../assets/voice/asr_instructions.txt");

/// Lightweight post-stop transcript polish prompt: punctuation restoration + filler/repetition cleanup.
pub const ASR_POLISH_SYSTEM: &str = include_str!("../../assets/voice/asr_polish_system.txt");

/// What the orchestrator is given to tell the user on the call: everything
/// that waited, as one; a call that answers a ring opens with what rang.
pub fn on_call_line(texts: &[String], ring: Option<&str>) -> String {
    let p = prompts();
    let list = texts.iter().map(|t| format!("- {t}")).collect::<Vec<_>>().join("\n");
    if let Some(ring) = ring {
        let more = if list.is_empty() {
            String::new()
        } else {
            p.ring_more.replace("{list}", &list)
        };
        let how = if texts.is_empty() { &p.how_brief } else { &p.how_merged };
        return p
            .ring_line
            .replace("{ring}", ring)
            .replace("{more}", &more)
            .replace("{how}", how)
            .replace("{spoken}", &p.spoken);
    }
    let how = if texts.len() > 1 {
        p.how_many.replace("{count}", &texts.len().to_string())
    } else {
        p.how_brief.clone()
    };
    p.on_call_line.replace("{list}", &list).replace("{how}", &how).replace("{spoken}", &p.spoken)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_orchestrator_is_asked_for_one_answer_of_everything_that_waited() {
        let one = on_call_line(&["A 做完了".into()], None);
        assert!(one.starts_with("【要告诉用户】\n- A 做完了\n\n") && one.contains("一两句，口语"), "{one}");
        let two = on_call_line(&["A".into(), "B".into()], None);
        assert!(two.contains("- A\n- B") && two.contains("这 2 件合成一段说"), "{two}");
        let ring = on_call_line(&[], Some("#3 等你验收"));
        assert!(
            ring.starts_with("用户接起了你打的电话。你打电话是为了这件事：#3 等你验收\n先开口说这些：一两句，"),
            "{ring}"
        );
        assert!(on_call_line(&["又一件".into()], Some("x")).contains("\n这期间又有：\n- 又一件\n先开口说这些：合成一段说，"));
        assert_eq!(moss_instructions(""), "涉及农场现状、工单、帮工或派活时调用 ask_orchestrator。");
        assert!(moss_instructions("来啦").starts_with("开场先简短问候：「来啦」。"));
    }
}
