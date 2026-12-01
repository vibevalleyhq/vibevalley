macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "runtime",
            RuntimeList "runtime.list" () -> (Vec<RuntimeInfo>) { can: [User, Remote] },
            RuntimeRefresh "runtime.refresh" (RuntimeRefreshInput) -> (RuntimeInfo) { about: ["id"], can: [User, Remote] },
            RuntimeSettingUpdate "runtime.setting.update" (RuntimeSettingUpdateInput) -> (RuntimeInfo) { about: ["id"], can: [User] },
            RuntimeMcpList "runtime.mcp.list" (McpListInput) -> (McpListResult) { can: [User, Remote] },
            RuntimeMcpInstall "runtime.mcp.install" (McpInstallInput) -> (McpHostInfo) { about: ["host"], can: [User] },
            RuntimeMcpUninstall "runtime.mcp.uninstall" (McpUninstallInput) -> (McpHostInfo) { about: ["host"], can: [User] },
            RuntimeMcpServerList "runtime.mcpServer.list" (McpServerListInput) -> (McpServerListResult) { about: ["host"], can: [User, Remote] },
            RuntimeMcpServerSave "runtime.mcpServer.save" (McpServerSaveInput) -> (McpServerListResult) { about: ["host"], can: [User] },
            RuntimeMcpServerToggle "runtime.mcpServer.toggle" (McpServerToggleInput) -> (McpServerListResult) { about: ["host"], can: [User] },
            RuntimeMcpServerRemove "runtime.mcpServer.remove" (McpServerRemoveInput) -> (McpServerListResult) { about: ["host"], can: [User] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
