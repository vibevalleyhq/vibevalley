pub mod local;
pub mod registry;
pub mod remote;
#[cfg(test)]
mod tests;
pub mod types;

pub use local::LocalMachine;
pub use registry::MachineRegistry;
pub use remote::{RemoteDispatchMeta, RemoteMachine, RemoteRuntime, RemoteSession};
pub use types::{LOCAL_MACHINE_ID, Machine, MachineDescriptor, MachinePlatform, MachineRegistryEvent, MachineStatus, RuntimeRef, RuntimeRefParseError};
