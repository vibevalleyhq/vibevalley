use std::ops::{Deref, DerefMut};

use serde::{Deserialize, Serialize, de::DeserializeOwned};
use vibevalley_kit::db::{FromSqlValue, IntoSqlVal, QbError, SqlNullKind, SqlNullType, SqlRow, SqlVal};

use crate::db::error::{DbError, DbResult};

/// Typed JSON column stored as `TEXT` in SQLite and PostgreSQL.
///
/// Decodes via `serde_json` at the `FromSqlValue` boundary and logs + fails
/// loudly with `QbError::Codec` on invalid JSON instead of silently falling back.
#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(transparent)]
pub(crate) struct DbJson<T>(pub(crate) T);

impl<T> DbJson<T> {
    pub(crate) fn into_inner(self) -> T {
        self.0
    }
}

impl<T> From<T> for DbJson<T> {
    fn from(value: T) -> Self {
        Self(value)
    }
}

impl<T> Deref for DbJson<T> {
    type Target = T;

    fn deref(&self) -> &Self::Target {
        &self.0
    }
}

impl<T> DerefMut for DbJson<T> {
    fn deref_mut(&mut self) -> &mut Self::Target {
        &mut self.0
    }
}

impl<T> SqlNullType for DbJson<T> {
    const NULL_KIND: SqlNullKind = SqlNullKind::Text;
}

impl<T: Serialize> IntoSqlVal<DbJson<T>> for DbJson<T> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        let encoded = serde_json::to_string(&self.0).map_err(|err| {
            tracing::error!(error = %err, type_name = std::any::type_name::<T>(), "failed to serialize DbJson column");
            QbError::Codec(err.to_string())
        })?;
        Ok(SqlVal::Text(encoded))
    }
}

impl<T: Serialize> IntoSqlVal<DbJson<T>> for &DbJson<T> {
    fn into_sql_val(self) -> Result<SqlVal, QbError> {
        let encoded = serde_json::to_string(&self.0).map_err(|err| {
            tracing::error!(error = %err, type_name = std::any::type_name::<T>(), "failed to serialize DbJson column");
            QbError::Codec(err.to_string())
        })?;
        Ok(SqlVal::Text(encoded))
    }
}

impl<T: DeserializeOwned> FromSqlValue for DbJson<T> {
    fn from_sql_col_opt(row: &SqlRow, col: &'static str) -> Result<Option<Self>, QbError> {
        let raw = String::from_sql_col_opt(row, col)?;
        raw.map(|s| {
            serde_json::from_str::<T>(&s).map(DbJson).map_err(|err| {
                tracing::error!(
                    column = col,
                    type_name = std::any::type_name::<T>(),
                    error = %err,
                    "failed to decode JSON database column"
                );
                QbError::Codec(format!("failed to decode JSON column `{col}`: {err}"))
            })
        })
        .transpose()
    }

    fn from_sql_index_opt(row: &SqlRow, index: usize) -> Result<Option<Self>, QbError> {
        let raw = String::from_sql_index_opt(row, index)?;
        raw.map(|s| {
            serde_json::from_str::<T>(&s).map(DbJson).map_err(|err| {
                tracing::error!(
                    column_index = index,
                    type_name = std::any::type_name::<T>(),
                    error = %err,
                    "failed to decode JSON database column"
                );
                QbError::Codec(format!("failed to decode JSON column #{index}: {err}"))
            })
        })
        .transpose()
    }
}

pub(crate) fn db_json<T: Serialize>(value: &T) -> DbResult<String> {
    vibevalley_kit::db::schema::encode_json(value).map_err(|e| DbError::custom(e.0))
}

pub(crate) fn read_db_json<T: DeserializeOwned>(s: String) -> DbResult<T> {
    vibevalley_kit::db::schema::decode_json(&s).map_err(|err| {
        tracing::error!(type_name = std::any::type_name::<T>(), error = %err, "failed to decode JSON database column");
        DbError::custom(err.0)
    })
}
