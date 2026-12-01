//! Execution Machine Registry (`machine.list` + WS `MachineBus`):
//! owns `Arc<MachineRegistry>` (`"local"` + dynamic remote/sandbox hosts),
//! drives authenticated `/api/v1/machine/ws` connections, serves
//! `MachineAttachmentFetch` via [`MachineHost`], projects machine presence,
//! and triggers heartbeats on system wake notifications.

mod service;

pub use service::{MACHINE_HEARTBEAT_MS, Machine, MachineBoxFuture, MachineHost};
pub use vibevalley_machine::{RemoteDispatchMeta, RemoteMachine, RemoteRuntime, RemoteSession};
