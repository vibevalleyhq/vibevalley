//! Controlled experimental features mounted strictly via `Extension`.

use std::sync::Arc;

use serde::{Deserialize, Serialize};
use vibevalley_oar::Registry;

use crate::extensions::{CodeModeExtension, OarExtension, OarPolicy};
use crate::harness::Harness;

#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ExperimentFlags {
    pub codemode: bool,
    pub oar_delegate: bool,
}

pub fn mount_experiments(harness: &Harness, flags: &ExperimentFlags, oar: Option<(Arc<Registry>, OarPolicy)>) {
    if flags.codemode {
        harness.register_extension(Arc::new(CodeModeExtension::default()));
    }
    if flags.oar_delegate
        && let Some((registry, policy)) = oar
    {
        harness.register_extension(Arc::new(OarExtension::new(registry, policy)));
    }
}

impl Harness {
    pub fn with_experiments(&self, flags: &ExperimentFlags, oar: Option<(Arc<Registry>, OarPolicy)>) -> &Self {
        mount_experiments(self, flags, oar);
        self
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::durable::Store;

    #[tokio::test]
    async fn default_experiment_flags_mount_nothing() -> crate::durable::Result<()> {
        let store = Store::sqlite_memory().await?;
        let harness = Harness::workers_only(store);
        let registry = Arc::new(Registry::new());
        mount_experiments(&harness, &ExperimentFlags::default(), Some((registry, OarPolicy::default())));
        assert!(harness.extension_names().is_empty());
        Ok(())
    }

    #[tokio::test]
    async fn enabled_experiment_flags_mount_expected_extensions() -> crate::durable::Result<()> {
        let store = Store::sqlite_memory().await?;
        let harness = Harness::workers_only(store);
        let registry = Arc::new(Registry::new());
        let flags = ExperimentFlags {
            codemode: true,
            oar_delegate: true,
        };
        harness.with_experiments(&flags, Some((registry, OarPolicy::default())));
        let names = harness.extension_names();
        assert_eq!(names, vec!["codemode", "oar"]);
        Ok(())
    }
}
