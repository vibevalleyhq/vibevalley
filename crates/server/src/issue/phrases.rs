//! Typed static phrase catalog loaded from `assets/issue/phrases.json`.

use std::sync::LazyLock;

use serde::Deserialize;

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct IssuePhrases {
    pub paused_wait_resume: String,
    pub paused_user_only: String,
    pub max_turns: String,
    pub connection_lost: String,
    pub wake_input_prefix: String,
    pub wake_input_suffix: String,
    pub edited_tag: String,
    pub everyone_aliases: Vec<String>,
    pub pair_regex: String,
    pub digest_heads: Vec<String>,
    pub digest_all: Vec<String>,
    pub digest_weixin: Vec<String>,
    pub digest_feishu: Vec<String>,
}

static PHRASES: LazyLock<IssuePhrases> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../assets/issue/phrases.json")).expect("valid assets/issue/phrases.json"));

pub(crate) fn issue_phrases() -> &'static IssuePhrases {
    &PHRASES
}
