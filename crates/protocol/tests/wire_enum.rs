use std::collections::BTreeSet;

use vibevalley_protocol::wire::WireEnum;
use vibevalley_protocol::{
    IssueStatus, IssueStatusTone, MachinePlatform, MachineStatus, PhaseKind, PhaseTone, ProviderScene, SessionAction, SessionEventType, ToolAction,
    all_issue_status_specs, all_phase_specs,
};

fn assert_wire_enum_roundtrip<E: WireEnum>() {
    assert!(!E::ALL_SLICE.is_empty(), "WireEnum ALL_SLICE must not be empty");
    let mut seen = BTreeSet::new();
    for &variant in E::ALL_SLICE {
        let wire = variant.wire_str();
        assert!(seen.insert(wire), "duplicate wire string {wire:?}");
        let json = serde_json::to_value(variant).expect("serialize wire enum");
        assert_eq!(json, serde_json::Value::String(wire.to_owned()), "serde != as_str for {variant:?}");
        let back: E = serde_json::from_value(json).expect("deserialize wire enum");
        assert_eq!(back, variant, "serde roundtrip failed for {variant:?}");
        assert_eq!(E::from_wire_str(wire), Some(variant), "from_wire_str failed for {wire:?}");
        assert_eq!(wire.parse::<E>(), Ok(variant), "FromStr failed for {wire:?}");
    }
    assert!(E::from_wire_str("__never_a_valid_wire_variant__").is_none());
    assert!("__never_a_valid_wire_variant__".parse::<E>().is_err());
}

#[test]
fn every_wire_enum_roundtrips_with_serde_and_from_str() {
    assert_wire_enum_roundtrip::<SessionAction>();
    assert_wire_enum_roundtrip::<SessionEventType>();
    assert_wire_enum_roundtrip::<ToolAction>();
    assert_wire_enum_roundtrip::<PhaseKind>();
    assert_wire_enum_roundtrip::<PhaseTone>();
    assert_wire_enum_roundtrip::<IssueStatus>();
    assert_wire_enum_roundtrip::<IssueStatusTone>();
    assert_wire_enum_roundtrip::<MachinePlatform>();
    assert_wire_enum_roundtrip::<MachineStatus>();
    assert_wire_enum_roundtrip::<ProviderScene>();
}

#[test]
fn phase_and_issue_specs_cover_all_variants_in_order() {
    let phase_kinds: Vec<PhaseKind> = all_phase_specs().iter().map(|s| s.kind).collect();
    assert_eq!(phase_kinds, PhaseKind::ALL);
    for kind in PhaseKind::ALL {
        assert_eq!(kind.spec().kind, kind);
        assert_eq!(kind.spec().i18n_key, kind.i18n_key());
    }

    let issue_statuses: Vec<IssueStatus> = all_issue_status_specs().iter().map(|s| s.status).collect();
    assert_eq!(issue_statuses, IssueStatus::ALL);
    for status in IssueStatus::ALL {
        assert_eq!(status.spec().status, status);
    }
}
