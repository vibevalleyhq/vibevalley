use std::collections::HashSet;
use std::path::{Path, PathBuf};

use v_db::engine::SqlitePoolConfig;
use v_db::{IntoExec, SqlPool, SqlTx, exec_raw_sql, table};

/// Maximum persisted terminal scrollback bytes per terminal row (512 KiB tail).
const MAX_TERMINAL_SCROLLBACK_BYTES: usize = 512 * 1024;

fn bound_scrollback(raw: &str) -> &str {
    if raw.len() <= MAX_TERMINAL_SCROLLBACK_BYTES {
        return raw;
    }
    let mut start = raw.len() - MAX_TERMINAL_SCROLLBACK_BYTES;
    while start < raw.len() && !raw.is_char_boundary(start) {
        start += 1;
    }
    &raw[start..]
}

use super::schema::{self, layouts, projects, settings, terminals};
use super::types::{Project, ProjectId, Result, SavedTerminal, StoreError, project_from_row};

pub struct Store {
    pool: SqlPool,
}

fn path_text(path: &Path) -> String {
    path.to_string_lossy().into_owned()
}

/// Drops trailing separators and `.` components so the same folder always
/// maps to the same row. Does not touch the filesystem: a project whose
/// folder is gone must still be addressable.
fn normalize(path: &Path) -> PathBuf {
    let cleaned: PathBuf = path.components().collect();
    if cleaned.as_os_str().is_empty() { path.to_path_buf() } else { cleaned }
}

fn display_name(path: &Path) -> String {
    path.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_else(|| path_text(path))
}

async fn require_project<'a>(db: impl IntoExec<'a>, id: ProjectId) -> Result<()> {
    if table(projects::TABLE).where_eq(projects::id, id).exists(db).await? {
        Ok(())
    } else {
        Err(StoreError::NotFound)
    }
}

fn changed(rows: u64) -> Result<()> {
    if rows == 0 { Err(StoreError::NotFound) } else { Ok(()) }
}

impl Store {
    /// Opens (creating and migrating as needed) the database at `path`.
    pub async fn open(path: &Path) -> Result<Store> {
        let pool = SqlPool::open_sqlite_file(path).await.map_err(|e| StoreError::Io(e.to_string()))?;
        schema::migrate(&pool).await?;
        Ok(Self { pool })
    }

    pub async fn open_in_memory() -> Result<Store> {
        let pool = SqlPool::open_sqlite(&SqlitePoolConfig::in_memory())
            .await
            .map_err(|e| StoreError::Io(e.to_string()))?;
        schema::migrate(&pool).await?;
        Ok(Self { pool })
    }

    /// Gracefully optimizes query planner statistics and closes the underlying database pool.
    pub async fn close(self) -> Result<()> {
        let _ = exec_raw_sql(&self.pool, "PRAGMA optimize;").await;
        self.pool.close().await;
        Ok(())
    }

    /// `~/<home_dir_name>/shell/state.db`.
    pub fn default_path_for(home_dir_name: &str) -> PathBuf {
        let home = std::env::var_os("HOME").map(PathBuf::from).unwrap_or_else(|| PathBuf::from("."));
        home.join(home_dir_name).join("shell").join("state.db")
    }

    /// `~/.vibevalley/shell/state.db`.
    pub fn default_path() -> PathBuf {
        Self::default_path_for(".vibevalley")
    }

    /// The schema version this build migrates databases to.
    pub fn schema_version() -> i64 {
        schema::SCHEMA_VERSION
    }

    #[cfg(test)]
    pub(super) async fn run<T>(&self, f: impl AsyncFnOnce(&SqlPool) -> Result<T>) -> Result<T> {
        f(&self.pool).await
    }

    pub async fn projects(&self) -> Result<Vec<Project>> {
        let rows = table(projects::TABLE)
            .order_asc(projects::position)
            .order_asc(projects::id)
            .get(&self.pool)
            .await?;
        Ok(rows.into_iter().map(project_from_row).collect())
    }

    pub async fn project(&self, id: ProjectId) -> Result<Project> {
        let row = table(projects::TABLE).where_eq(projects::id, id).first_or_not_found(&self.pool).await?;
        Ok(project_from_row(row))
    }

    /// Adds the folder as a project, or returns the existing one.
    pub async fn add_project(&self, path: &Path) -> Result<Project> {
        let path = normalize(path);
        let mut tx = SqlTx::begin_write(&self.pool).await?;
        let text = path_text(&path);
        let existing = table(projects::TABLE).where_eq(projects::path, &text).first(&mut tx).await?;
        let project = match existing {
            Some(row) => project_from_row(row),
            None => {
                let max_pos = table(projects::TABLE).max(projects::position, &mut tx).await?;
                let inserted = table(projects::TABLE)
                    .insert(|r| {
                        r.set(projects::path, &text)
                            .set(projects::name, display_name(&path))
                            .set(projects::position, max_pos.map_or(0, |m| m + 1))
                            .set(projects::last_opened_ms, crate::util::now_ms())
                    })
                    .returning_one(&mut tx)
                    .await?;
                project_from_row(inserted)
            }
        };
        tx.commit().await?;
        Ok(project)
    }

    /// Removes saved layout and terminals even for a database without cascading keys.
    pub async fn remove_project(&self, id: ProjectId) -> Result<()> {
        let mut tx = SqlTx::begin_write(&self.pool).await?;
        table(layouts::TABLE).where_eq(layouts::project_id, id).delete(&mut tx).await?;
        table(terminals::TABLE).where_eq(terminals::project_id, id).delete(&mut tx).await?;
        let removed = table(projects::TABLE).where_eq(projects::id, id).delete(&mut tx).await?;
        changed(removed)?;
        tx.commit().await?;
        Ok(())
    }

