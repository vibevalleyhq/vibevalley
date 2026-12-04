use std::sync::Arc;

use serde::{Deserialize, Serialize};

use vibevalley_oar::{Runtime, find_runtime};

pub use vibevalley_protocol::{LOCAL_MACHINE_ID, MachinePlatform, MachineStatus, RuntimeRef, RuntimeRefParseError};

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct MachineDescriptor {
    pub machine_id: String,
    pub label: String,
    pub platform: MachinePlatform,
    pub status: MachineStatus,
    pub ephemeral: bool,
    pub local: bool,
}

/// An execution host (local process, remote machine over WS, or ephemeral
/// sandbox container) that owns a set of OAR `Runtime`s.
pub trait Machine: Send + Sync {
    fn descriptor(&self) -> MachineDescriptor;
    fn machine_id(&self) -> &str;
    fn runtimes(&self) -> Vec<Arc<dyn Runtime>>;

    fn runtime(&self, runtime_id: &str) -> Option<Arc<dyn Runtime>> {
        let runtimes = self.runtimes();
        find_runtime(&runtimes, runtime_id)
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum MachineRegistryEvent {
    Registered { descriptor: MachineDescriptor },
    Updated { descriptor: MachineDescriptor },
    Unregistered { descriptor: MachineDescriptor },
}

impl MachineRegistryEvent {
    pub fn descriptor(&self) -> &MachineDescriptor {
        match self {
            Self::Registered { descriptor } | Self::Updated { descriptor } | Self::Unregistered { descriptor } => descriptor,
        }
    }

    pub fn machine_id(&self) -> &str {
        &self.descriptor().machine_id
    }
}
