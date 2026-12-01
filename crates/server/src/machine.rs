//! Thin server adapter for [`vibevalley_execution::machine`].

use std::sync::Arc;

use vibevalley_core::SliceMask;
use vibevalley_kit::task::TaskGroup;
use vibevalley_oar::Registry;
use vibevalley_protocol::{ApiError, BizCode, Machine as ProtocolMachine};

pub use vibevalley_execution::machine::*;

use crate::context::Context;
use crate::storage::Storage;
use crate::{MachineBus, MachineConnection, SharedMachineBus};

pub struct ServerMachineHost {
    pub ctx: Arc<Context>,
    pub storage: Arc<Storage>,
}

impl MachineHost for ServerMachineHost {
    fn now(&self) -> i64 {
        self.ctx.now()
    }

    fn task(&self) -> &TaskGroup {
        &self.ctx.task
    }

    fn mark_dirty(&self, mask: SliceMask) {
        self.ctx.mark_dirty(mask);
    }

    fn upsert_live_machine(&self, machine: ProtocolMachine) -> bool {
        self.ctx.live.upsert_machine(machine)
    }

    fn remove_live_machine(&self, id: &str) -> bool {
        self.ctx.live.remove_machine(id)
    }

    fn read_attachment_bytes_async<'a>(&'a self, id: &'a str) -> MachineBoxFuture<'a, Result<(String, Vec<u8>), ApiError>> {
        Box::pin(async move {
            let file = self.storage.file_async(id).await?;
            let bytes = tokio::fs::read(&file.path)
                .await
                .map_err(|e| ApiError::new(BizCode::InternalError, format!("attachment read failed: {e}")))?;
            Ok((file.r#type, bytes))
        })
    }
}

pub struct MachineBusAdapter(pub Arc<Machine>);

impl MachineBus for MachineBusAdapter {
    fn accept_connection(&self, conn: MachineConnection) {
        self.0.accept_connection(conn.incoming, conn.outgoing);
    }
}

pub fn open_machine(ctx: Arc<Context>, registry: Arc<Registry>, storage: Arc<Storage>, server_version: String) -> Arc<Machine> {
    Machine::open(Arc::new(ServerMachineHost { ctx, storage }), registry, server_version)
}

pub fn machine_bus(machine: &Arc<Machine>) -> SharedMachineBus {
    Arc::new(MachineBusAdapter(machine.clone()))
}
