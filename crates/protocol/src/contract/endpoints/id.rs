macro_rules! collect_endpoint_ids {
    ($($m:path),* $(,)?) => {
        collect_endpoint_ids!(@step [] [$($m),*]);
    };
    (@step [$($acc:tt)*] [$head:path $(, $tail:path)*]) => {
        $head!(collect_endpoint_ids, @acc [$($acc)*] [$($tail),*]);
    };
    (@step [$($acc:tt)*] []) => {
        $crate::wire::define_endpoint_id_enum! {
            EndpointId,
            [super::ENDPOINTS],
            [super::ops],
            "Compile-time exhaustive identifier for every endpoint in [`ENDPOINTS`].",
            $($acc)*
        }
    };
    (@acc [$($acc:tt)*] [$($tail:path),*] default_module: $dm:literal, $($items:tt)*) => {
        collect_endpoint_ids!(@step [$($acc)* $($items)*] [$($tail),*]);
    };
}

collect_endpoint_ids!(
    super::agent::endpoints,
    super::runtime::endpoints,
    super::memory::endpoints,
    super::repo::endpoints,
    super::session::endpoints,
    super::issue::endpoints,
    super::cron::endpoints,
    super::channel::endpoints,
    super::connector::endpoints,
    super::media::endpoints,
    super::voice::endpoints,
    super::note::endpoints,
    super::provider::endpoints,
    super::setting::endpoints,
    super::system::endpoints,
);

#[cfg(test)]
mod tests {
    use std::collections::HashSet;

    use super::*;
    use crate::contract::endpoints::ENDPOINTS;

    #[test]
    fn endpoint_id_matches_endpoints_table_exhaustively() {
        assert_eq!(EndpointId::ALL.len(), ENDPOINTS.len());

        let mut seen = HashSet::new();
        for (idx, ep) in ENDPOINTS.iter().enumerate() {
            let id = EndpointId::from_op(ep.op).unwrap_or_else(|| panic!("missing EndpointId for {}", ep.op));
            assert_eq!(id, EndpointId::ALL[idx], "order mismatch at index {idx} ({})", ep.op);
            assert_eq!(id.as_op(), ep.op);
            assert_eq!(id.spec().op, ep.op);
            assert_eq!(id.spec(), ep);
            assert!(seen.insert(id), "duplicate EndpointId for {}", ep.op);
        }

        for &id in EndpointId::ALL {
            assert_eq!(EndpointId::from_op(id.as_op()), Some(id));
            assert_eq!(id.spec().op, id.as_op());
        }

        assert_eq!(EndpointId::from_op(""), None);
        assert_eq!(EndpointId::from_op("unknown.op"), None);
        EndpointId::assert_all_specs_match_ops();
    }
}
