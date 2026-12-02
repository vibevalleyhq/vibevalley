use std::sync::atomic::{AtomicU64, Ordering};

use tokio::sync::mpsc;
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::ws::WsWriter;
use vibevalley_protocol::MachineWireFrame;

enum TransportSink {
    Channel(mpsc::UnboundedSender<MachineWireFrame>),
    Writer(WsWriter),
}

/// Active outbound WebSocket channel slot shared across event pumps and local `/mcp` proxies.
pub struct TransportSlot {
    active: Mutex<Option<(u64, TransportSink)>>,
    generation: AtomicU64,
}

impl Default for TransportSlot {
    fn default() -> Self {
        Self::new()
    }
}

impl TransportSlot {
    pub fn new() -> Self {
        Self {
            active: Mutex::new(None),
            generation: AtomicU64::new(0),
        }
    }

    pub fn install(&self, tx: mpsc::UnboundedSender<MachineWireFrame>) -> u64 {
        let id = self.generation.fetch_add(1, Ordering::AcqRel) + 1;
        *self.active.lock() = Some((id, TransportSink::Channel(tx)));
        id
    }

    pub(crate) fn install_writer(&self, writer: WsWriter) -> u64 {
        let id = self.generation.fetch_add(1, Ordering::AcqRel) + 1;
        *self.active.lock() = Some((id, TransportSink::Writer(writer)));
        id
    }

    pub fn clear_if(&self, id: u64) {
        let mut guard = self.active.lock();
        if guard.as_ref().is_some_and(|(cur, _)| *cur == id) {
            *guard = None;
        }
    }

    pub fn send(&self, frame: MachineWireFrame) -> bool {
        let guard = self.active.lock();
        match guard.as_ref() {
            Some((_, TransportSink::Channel(tx))) => tx.send(frame).is_ok(),
            Some((_, TransportSink::Writer(writer))) => serde_json::to_string(&frame).is_ok_and(|text| writer.try_send_text(text).is_ok()),
            None => false,
        }
    }
}
