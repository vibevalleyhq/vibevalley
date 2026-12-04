#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use super::*;

crate::wire_types! {
    #[derive(Default)]
    pub struct CronWhenOnce {
        pub at: i64,
    }

    #[derive(Default)]
    pub struct CronWhenEvery {
        pub minutes: i64,
    }

    #[derive(Default)]
    pub struct CronWhenDaily {
        pub time: String,
    }

    #[derive(Default)]
    pub struct CronWhenWeekly {
        pub days: Vec<i64>,
        pub time: String,
    }

    #[derive(Default)]
    pub struct CronWhenExpr {
        pub expr: String,
    }

    /// Told apart by `kind`.
    #[serde(tag = "kind")]
    pub enum CronWhen {
        #[serde(rename = "once")]
        Once(CronWhenOnce),
        #[serde(rename = "every")]
        Every(CronWhenEvery),
        #[serde(rename = "daily")]
        Daily(CronWhenDaily),
        #[serde(rename = "weekly")]
        Weekly(CronWhenWeekly),
        #[serde(rename = "cron")]
        Cron(CronWhenExpr),
    }

    pub struct Cron {
        pub id: String,
        pub name: String,
        pub text: String,
        pub channel: String,
        pub agent: Option<String>,
        pub repo: Option<String>,
        pub when: CronWhen,
        pub tz: String,
        pub enabled: bool,
        pub created: i64,
        pub last_run: Option<i64>,
        pub by: ActorKind,
        pub pending: bool,
    }

    pub struct CronView {
        pub id: String,
        pub name: String,
        pub text: String,
        pub channel: String,
        pub agent: Option<String>,
        pub repo: Option<String>,
        pub when: CronWhen,
        pub tz: String,
        pub enabled: bool,
        pub created: i64,
        pub last_run: Option<i64>,
        pub by: ActorKind,
        pub pending: bool,
        pub when_text: String,
        pub next_text: String,
    }

    pub struct CronRequest {
        pub name: String,
        pub text: String,
        pub channel: Option<String>,
        pub agent: Option<String>,
        pub repo: Option<String>,
        pub when: CronWhen,
        pub tz: Option<String>,
    }

    #[derive(Default)]
    pub struct CronUpdate {
        pub enabled: Option<bool>,
    }

    pub struct FactCronChanged {
        pub at: i64,
        pub cron: Cron,
    }

    #[derive(Default)]
    pub struct FactCronRemoved {
        pub at: i64,
        pub id: String,
    }

    #[derive(Default)]
    pub struct CronUpdateInput {
        pub id: String,
        pub enabled: Option<bool>,
    }

    #[derive(Default)]
    pub struct CronDeleteInput {
        pub id: String,
    }
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "cron";
    types: [CronWhenOnce,
    CronWhenEvery,
    CronWhenDaily,
    CronWhenWeekly,
    CronWhenExpr,
    CronWhen,
    Cron,
    CronView,
    CronRequest,
    CronUpdate,
    FactCronChanged,
    FactCronRemoved,
    CronUpdateInput,
    CronDeleteInput];
    aliases: [];
}
