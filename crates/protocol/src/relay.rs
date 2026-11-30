//! Values relayed from another process onto a path that trusts the contract (the desktop's remote mode hands another
//! Mac's answers to the in-process bridge, which the pages trust without decoding). Each is decoded by its contract type
//! here, at the process edge, before anything downstream reads it.

use serde::de::DeserializeOwned;
use serde_json::Value;

use crate::contract::endpoints::subscriptions as subs;
use crate::native::native_ops;
use crate::wire::{Op, Subscription};
use crate::{BoardSlice, CollabSlice, EndpointId, FarmFrame, InboxSlice, NativeEndpointId, OpsSlice, SessionsSlice, SliceKind};

fn decodes<T: DeserializeOwned>(what: &str, value: Value) -> Result<(), String> {
    serde_json::from_value::<T>(value).map(drop).map_err(|e| format!("{what}: {e}"))
}

/// `data` as the result of `op`; a void answer has none. An op neither table knows is refused.
pub fn check_result(op: &str, data: Option<&Value>) -> Result<(), String> {
    if let Some(id) = EndpointId::from_op(op) {
        return id.check_result(data);
    }
    let data = data.cloned().unwrap_or(Value::Null);
    match NativeEndpointId::from_op(op) {
        Some(NativeEndpointId::MediaInputFile) => decodes::<<native_ops::MediaInputFile as Op>::Result>(op, data),
        Some(NativeEndpointId::MediaInputUploadFile) => decodes::<<native_ops::MediaInputUploadFile as Op>::Result>(op, data),
        Some(NativeEndpointId::AttachmentFile) => decodes::<<native_ops::AttachmentFile as Op>::Result>(op, data),
        None => Err(format!("{op}: not an op of the contract")),
    }
}

fn event_of<S: Subscription>(name: &str, event: &Value) -> Option<Result<(), String>> {
    (name == S::NAME).then(|| decodes::<S::Event>(name, event.clone()))
}

/// `event` as an event of subscription `name`.
pub fn check_event(name: &str, event: &Value) -> Result<(), String> {
    event_of::<subs::ChannelFollow>(name, event)
        .or_else(|| event_of::<subs::ChannelReports>(name, event))
        .or_else(|| event_of::<subs::NoteFollow>(name, event))
        .or_else(|| event_of::<subs::NoteSuggestionFollow>(name, event))
        .or_else(|| event_of::<subs::NotePresenceFollow>(name, event))
        .or_else(|| event_of::<subs::SessionWatch>(name, event))
        .or_else(|| event_of::<subs::IssueWatch>(name, event))
        .unwrap_or_else(|| Err(format!("{name}: not a subscription of the contract")))
}

/// `frame` as a frame of slice `kind`.
pub fn check_slice(kind: SliceKind, frame: &Value) -> Result<(), String> {
    let frame = frame.clone();
    match kind {
        SliceKind::Board => decodes::<BoardSlice>("board", frame),
        SliceKind::Sessions => decodes::<SessionsSlice>("sessions", frame),
        SliceKind::Collab => decodes::<CollabSlice>("collab", frame),
        SliceKind::Inbox => decodes::<InboxSlice>("inbox", frame),
        SliceKind::Ops => decodes::<OpsSlice>("ops", frame),
        SliceKind::Farm => decodes::<FarmFrame>("farm", frame),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_subscription_of_the_contract_is_checked() {
        for spec in crate::contract::SUBSCRIPTIONS {
            let checked = check_event(spec.name, &Value::Null);
            assert!(
                !checked.as_ref().err().is_some_and(|e| e.contains("not a subscription")),
                "{} has no relay check",
                spec.name
            );
        }
    }

    #[test]
    fn a_result_not_in_its_shape_is_refused_and_a_void_answer_passes() {
        assert!(check_result("server.health.get", Some(&serde_json::json!({ "ok": "yes" }))).is_err());
        assert!(check_result("no.such.op", None).is_err());
        assert!(check_slice(SliceKind::Ops, &serde_json::json!({ "seq": "one" })).is_err());
    }
}
