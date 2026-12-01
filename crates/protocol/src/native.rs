//! Endpoints only the native app serves (not in packages/protocol). They sit
//! beside the generated table: [`crate::endpoint`] finds them too.

macro_rules! define_native_endpoints {
    (default_module: $default_module:literal, $($items:tt)*) => {
        $crate::wire::define_endpoint_table_and_ops! {
            pub const NATIVE_ENDPOINTS,
            native_ops,
            [crate],
            default_module: $default_module,
            $($items)*
        }

        $crate::wire::define_endpoint_id_enum! {
            NativeEndpointId,
            [NATIVE_ENDPOINTS],
            [native_ops],
            "Compile-time exhaustive identifier for every endpoint in [`NATIVE_ENDPOINTS`].",
            $($items)*
        }
    };
}

define_native_endpoints! {
    default_module: "media",
    MediaInputFile "media.input.file" (MediaInputFileInput) -> (AttachmentFile) { can: [User] },
    MediaInputUploadFile "media.input.uploadFile" (MediaInputUploadFileInput) -> (MediaInput) { can: [User] },
    // POST /api/v1/attachment/file stays blocked as a native endpoint; GET /api/v1/attachment/{id}
    // authorizes authenticated remote read-only downloads through this spec.
    /// A kept attachment's file: its absolute path and media type.
    AttachmentFile "attachment.file" (AttachmentFileInput) -> (AttachmentFile) { module: "attachment", can: [User, Remote] },
}

impl NativeEndpointId {
    pub const fn op(self) -> &'static str {
        self.as_op()
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashSet;

    use super::*;

    #[test]
    fn native_endpoint_id_matches_native_endpoints_table_exhaustively() {
        assert_eq!(NativeEndpointId::ALL.len(), NATIVE_ENDPOINTS.len());

        let mut seen = HashSet::new();
        for (idx, ep) in NATIVE_ENDPOINTS.iter().enumerate() {
            let id = NativeEndpointId::from_op(ep.op).unwrap_or_else(|| panic!("missing NativeEndpointId for {}", ep.op));
            assert_eq!(id, NativeEndpointId::ALL[idx], "order mismatch at index {idx} ({})", ep.op);
            assert_eq!(id.op(), ep.op);
            assert_eq!(id.spec().op, ep.op);
            assert_eq!(id.spec(), ep);
            assert!(seen.insert(id), "duplicate NativeEndpointId for {}", ep.op);
        }

        for &id in NativeEndpointId::ALL {
            assert_eq!(NativeEndpointId::from_op(id.op()), Some(id));
            assert_eq!(id.spec().op, id.op());
        }

        assert_eq!(NativeEndpointId::from_op(""), None);
        assert_eq!(NativeEndpointId::from_op("unknown.op"), None);
        NativeEndpointId::assert_all_specs_match_ops();
    }
}
