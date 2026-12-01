macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "debug",
            /// Kept once by its bytes: the same file again is the same attachment.
            AttachmentCreate "attachment.create" (AttachmentUpload) -> (Attachment) { module: "attachment", can: [User, Remote] },
            /// Local regular file imported directly into CAS without base64 framing (`Caller::User` only).
            AttachmentImportPath "attachment.importPath" (AttachmentImportPathInput) -> (Attachment) { module: "attachment", can: [User] },
            ServerHealthGet "server.health.get" () -> (Health) { module: "core", can: [User, Remote] },
            DebugSnapshot "debug.snapshot" () -> (DebugSnapshot) { can: [User] },
            DebugTimelineList "debug.timeline.list" (DebugTimelineQuery) -> (DebugTimelinePage) { can: [User] },
            DebugTimelineClear "debug.timeline.clear" () -> () { can: [User] },
            DebugTrajectoryList "debug.trajectory.list" () -> (Vec<DebugTrajectorySummary>) { can: [User] },
            DebugTrajectoryGet "debug.trajectory.get" (DebugTrajectoryGetRequest) -> (DebugTrajectoryDetail) { about: ["id"], can: [User] },
            DebugTrajectoryExport "debug.trajectory.export" (DebugTrajectoryExportRequest) -> (DebugTrajectoryExportResult) { about: ["id"], can: [User] },
            DebugOverrideSet "debug.override.set" (DebugOverrideConfig) -> (DebugOverrideConfig) { can: [User] },
            DebugBundleExport "debug.bundle.export" () -> (DebugBundleResult) { can: [User] },
            RemoteStatus "remote.status" () -> (RemoteStatus) { module: "remote", can: [User] },
            RemoteEnable "remote.enable" (RemoteEnableRequest) -> (RemoteStatus) { module: "remote", can: [User] },
            RemoteDisable "remote.disable" () -> (RemoteStatus) { module: "remote", can: [User] },
            RemotePairCreate "remote.pair.create" () -> (RemotePairCode) { module: "remote", can: [User] },
            RemotePairExchange "remote.pair.exchange" (RemotePairExchangeRequest) -> (RemotePairExchangeResult) { module: "remote", can: [User, Remote] },
            RemoteDeviceRevoke "remote.device.revoke" (RemoteDeviceRevokeRequest) -> () { module: "remote", about: ["id"], can: [User] },
            RemoteDeviceRotate "remote.device.rotate" () -> (RemoteDeviceRotateResult) { module: "remote", can: [Remote] },
            RemoteMediaSign "remote.media.sign" (RemoteMediaSignRequest) -> (RemoteMediaSignResult) { module: "remote", can: [User, Remote] },
            RemoteWhoami "remote.whoami" () -> (RemoteWhoami) { module: "remote", can: [User, Remote] },
            MachineList "machine.list" () -> (Vec<MachineInfo>) { module: "machine", can: [User, Remote] },
            GameShopList "game.shop.list" () -> (FarmShopView) { module: "game", can: [User, Remote] },
            GameShopBuy "game.shop.buy" (ShopPurchaseRequest) -> (FarmShopView) { module: "game", about: ["id"], can: [User, Remote] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
