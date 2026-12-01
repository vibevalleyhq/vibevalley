macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "cron",
            CronCreate "cron.create" (CronRequest) -> (Cron) { can: [User, Remote, Orchestrator] },
            CronList "cron.list" () -> (Vec<Cron>) { can: [User, Remote, Orchestrator] },
            /// Only what the body gives changes.
            CronUpdate "cron.update" (CronUpdateInput) -> () { about: ["id"], can: [User, Remote] },
            CronDelete "cron.delete" (CronDeleteInput) -> () { about: ["id"], can: [User, Remote, Orchestrator], dry_run: "cron.previewDelete" },
            /// What delete would do, refused as it would be; nothing changes.
            CronPreviewDelete "cron.previewDelete" (CronDeleteInput) -> (Preview) { about: ["id"], can: [User, Remote, Orchestrator] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
