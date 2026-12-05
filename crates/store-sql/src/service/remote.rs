//! Dual-backend persistence for paired remote device tokens (`remote_device`).

use std::sync::Arc;

use v_db::table;
use vibevalley_protocol::{Millis, RemoteDeviceSummary};

use crate::db::entity::remote_device::{self, cols};
use crate::db::enums::DbRemotePlatform;
use crate::db::{Database, DbResult};

fn summary_from_model(row: remote_device::Row) -> RemoteDeviceSummary {
    RemoteDeviceSummary {
        id: row.id,
        name: row.name,
        platform: row.platform.into(),
        scope: row.scope,
        created_at: row.created_at,
        last_seen_at: row.last_seen_at,
        expires_at: row.expires_at,
        revoked_at: row.revoked_at,
    }
}

#[derive(Clone)]
pub struct RemoteService {
    db: Arc<Database>,
}

impl RemoteService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self { db }
    }

    pub async fn insert_device(&self, device: &RemoteDeviceSummary, token_hash: &str) -> DbResult<()> {
        table(remote_device::TABLE)
            .insert(|s| {
                s.set(cols::id, device.id.as_str())
                    .set(cols::name, device.name.as_str())
                    .set(cols::platform, DbRemotePlatform::from(device.platform))
                    .set(cols::token_hash, token_hash)
                    .set(cols::scope, device.scope.as_str())
                    .set(cols::created_at, device.created_at)
                    .set(cols::last_seen_at, device.last_seen_at)
                    .set(cols::expires_at, device.expires_at)
                    .set(cols::revoked_at, device.revoked_at)
            })
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn find_device_by_token_hash(&self, token_hash: &str) -> DbResult<Option<RemoteDeviceSummary>> {
        let row = table(remote_device::TABLE)
            .where_eq(cols::token_hash, token_hash)
            .first(self.db.read_pool())
            .await?;
        Ok(row.map(summary_from_model))
    }

    pub async fn find_device_by_id(&self, id: &str) -> DbResult<Option<RemoteDeviceSummary>> {
        let row = table(remote_device::TABLE).where_eq(cols::id, id).first(self.db.read_pool()).await?;
        Ok(row.map(summary_from_model))
    }

    pub async fn list_devices(&self) -> DbResult<Vec<RemoteDeviceSummary>> {
        let rows = table(remote_device::TABLE)
            .order_desc(cols::created_at)
            .order_desc(cols::id)
            .get(self.db.read_pool())
            .await?;
        Ok(rows.into_iter().map(summary_from_model).collect())
    }

    pub async fn touch_device_last_seen(&self, id: &str, at: Millis) -> DbResult<()> {
        table(remote_device::TABLE)
            .where_eq(cols::id, id)
            .update(|s| s.set(cols::last_seen_at, Some(at)))
            .exec(self.db.write_pool())
            .await?;
        Ok(())
    }

    pub async fn rotate_device_token(&self, id: &str, new_token_hash: &str, new_expires_at: Millis, at: Millis) -> DbResult<Option<RemoteDeviceSummary>> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let Some(device) = table(remote_device::TABLE).where_eq(cols::id, id).first(&mut *guard).await? else {
                    return Ok(None);
                };
                if device.revoked_at.is_some() {
                    return Ok(None);
                }
                table(remote_device::TABLE)
                    .where_eq(cols::id, id)
                    .where_null(cols::revoked_at)
                    .update(|s| {
                        s.set(cols::token_hash, new_token_hash)
                            .set(cols::expires_at, Some(new_expires_at))
                            .set(cols::last_seen_at, Some(at))
                    })
                    .exec(&mut *guard)
                    .await?;
                let updated = table(remote_device::TABLE).where_eq(cols::id, id).first(&mut *guard).await?;
                Ok(updated.map(summary_from_model))
            })
            .await
    }

    pub async fn revoke_device(&self, id: &str, at: Millis) -> DbResult<bool> {
        v_db::tx(self.db.as_ref())
            .once(|tx| async move {
                let mut guard = tx.conn().lock().await;
                let Some(device) = table(remote_device::TABLE).where_eq(cols::id, id).first(&mut *guard).await? else {
                    return Ok(false);
                };
                if device.revoked_at.is_none() {
                    table(remote_device::TABLE)
                        .where_eq(cols::id, id)
                        .where_null(cols::revoked_at)
                        .update(|s| s.set(cols::revoked_at, Some(at)))
                        .exec(&mut *guard)
                        .await?;
                }
                Ok(true)
            })
            .await
    }
}
