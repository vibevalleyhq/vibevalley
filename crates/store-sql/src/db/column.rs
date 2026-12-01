use std::ops::{Deref, DerefMut};

use sea_orm::sea_query::{ArrayType, ColumnType, Nullable, StringLen, ValueType, ValueTypeErr};
use sea_orm::{ColIdx, DbErr, QueryResult, TryGetError, TryGetable, Value};
use serde::{Deserialize, Serialize, de::DeserializeOwned};

use crate::db::error::{DbError, DbResult};

/// Typed JSON column stored as `TEXT` in SQLite and PostgreSQL.
///
/// Decodes via `serde_json` at the SeaORM `TryGetable` boundary and logs + fails
/// loudly on invalid JSON instead of silently falling back to a default value.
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

impl<T: Serialize> From<DbJson<T>> for Value {
    fn from(value: DbJson<T>) -> Self {
        let encoded = serde_json::to_string(&value.0).unwrap_or_else(|err| {
            tracing::error!(error = %err, type_name = std::any::type_name::<T>(), "failed to serialize DbJson column");
            String::new()
        });
        Value::String(Some(encoded))
    }
}

impl<T: DeserializeOwned> TryGetable for DbJson<T> {
    fn try_get_by<I: ColIdx>(res: &QueryResult, idx: I) -> Result<Self, TryGetError> {
        let raw = String::try_get_by(res, idx)?;
        serde_json::from_str::<T>(&raw).map(DbJson).map_err(|err| {
            tracing::error!(
                column = ?idx,
                type_name = std::any::type_name::<T>(),
                error = %err,
                "failed to decode JSON database column"
            );
            TryGetError::DbErr(DbErr::Json(format!("failed to decode JSON column {idx:?}: {err}")))
        })
    }
}

impl<T: Serialize + DeserializeOwned> ValueType for DbJson<T> {
    fn try_from(v: Value) -> Result<Self, ValueTypeErr> {
        match v {
            Value::String(Some(raw)) => serde_json::from_str::<T>(&raw).map(DbJson).map_err(|err| {
                tracing::error!(
                    type_name = std::any::type_name::<T>(),
                    error = %err,
                    "failed to decode DbJson from Value"
                );
                ValueTypeErr
            }),
            _ => Err(ValueTypeErr),
        }
    }

    fn type_name() -> String {
        std::any::type_name::<T>().to_owned()
    }

    fn array_type() -> ArrayType {
        ArrayType::String
    }

    fn column_type() -> ColumnType {
        ColumnType::String(StringLen::None)
    }
}

impl<T> Nullable for DbJson<T> {
    fn null() -> Value {
        Value::String(None)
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
