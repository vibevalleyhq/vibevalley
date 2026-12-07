//! Thin server adapter for [`vibevalley_agent::memory`].

use std::sync::Arc;

use vibevalley_protocol::{ActorKind, Memory as MemoryItem};

pub use vibevalley_agent::memory::*;

use crate::context::{Context, OutboxEvent};
use crate::service::memory::NewMemory;

pub struct ServerMemoryHost(pub Arc<Context>);

impl MemoryHost for ServerMemoryHost {
    fn now(&self) -> i64 {
        self.0.now()
    }

    fn memory_get<'a>(&'a self, id: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Option<MemoryItem>>> {
        Box::pin(async move { self.0.service.memory.get(id).await.map_err(MemoryStoreError::storage) })
    }

    fn memory_list<'a>(&'a self, agent: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>> {
        Box::pin(async move { self.0.service.memory.list(agent).await.map_err(MemoryStoreError::storage) })
    }

    fn memory_list_all<'a>(&'a self, agent: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>> {
        Box::pin(async move { self.0.service.memory.list_all(agent).await.map_err(MemoryStoreError::storage) })
    }

    fn memory_list_all_active<'a>(&'a self) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>> {
        Box::pin(async move { self.0.service.memory.list_all_active().await.map_err(MemoryStoreError::storage) })
    }

    fn memory_list_farm_profiles<'a>(&'a self) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>> {
        Box::pin(async move { self.0.service.memory.list_farm_profiles().await.map_err(MemoryStoreError::storage) })
    }

    fn memory_search<'a>(&'a self, agent: &'a str, text: &'a str, limit: u64) -> MemoryBoxFuture<'a, MemoryHostResult<Option<Vec<MemoryItem>>>> {
        Box::pin(async move {
            self.0
                .service
                .memory
                .search(agent, text, limit)
                .await
                .map(Some)
                .map_err(MemoryStoreError::storage)
        })
    }

    fn memory_insert_superseding<'a>(
        &'a self,
        entry: &'a NewMemory,
        is_similar: Arc<dyn Fn(&MemoryItem) -> bool + Send + Sync>,
    ) -> MemoryBoxFuture<'a, MemoryHostResult<()>> {
        Box::pin(async move {
            self.0
                .service
                .memory
                .insert_superseding(entry, |existing| is_similar(existing))
                .await
                .map(|_| ())
                .map_err(MemoryStoreError::storage)
        })
    }

    fn memory_rewrite_agent_notes<'a>(&'a self, agent: &'a str, entries: &'a [NewMemory]) -> MemoryBoxFuture<'a, MemoryHostResult<usize>> {
        Box::pin(async move {
            self.0
                .service
                .memory
                .rewrite_agent_notes(agent, entries)
                .await
                .map_err(MemoryStoreError::storage)
        })
    }

    fn memory_delete<'a>(&'a self, agent: &'a str, id: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<()>> {
        Box::pin(async move { self.0.service.memory.delete(agent, id).await.map(|_| ()).map_err(MemoryStoreError::storage) })
    }

    fn memory_record_recalled<'a>(&'a self, ids: &'a [String], at: i64) -> MemoryBoxFuture<'a, MemoryHostResult<()>> {
        Box::pin(async move {
            self.0
                .service
                .memory
                .record_recalled(ids, at)
                .await
                .map(|_| ())
                .map_err(MemoryStoreError::storage)
        })
    }

    fn memory_keep_issue_run<'a>(
        &'a self,
        agent: &'a str,
        entry: Option<&'a NewMemory>,
        next_forgotten: Arc<dyn Fn(&[MemoryItem]) -> Vec<String> + Send + Sync>,
    ) -> MemoryBoxFuture<'a, MemoryHostResult<()>> {
        let agent = agent.to_owned();
        let entry = entry.cloned();
        let service = self.0.service.clone();
        Box::pin(async move {
            service
                .tx()
                .once(|tx| {
                    let service = &service;
                    async move {
                        let tx = tx.conn();
                        if let Some(entry) = &entry {
                            service.memory.upsert_issue_memory_in_tx(tx, entry).await?;
                        }
                        let all = service.memory.list_in_tx(tx, &agent).await?;
                        let to_forget = next_forgotten(&all);
                        if !to_forget.is_empty() {
                            service.memory.delete_many_in_tx(tx, &agent, &to_forget).await?;
                        }
                        Ok::<_, crate::service::DbError>(())
                    }
                })
                .await
                .map_err(MemoryStoreError::storage)
        })
    }

    fn issue_id_for_session<'a>(&'a self, session_id: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Option<String>>> {
        Box::pin(async move {
            self.0
                .service
                .issue_for_session(session_id)
                .await
                .map(|opt| opt.map(|i| i.id))
                .map_err(MemoryStoreError::storage)
        })
    }
}

pub fn open_memory(ctx: Arc<Context>, profile: Arc<crate::agent::profile::Profile>) -> Arc<Memory> {
    Memory::open(Arc::new(ServerMemoryHost(ctx)), profile)
}

/// Registers `memory.session_remember` and `memory.issue_episode` on the durable [`crate::context::Outbox`].
pub fn register_memory_outbox(ctx: &Context, memory: &Arc<Memory>) {
    let store = Arc::downgrade(memory);
    ctx.outbox.register(crate::outbox::OUTBOX_SESSION_REMEMBER, move |delivery| {
        let store = store.clone();
        async move {
            let Some(store) = store.upgrade() else {
                return Ok::<(), vibevalley_protocol::ApiError>(());
            };
            if let OutboxEvent::SessionRemember { agent, text, repo } =
                crate::outbox::decode_outbox_event(&delivery).map_err(vibevalley_core::error::internal)?
            {
                store
                    .write(&Note {
                        agent,
                        text,
                        repo: repo.unwrap_or_default(),
                        by: By::Session(String::new()),
                    })
                    .await?;
            }
            Ok(())
        }
    });
    let store = Arc::downgrade(memory);
    ctx.outbox.register(crate::outbox::OUTBOX_ISSUE_EPISODE, move |delivery| {
        let store = store.clone();
        async move {
            let Some(store) = store.upgrade() else {
                return Ok::<(), vibevalley_protocol::ApiError>(());
            };
            if let OutboxEvent::IssueEpisode {
                agent,
                title,
                text,
                repo,
                session,
            } = crate::outbox::decode_outbox_event(&delivery).map_err(vibevalley_core::error::internal)?
            {
                store
                    .record_episode(&agent, title.as_deref(), &text, repo.as_deref(), session.as_deref(), ActorKind::System)
                    .await?;
            }
            Ok(())
        }
    });
}

#[cfg(test)]
#[path = "memory_tests.rs"]
mod tests;
