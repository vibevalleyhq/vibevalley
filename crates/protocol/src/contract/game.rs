#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;
use crate::wire::*;

crate::wire_enum! {
    pub enum AchievementCategory {
        Starter => "starter",
        Harvest => "harvest",
        Craft => "craft",
        Thrift => "thrift",
        Team => "team",
        Secret => "secret",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AchievementTier {
    pub need: i64,
    pub title: String,
    pub coins: i64,
    pub reached: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Achievement {
    pub id: String,
    pub category: AchievementCategory,
    pub title: String,
    pub detail: String,
    pub unit: Option<String>,
    pub wearable: bool,
    pub tiers: Vec<AchievementTier>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AchievementStanding {
    pub id: String,
    pub tier: i64,
    pub count: i64,
    pub next: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AchievementList {
    pub items: Vec<Achievement>,
    pub standings: Vec<AchievementStanding>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PlayAction {
    pub at: i64,
    pub action: SessionAction,
    pub label: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PlayActionView {
    pub at: i64,
    pub action: SessionAction,
    pub label: String,
    pub action_text: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionPlay {
    pub station: i64,
    pub tools_this_run: i64,
    pub counts: BTreeMap<String, i64>,
    pub files: Vec<String>,
    pub commands: Vec<String>,
    pub run_started_at: Option<i64>,
    pub history: Vec<PlayAction>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct SessionPlayView {
    pub station: i64,
    pub tools_this_run: i64,
    pub counts: BTreeMap<String, i64>,
    pub files: Vec<String>,
    pub commands: Vec<String>,
    pub run_started_at: Option<i64>,
    pub history: Vec<PlayActionView>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct CommitCount {
    pub total: i64,
    pub repos: Vec<Repo>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Unlock {
    pub id: String,
    pub tier: i64,
    pub at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct AgentTally {
    pub hired: i64,
    pub harvested: i64,
    pub failed: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ProgressTitle {
    pub id: String,
    pub tier: i64,
}

crate::wire_enum! {
    pub enum ShopItemKind {
        Decoration => "decoration",
        Template => "template",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct YardDecorationPlacement {
    pub asset: String,
    pub x: JsNumber,
    pub z: JsNumber,
    pub yaw_deg: JsNumber,
    pub scale: JsNumber,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct YardDecoration {
    pub id: String,
    pub asset: String,
    pub title: String,
    pub x: JsNumber,
    pub z: JsNumber,
    pub yaw_deg: JsNumber,
    pub scale: JsNumber,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ShopItem {
    pub id: String,
    pub kind: ShopItemKind,
    pub title: String,
    pub detail: String,
    pub price: i64,
    pub owned: bool,
    pub decoration: Option<YardDecorationPlacement>,
    pub template: Option<IssueTemplate>,
}

crate::wire_enum! {
    pub enum DailyTaskKind {
        TestsPassed => "tests_passed",
        ReviewsCompleted => "reviews_completed",
        CleanHarvest => "clean_harvest",
        MilestoneDone => "milestone_done",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DailyTask {
    pub id: String,
    pub kind: DailyTaskKind,
    pub title: String,
    pub detail: String,
    pub progress: i64,
    pub target: i64,
    pub reward_coins: i64,
    pub completed: bool,
    pub settled: bool,
    pub settled_at: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct DailyTaskBoard {
    pub day: String,
    pub tasks: Vec<DailyTask>,
    pub settled_coins_today: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FarmShopView {
    pub coins: i64,
    pub items: Vec<ShopItem>,
    pub daily: DailyTaskBoard,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ShopPurchaseRequest {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Progress {
    pub coins: i64,
    pub streak: i64,
    pub best_streak: i64,
    pub counts: BTreeMap<String, i64>,
    pub unlocked: Vec<Unlock>,
    pub title: Option<ProgressTitle>,
    pub agents: BTreeMap<String, AgentTally>,
    pub multiplier: Option<JsNumber>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<String>>"))]
    pub purchased: Vec<String>,
    pub daily: Option<DailyTaskBoard>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ProgressNews {
    pub coins: Option<i64>,
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
    pub session: Option<SessionId>,
    pub unlocked: Vec<Unlock>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FarmLevel {
    pub level: i64,
    pub xp: i64,
    pub need: i64,
}

crate::wire_enum! {
    pub enum Crop {
        Empty => "empty",
        Seeded => "seeded",
        Sprout => "sprout",
        Leafy => "leafy",
        Flowering => "flowering",
        Wheat => "wheat",
        Carrot => "carrot",
        Withered => "withered",
        Weeds => "weeds",
        Dry => "dry",
        Harvested => "harvested",
        Locked => "locked",
    }
}

crate::wire_enum! {
    pub enum BadgeTone {
        Ripe => "ripe",
        Bug => "bug",
        Stuck => "stuck",
        Rest => "rest",
        Wait => "wait",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct Badge {
    pub text: String,
    pub tone: BadgeTone,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct PlotView {
    pub crop: Crop,
    pub badge: Option<Badge>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FarmView {
    pub level: FarmLevel,
    /// Each issue's plot, by the issue's id (`plotKeyOf`): a reopened issue's new session draws on the same one.
    pub plots: BTreeMap<String, PlotView>,
    /// Each session's station and step history, by the session's id; the farm reads only this.
    pub plays: BTreeMap<String, SessionPlayView>,
    /// Unlocked yard decorations rendered in the 3D diorama scene.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<Vec<YardDecoration>>"))]
    pub decorations: Vec<YardDecoration>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FarmFrame {
    pub seq: i64,
    pub view: FarmView,
    pub progress: Option<Progress>,
    pub effects: Vec<GameEffect>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct GameEffectReward {
    /// The session whose work paid; none for a reward of the farm as a whole.
    #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
    pub session_id: Option<SessionId>,
    pub coins: i64,
    pub streak: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct GameEffectPenalty {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session_id: SessionId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct GameEffectLevelUp {
    pub level: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct GameEffectAchievement {
    pub achievement: String,
    pub tier: i64,
    pub title: String,
    pub reached: String,
    pub detail: String,
    pub coins: i64,
    pub one_off: bool,
}

/// Told apart by `kind`.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum GameEffect {
    #[serde(rename = "reward")]
    Reward(GameEffectReward),
    #[serde(rename = "penalty")]
    Penalty(GameEffectPenalty),
    #[serde(rename = "levelUp")]
    LevelUp(GameEffectLevelUp),
    #[serde(rename = "achievement")]
    Achievement(GameEffectAchievement),
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryHarvested {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
    pub agent: Option<String>,
    pub repo: String,
    pub runtime: String,
    pub commits: i64,
    pub cny: Option<JsNumber>,
    pub runs: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryFailed {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
    pub agent: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryConflicted {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryTold {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryReviewed {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryFamily {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue: IssueId,
    pub merged: i64,
    pub parallel: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryHandoff {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
    pub to: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryCalled {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryHired {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub session: SessionId,
    pub agent: Option<String>,
}

crate::wire_enum! {
    pub enum LedgerEntryMomentKind {
        Opened => "opened",
        Split => "split",
        Voice => "voice",
        Busy6 => "busy6",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryMoment {
    pub at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryLevel {
    pub at: i64,
    pub level: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryTitled {
    pub at: i64,
    pub achievement: Option<String>,
    pub tier: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryPurchased {
    pub at: i64,
    pub item_id: String,
    pub item_kind: ShopItemKind,
    pub price: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryDailySettled {
    pub at: i64,
    pub day: String,
    pub task_id: String,
    pub task_kind: DailyTaskKind,
    pub coins: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryCheckPassed {
    pub at: i64,
    pub key: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryReviewCompleted {
    pub at: i64,
    pub key: String,
    pub passed: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LedgerEntryDelivered {
    pub at: i64,
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::IssueId"))]
    pub issue: IssueId,
    pub clean: bool,
}

/// Told apart by `kind`.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum LedgerEntry {
    #[serde(rename = "harvested")]
    Harvested(LedgerEntryHarvested),
    #[serde(rename = "failed")]
    Failed(LedgerEntryFailed),
    #[serde(rename = "conflicted")]
    Conflicted(LedgerEntryConflicted),
    #[serde(rename = "told")]
    Told(LedgerEntryTold),
    #[serde(rename = "reviewed")]
    Reviewed(LedgerEntryReviewed),
    #[serde(rename = "family")]
    Family(LedgerEntryFamily),
    #[serde(rename = "handoff")]
    Handoff(LedgerEntryHandoff),
    #[serde(rename = "called")]
    Called(LedgerEntryCalled),
    #[serde(rename = "hired")]
    Hired(LedgerEntryHired),
    #[serde(rename = "opened")]
    Opened(LedgerEntryMoment),
    #[serde(rename = "split")]
    Split(LedgerEntryMoment),
    #[serde(rename = "voice")]
    Voice(LedgerEntryMoment),
    #[serde(rename = "busy6")]
    Busy6(LedgerEntryMoment),
    #[serde(rename = "level")]
    Level(LedgerEntryLevel),
    #[serde(rename = "titled")]
    Titled(LedgerEntryTitled),
    #[serde(rename = "purchased")]
    Purchased(LedgerEntryPurchased),
    #[serde(rename = "dailySettled")]
    DailySettled(LedgerEntryDailySettled),
    #[serde(rename = "checkPassed")]
    CheckPassed(LedgerEntryCheckPassed),
    #[serde(rename = "reviewCompleted")]
    ReviewCompleted(LedgerEntryReviewCompleted),
    #[serde(rename = "delivered")]
    Delivered(LedgerEntryDelivered),
}

impl LedgerEntry {
    pub fn at(&self) -> i64 {
        match self {
            LedgerEntry::Harvested(e) => e.at,
            LedgerEntry::Failed(e) => e.at,
            LedgerEntry::Conflicted(e) => e.at,
            LedgerEntry::Told(e) => e.at,
            LedgerEntry::Reviewed(e) => e.at,
            LedgerEntry::Family(e) => e.at,
            LedgerEntry::Handoff(e) => e.at,
            LedgerEntry::Called(e) => e.at,
            LedgerEntry::Hired(e) => e.at,
            LedgerEntry::Opened(e) | LedgerEntry::Split(e) | LedgerEntry::Voice(e) | LedgerEntry::Busy6(e) => e.at,
            LedgerEntry::Level(e) => e.at,
            LedgerEntry::Titled(e) => e.at,
            LedgerEntry::Purchased(e) => e.at,
            LedgerEntry::DailySettled(e) => e.at,
            LedgerEntry::CheckPassed(e) => e.at,
            LedgerEntry::ReviewCompleted(e) => e.at,
            LedgerEntry::Delivered(e) => e.at,
        }
    }

    pub fn with_at(mut self, at: i64) -> Self {
        match &mut self {
            LedgerEntry::Harvested(e) => e.at = at,
            LedgerEntry::Failed(e) => e.at = at,
            LedgerEntry::Conflicted(e) => e.at = at,
            LedgerEntry::Told(e) => e.at = at,
            LedgerEntry::Reviewed(e) => e.at = at,
            LedgerEntry::Family(e) => e.at = at,
            LedgerEntry::Handoff(e) => e.at = at,
            LedgerEntry::Called(e) => e.at = at,
            LedgerEntry::Hired(e) => e.at = at,
            LedgerEntry::Opened(e) | LedgerEntry::Split(e) | LedgerEntry::Voice(e) | LedgerEntry::Busy6(e) => e.at = at,
            LedgerEntry::Level(e) => e.at = at,
            LedgerEntry::Titled(e) => e.at = at,
            LedgerEntry::Purchased(e) => e.at = at,
            LedgerEntry::DailySettled(e) => e.at = at,
            LedgerEntry::CheckPassed(e) => e.at = at,
            LedgerEntry::ReviewCompleted(e) => e.at = at,
            LedgerEntry::Delivered(e) => e.at = at,
        }
        self
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct ChooseTitleRequest {
    pub achievement: Option<String>,
    pub tier: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactProgressChangedStation {
    #[cfg_attr(feature = "ts-gen", ts(as = "crate::typescript::SessionId"))]
    pub id: SessionId,
    pub station: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactProgressChanged {
    pub at: i64,
    pub progress: Option<Progress>,
    pub news: Option<ProgressNews>,
    pub commits: Option<CommitCount>,
    pub station: Option<FactProgressChangedStation>,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "game";
    types: [AchievementCategory,
    AchievementTier,
    Achievement,
    AchievementStanding,
    AchievementList,
    PlayAction,
    PlayActionView,
    SessionPlay,
    SessionPlayView,
    CommitCount,
    Unlock,
    AgentTally,
    ProgressTitle,
    ShopItemKind,
    YardDecorationPlacement,
    YardDecoration,
    ShopItem,
    DailyTaskKind,
    DailyTask,
    DailyTaskBoard,
    FarmShopView,
    ShopPurchaseRequest,
    Progress,
    ProgressNews,
    FarmLevel,
    Crop,
    BadgeTone,
    Badge,
    PlotView,
    FarmView,
    FarmFrame,
    GameEffectReward,
    GameEffectPenalty,
    GameEffectLevelUp,
    GameEffectAchievement,
    GameEffect,
    LedgerEntryHarvested,
    LedgerEntryFailed,
    LedgerEntryConflicted,
    LedgerEntryTold,
    LedgerEntryReviewed,
    LedgerEntryFamily,
    LedgerEntryHandoff,
    LedgerEntryCalled,
    LedgerEntryHired,
    LedgerEntryMomentKind,
    LedgerEntryMoment,
    LedgerEntryLevel,
    LedgerEntryTitled,
    LedgerEntryPurchased,
    LedgerEntryDailySettled,
    LedgerEntryCheckPassed,
    LedgerEntryReviewCompleted,
    LedgerEntryDelivered,
    LedgerEntry,
    ChooseTitleRequest,
    FactProgressChangedStation,
    FactProgressChanged];
    aliases: [];
}