    pub async fn rename_project(&self, id: ProjectId, name: &str) -> Result<()> {
        let rows = table(projects::TABLE)
            .where_eq(projects::id, id)
            .update(|u| u.set(projects::name, name))
            .exec(&self.pool)
            .await?;
        changed(rows)
    }

    /// Fails with `Db` when another project already lives at `path`.
    pub async fn relocate_project(&self, id: ProjectId, path: &Path) -> Result<()> {
        let path = path_text(&normalize(path));
        let rows = table(projects::TABLE)
            .where_eq(projects::id, id)
            .update(|u| u.set(projects::path, path))
            .exec(&self.pool)
            .await?;
        changed(rows)
    }

    /// Listed projects take positions in the given order; all others keep their relative order.
    pub async fn reorder_projects(&self, ids_in_order: &[ProjectId]) -> Result<()> {
        let mut tx = SqlTx::begin_write(&self.pool).await?;
        let current = table(projects::TABLE)
            .order_asc(projects::position)
            .order_asc(projects::id)
            .pluck(projects::id, &mut tx)
            .await?;
        let mut remaining: HashSet<_> = current.iter().copied().collect();
        for (position, id) in ids_in_order.iter().chain(&current).filter(|id| remaining.remove(*id)).enumerate() {
            table(projects::TABLE)
                .where_eq(projects::id, *id)
                .update(|u| u.set(projects::position, position as i64))
                .exec(&mut tx)
                .await?;
        }
        tx.commit().await?;
        Ok(())
    }

    pub async fn touch_project(&self, id: ProjectId) -> Result<()> {
        let rows = table(projects::TABLE)
            .where_eq(projects::id, id)
            .update(|u| u.set(projects::last_opened_ms, crate::util::now_ms()))
            .exec(&self.pool)
            .await?;
        changed(rows)
    }

    pub async fn layout(&self, id: ProjectId) -> Result<Option<serde_json::Value>> {
        let raw = table(layouts::TABLE).where_eq(layouts::project_id, id).value(layouts::json, &self.pool).await?;
        Ok(raw.map(|s| serde_json::from_str(&s)).transpose()?)
    }

    pub async fn set_layout(&self, id: ProjectId, layout: &serde_json::Value) -> Result<()> {
        let json = serde_json::to_string(layout)?;
        let mut tx = SqlTx::begin_write(&self.pool).await?;
        require_project(&mut tx, id).await?;
        table(layouts::TABLE)
            .upsert(
                &[layouts::project_id.name()],
                |r| r.set(layouts::project_id, id).set(layouts::json, &json),
                |u| u.update_col(layouts::json),
            )
            .exec(&mut tx)
            .await?;
        tx.commit().await?;
        Ok(())
    }

    /// In the order they were saved.
    pub async fn terminals(&self, project_id: ProjectId) -> Result<Vec<SavedTerminal>> {
        let rows = table(terminals::TABLE)
            .where_eq(terminals::project_id, project_id)
            .order_asc(terminals::ord)
            .get(&self.pool)
            .await?;
        Ok(rows
            .into_iter()
            .map(|r| SavedTerminal {
                id: r.id,
                project_id: r.project_id,
                cwd: r.cwd.into(),
                title: r.title,
                scrollback: r.scrollback,
            })
            .collect())
    }

    /// Replaces the set atomically. A restored row belongs to the requested project.
    pub async fn set_terminals(&self, id: ProjectId, terms: &[SavedTerminal]) -> Result<()> {
        let mut tx = SqlTx::begin_write(&self.pool).await?;
        require_project(&mut tx, id).await?;
        table(terminals::TABLE).where_eq(terminals::project_id, id).delete(&mut tx).await?;
        if !terms.is_empty() {
            let indexed: Vec<(i64, &SavedTerminal)> = terms.iter().enumerate().map(|(ord, t)| (ord as i64, t)).collect();
            table(terminals::TABLE)
                .insert_all(
                    &indexed,
                    |r, (ord, term)| {
                        r.set(terminals::project_id, id)
                            .set(terminals::id, &term.id)
                            .set(terminals::ord, *ord)
                            .set(terminals::cwd, path_text(&term.cwd))
                            .set(terminals::title, &term.title)
                            .set(terminals::scrollback, bound_scrollback(&term.scrollback))
                    },
                    &mut tx,
                )
                .await?;
        }
        tx.commit().await?;
        Ok(())
    }

    pub async fn setting(&self, key: &str) -> Result<Option<serde_json::Value>> {
        let raw = table(settings::TABLE).where_eq(settings::key, key).value(settings::value, &self.pool).await?;
        Ok(raw.map(|s| serde_json::from_str(&s)).transpose()?)
    }

    /// Setting a key to JSON `null` removes it.
    pub async fn set_setting(&self, key: &str, value: &serde_json::Value) -> Result<()> {
        if value.is_null() {
            table(settings::TABLE).where_eq(settings::key, key).delete(&self.pool).await?;
        } else {
            let encoded = serde_json::to_string(value)?;
            table(settings::TABLE)
                .upsert(
                    &[settings::key.name()],
                    |r| r.set(settings::key, key).set(settings::value, &encoded),
                    |u| u.update_col(settings::value),
                )
                .exec(&self.pool)
                .await?;
        }
        Ok(())
    }
}
