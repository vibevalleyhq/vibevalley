//! Execution Machine Registry (`machine.list` + WS `MachineBus`).

pub mod pool;
mod service;

pub use pool::{
    LOCAL_MACHINE_ID, LocalMachine, Machine as RuntimeMachine, MachineDescriptor, MachinePlatform, MachineRegistry, MachineRegistryEvent, MachineStatus,
    RemoteDispatchMeta, RemoteMachine, RemoteRuntime, RemoteSession, RuntimeRef, RuntimeRefParseError,
};
pub use service::{MACHINE_HEARTBEAT_MS, Machine, MachineBoxFuture, MachineHost};
