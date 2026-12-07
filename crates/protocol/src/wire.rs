//! Hand-written pieces the generated types use: JavaScript numbers, literal
//! `true`/`false` tags, and the endpoint and subscription descriptions.

use serde::de::DeserializeOwned;
use serde::{Deserialize, Deserializer, Serialize, Serializer};

/// A JavaScript number: written as an integer when it is one (`1200`, not
/// `1200.0`), as `JSON.stringify` does.
#[derive(Debug, Clone, Copy, PartialEq, PartialOrd, Default)]
pub struct JsNumber(pub f64);

impl JsNumber {
    pub fn get(self) -> f64 {
        self.0
    }
}

impl Serialize for JsNumber {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        let v = self.0;
        if v.fract() == 0.0 && v.abs() < 9_007_199_254_740_992.0 {
            s.serialize_i64(v as i64)
        } else {
            s.serialize_f64(v)
        }
    }
}

impl<'de> Deserialize<'de> for JsNumber {
    fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
        f64::deserialize(d).map(JsNumber)
    }
}

#[cfg(feature = "ts-gen")]
impl ts_rs::TS for JsNumber {
    type WithoutGenerics = Self;
    type OptionInnerType = Self;

    fn name(_: &ts_rs::Config) -> String {
        "number".to_owned()
    }

    fn inline(cfg: &ts_rs::Config) -> String {
        Self::name(cfg)
    }
}

impl From<f64> for JsNumber {
    fn from(v: f64) -> Self {
        JsNumber(v)
    }
}

impl From<i64> for JsNumber {
    fn from(v: i64) -> Self {
        JsNumber(v as f64)
    }
}

#[cfg(feature = "schema")]
impl schemars::JsonSchema for JsNumber {
    fn schema_name() -> std::borrow::Cow<'static, str> {
        f64::schema_name()
    }

    fn json_schema(generator: &mut schemars::SchemaGenerator) -> schemars::Schema {
        f64::json_schema(generator)
    }
}

impl From<u32> for JsNumber {
    fn from(v: u32) -> Self {
        JsNumber(v.into())
    }
}

macro_rules! literal_bool {
    ($name:ident, $value:literal) => {
        #[doc = concat!("The literal `", stringify!($value), "`: a tag that only takes that value.")]
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default)]
        pub struct $name;

        impl Serialize for $name {
            fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
                s.serialize_bool($value)
            }
        }

        impl<'de> Deserialize<'de> for $name {
            fn deserialize<D: Deserializer<'de>>(d: D) -> Result<Self, D::Error> {
                if bool::deserialize(d)? == $value {
                    Ok($name)
                } else {
                    Err(serde::de::Error::custom(concat!("expected ", stringify!($value))))
                }
            }
        }

        #[cfg(feature = "ts-gen")]
        impl ts_rs::TS for $name {
            type WithoutGenerics = Self;
            type OptionInnerType = Self;

            fn name(_: &ts_rs::Config) -> String {
                stringify!($value).to_owned()
            }

            fn inline(cfg: &ts_rs::Config) -> String {
                Self::name(cfg)
            }
        }
    };
}

literal_bool!(LitTrue, true);
literal_bool!(LitFalse, false);

crate::wire_enum! {
    /// Who may call an endpoint.
    pub enum Caller {
        User => "user",
        Remote => "remote",
        Orchestrator => "orchestrator",
        Session => "session",
    }
}

/// One row of the endpoint table (`Endpoint` in `endpoint.ts`), with its
/// input and result named by their Rust types.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Endpoint {
    pub op: &'static str,
    /// What it does, for the generated `Handlers` and client; empty when the op's name says it.
    pub doc: &'static str,
    /// The `packages/protocol/src/<module>` it is declared in.
    pub module: &'static str,
    /// The input's fields that say what it is about.
    pub about: &'static [&'static str],
    pub can: &'static [Caller],
    /// The op that previews this one, for those that cannot be taken back.
    pub dry_run: Option<&'static str>,
    pub input: Option<&'static str>,
    pub result: Option<&'static str>,
}

/// An endpoint as a type. `Input` is `()` when it takes nothing, `Result`
/// is `()` when it answers with the void envelope.
pub trait Op {
    const NAME: &'static str;
    type Input: DeserializeOwned + Serialize;
    type Result: DeserializeOwned + Serialize;
}

/// One row of the subscription table (`SUBSCRIPTIONS`), naming its payload,
/// event, and callers allowed to subscribe.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct SubscriptionSpec {
    pub name: &'static str,
    /// What it sends, for the generated `subscriptions` table.
    pub doc: &'static str,
    pub module: &'static str,
    pub can: &'static [Caller],
    pub payload: &'static str,
    pub event: &'static str,
}

/// One of `api.ts`'s subscriptions as a type.
pub trait Subscription {
    const NAME: &'static str;
    const CAN: &'static [Caller];
    type Payload: DeserializeOwned + Serialize;
    type Event: DeserializeOwned + Serialize;
}

/// The endpoint named `op`.
pub fn endpoint(op: &str) -> Option<&'static Endpoint> {
    crate::contract::ENDPOINTS.iter().chain(crate::NATIVE_ENDPOINTS).find(|e| e.op == op)
}

/// The subscription named `name`.
pub fn subscription(name: &str) -> Option<&'static SubscriptionSpec> {
    crate::contract::SUBSCRIPTIONS.iter().find(|s| s.name == name)
}

macro_rules! wire_type_name {
    () => {
        None
    };
    ($($t:tt)+) => {
        Some(stringify!($($t)+))
    };
}
pub(crate) use wire_type_name;

macro_rules! wire_type_or_unit {
    () => {
        ()
    };
    ($($t:tt)+) => {
        $($t)+
    };
}
pub(crate) use wire_type_or_unit;

macro_rules! endpoint_fields {
    (@build $op:expr, $doc:expr, $module:expr, $about:expr, $can:expr, $dry_run:expr, $in:expr, $out:expr) => {
        $crate::wire::Endpoint {
            op: $op,
            doc: $doc,
            module: $module,
            about: $about,
            can: $can,
            dry_run: $dry_run,
            input: $in,
            result: $out,
        }
    };
    (@parse $op:expr, $doc:expr, $module:expr, $about:expr, $can:expr, $dry_run:expr, $in:expr, $out:expr; module: $m:expr $(, $($rest:tt)*)?) => {
        $crate::wire::endpoint_fields!(@parse $op, $doc, $m, $about, $can, $dry_run, $in, $out; $($($rest)*)?)
    };
    (@parse $op:expr, $doc:expr, $module:expr, $about:expr, $can:expr, $dry_run:expr, $in:expr, $out:expr; about: [$($a:expr),* $(,)?] $(, $($rest:tt)*)?) => {
        $crate::wire::endpoint_fields!(@parse $op, $doc, $module, &[$($a),*], $can, $dry_run, $in, $out; $($($rest)*)?)
    };
    (@parse $op:expr, $doc:expr, $module:expr, $about:expr, $can:expr, $dry_run:expr, $in:expr, $out:expr; can: [$($c:ident),* $(,)?] $(, $($rest:tt)*)?) => {
        $crate::wire::endpoint_fields!(@parse $op, $doc, $module, $about, &[$($crate::wire::Caller::$c),*], $dry_run, $in, $out; $($($rest)*)?)
    };
    (@parse $op:expr, $doc:expr, $module:expr, $about:expr, $can:expr, $dry_run:expr, $in:expr, $out:expr; dry_run: $d:expr $(, $($rest:tt)*)?) => {
        $crate::wire::endpoint_fields!(@parse $op, $doc, $module, $about, $can, Some($d), $in, $out; $($($rest)*)?)
    };
    (@parse $op:expr, $doc:expr, $module:expr, $about:expr, $can:expr, $dry_run:expr, $in:expr, $out:expr;) => {
        $crate::wire::endpoint_fields!(@build $op, $doc, $module, $about, $can, $dry_run, $in, $out)
    };
}
pub(crate) use endpoint_fields;

macro_rules! define_endpoint_table_and_ops {
    (
        $table_vis:vis const $table:ident,
        $ops_mod:ident,
        [$($scope:tt)+],
        default_module: $default_module:literal,
        $(
            $(#[doc = $doc:literal])*
            $variant:ident $op:literal ($($in:tt)*) -> ($($out:tt)*) { $($fields:tt)* }
        ),* $(,)?
    ) => {
        $table_vis const $table: &[$crate::wire::Endpoint] = &[
            $(
                $crate::wire::endpoint_fields!(
                    @parse
                    $op,
                    concat!("" $(, $doc)*),
                    $default_module,
                    &[],
                    &[],
                    None,
                    $crate::wire::wire_type_name!($($in)*),
                    $crate::wire::wire_type_name!($($out)*);
                    $($fields)*
                ),
            )*
        ];

        pub mod $ops_mod {
            $(
                $(#[doc = $doc])*
                pub struct $variant;
            )*
        }

        const _: () = {
            use $($scope)+::*;
            $(
                impl $crate::wire::Op for $ops_mod::$variant {
                    const NAME: &'static str = $op;
                    type Input = $crate::wire::wire_type_or_unit!($($in)*);
                    type Result = $crate::wire::wire_type_or_unit!($($out)*);
                }
            )*
        };
    };
}
pub(crate) use define_endpoint_table_and_ops;

macro_rules! define_endpoint_module {
    (default_module: $default_module:literal, $($rest:tt)*) => {
        $crate::wire::define_endpoint_table_and_ops! {
            pub(super) const ENDPOINTS,
            ops,
            [crate::contract],
            default_module: $default_module,
            $($rest)*
        }
    };
}
pub(crate) use define_endpoint_module;

macro_rules! define_endpoint_id_enum {
    (
        $enum_name:ident,
        [$table:path],
        [$ops_mod:path],
        $enum_doc:literal,
        $(
            $(#[doc = $doc:literal])*
            $variant:ident $op:literal ($($in:tt)*) -> ($($out:tt)*) { $($fields:tt)* }
        ),* $(,)?
    ) => {
        #[doc = $enum_doc]
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
        #[repr(usize)]
        pub enum $enum_name {
            $(
                $(#[doc = $doc])*
                $variant,
            )*
        }

        impl $enum_name {
            /// Every endpoint id in the exact order of its endpoint table.
            pub const ALL: &'static [$enum_name] = &[$($enum_name::$variant,)*];

            /// Maps an endpoint op string (e.g. `"issue.create"`) to its id.
            pub fn from_op(op: &str) -> Option<$enum_name> {
                match op {
                    $($op => Some($enum_name::$variant),)*
                    _ => None,
                }
            }

            /// Returns the wire op string for this endpoint.
            pub const fn as_op(self) -> &'static str {
                match self {
                    $($enum_name::$variant => $op,)*
                }
            }

            /// Returns the static [`Endpoint`] metadata for this endpoint.
            pub const fn spec(self) -> &'static $crate::wire::Endpoint {
                &$table[self as usize]
            }

            /// Decodes `data` as this endpoint's result type: what a relay of another process's answers (the desktop's
            /// remote mode) checks before the trusted bridge hands it on. A void answer has no data.
            pub fn check_result(self, data: Option<&serde_json::Value>) -> Result<(), $crate::relay::RelayDecodeError> {
                use $ops_mod as __ops_mod;
                let data = data.cloned().unwrap_or(serde_json::Value::Null);
                match self {
                    $($enum_name::$variant => serde_json::from_value::<<__ops_mod::$variant as $crate::wire::Op>::Result>(data)
                        .map(drop)
                        .map_err(|source| $crate::relay::RelayDecodeError::InvalidPayload {
                            what: ($op).to_string(),
                            source,
                        }),)*
                }
            }

            #[cfg(test)]
            pub(crate) fn assert_all_specs_match_ops() {
                use $ops_mod as __ops_mod;
                $(
                    $crate::wire::assert_spec_matches_op::<__ops_mod::$variant>($enum_name::$variant.spec());
                )*
            }
        }
    };
}
pub(crate) use define_endpoint_id_enum;

#[cfg(test)]
pub(crate) fn assert_spec_matches_op<O: Op>(spec: &Endpoint) {
    assert_eq!(spec.op, O::NAME, "op mismatch for {}", O::NAME);
    assert_type_match(spec.input, std::any::type_name::<O::Input>(), O::NAME, "input");
    assert_type_match(spec.result, std::any::type_name::<O::Result>(), O::NAME, "result");
}

#[cfg(test)]
fn assert_type_match(spec_ty: Option<&str>, rust_ty: &str, op: &str, role: &str) {
    let expected = short_type_name(rust_ty);
    match spec_ty {
        None => assert_eq!(expected, "()", "{op}.{role}: spec is None but Op type is {rust_ty}"),
        Some(s) => {
            let actual: String = s.chars().filter(|c| !c.is_whitespace()).collect();
            // `LibraryItems` is a type alias for `Vec<LibraryItem>`, so `type_name` expands it.
            let actual = if actual == "LibraryItems" { "Vec<LibraryItem>" } else { actual.as_str() };
            assert_eq!(actual, expected, "{op}.{role}: spec is {s:?} but Op type is {rust_ty}");
        }
    }
}

#[cfg(test)]
fn short_type_name(full: &str) -> String {
    let mut out = String::with_capacity(full.len());
    let mut token = String::new();
    for ch in full.chars() {
        if ch.is_ascii_whitespace() {
            continue;
        }
        if matches!(ch, '<' | '>' | ',' | '(' | ')') {
            if !token.is_empty() {
                out.push_str(token.rsplit("::").next().unwrap_or(&token));
                token.clear();
            }
            out.push(ch);
        } else {
            token.push(ch);
        }
    }
    if !token.is_empty() {
        out.push_str(token.rsplit("::").next().unwrap_or(&token));
    }
    out
}

/// Error returned when parsing a wire string into a [`WireEnum`] fails.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WireEnumParseError {
    pub ty: &'static str,
    pub value: String,
}

impl std::fmt::Display for WireEnumParseError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "invalid {} value: {:?}", self.ty, self.value)
    }
}

impl std::error::Error for WireEnumParseError {}

/// Single-source trait implemented by unit wire enums declared via [`crate::wire_enum!`].
pub trait WireEnum: Copy + Eq + std::fmt::Debug + Serialize + DeserializeOwned + std::str::FromStr<Err = WireEnumParseError> + 'static {
    const ALL_SLICE: &'static [Self];
    const I18N_PREFIX: Option<&'static str> = None;

    fn wire_str(self) -> &'static str;
    fn from_wire_str(s: &str) -> Option<Self>;
    fn i18n_key_opt(self) -> Option<&'static str> {
        None
    }
}

/// Declares a single-source unit wire enum with `serde(rename)`, `ALL`, `COUNT`,
/// `as_str`, `from_wire`, `Display`, `FromStr`, optional compile-time `i18n_key`,
/// and `WireEnum` implementation all generated from one variant list.
#[macro_export]
macro_rules! wire_enum {
    (
        $(#[$meta:meta])*
        $vis:vis enum $name:ident {
            $(
                $(#[$vmeta:meta])*
                $variant:ident => $wire:literal
            ),+ $(,)?
        }
    ) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, serde::Serialize, serde::Deserialize)]
        #[cfg_attr(feature = "ts-gen", derive(ts_rs::TS))]
        $vis enum $name {
            $(
                $(#[$vmeta])*
                #[serde(rename = $wire)]
                $variant,
            )+
        }

        impl $name {
            pub const COUNT: usize = <[()]>::len(&[$({ let _ = stringify!($variant); }),+]);
            pub const ALL: [$name; Self::COUNT] = [$($name::$variant),+];

            /// The string on the wire.
            pub const fn as_str(self) -> &'static str {
                match self {
                    $($name::$variant => $wire,)+
                }
            }

            /// Parses a wire string into this enum.
            pub fn from_wire(s: &str) -> Option<Self> {
                match s {
                    $($wire => Some($name::$variant),)+
                    _ => None,
                }
            }
        }

        impl std::fmt::Display for $name {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str(self.as_str())
            }
        }

        impl std::str::FromStr for $name {
            type Err = $crate::wire::WireEnumParseError;

            fn from_str(s: &str) -> Result<Self, Self::Err> {
                Self::from_wire(s).ok_or_else(|| $crate::wire::WireEnumParseError {
                    ty: stringify!($name),
                    value: s.to_owned(),
                })
            }
        }

        impl $crate::wire::WireEnum for $name {
            const ALL_SLICE: &'static [Self] = &Self::ALL;

            fn wire_str(self) -> &'static str {
                self.as_str()
            }

            fn from_wire_str(s: &str) -> Option<Self> {
                Self::from_wire(s)
            }
        }
    };
    (
        $(#[$meta:meta])*
        $vis:vis enum $name:ident (i18n_prefix = $prefix:literal) {
            $(
                $(#[$vmeta:meta])*
                $variant:ident => $wire:literal
            ),+ $(,)?
        }
    ) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord, serde::Serialize, serde::Deserialize)]
        #[cfg_attr(feature = "ts-gen", derive(ts_rs::TS))]
        $vis enum $name {
            $(
                $(#[$vmeta])*
                #[serde(rename = $wire)]
                $variant,
            )+
        }

        impl $name {
            pub const COUNT: usize = <[()]>::len(&[$({ let _ = stringify!($variant); }),+]);
            pub const ALL: [$name; Self::COUNT] = [$($name::$variant),+];

            /// The string on the wire.
            pub const fn as_str(self) -> &'static str {
                match self {
                    $($name::$variant => $wire,)+
                }
            }

            /// Compile-time i18n catalog key for this variant.
            pub const fn i18n_key(self) -> &'static str {
                match self {
                    $($name::$variant => concat!($prefix, $wire),)+
                }
            }

            /// Parses a wire string into this enum.
            pub fn from_wire(s: &str) -> Option<Self> {
                match s {
                    $($wire => Some($name::$variant),)+
                    _ => None,
                }
            }
        }

        impl std::fmt::Display for $name {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str(self.as_str())
            }
        }

        impl std::str::FromStr for $name {
            type Err = $crate::wire::WireEnumParseError;

            fn from_str(s: &str) -> Result<Self, Self::Err> {
                Self::from_wire(s).ok_or_else(|| $crate::wire::WireEnumParseError {
                    ty: stringify!($name),
                    value: s.to_owned(),
                })
            }
        }

        impl $crate::wire::WireEnum for $name {
            const ALL_SLICE: &'static [Self] = &Self::ALL;
            const I18N_PREFIX: Option<&'static str> = Some($prefix);

            fn wire_str(self) -> &'static str {
                self.as_str()
            }

            fn from_wire_str(s: &str) -> Option<Self> {
                Self::from_wire(s)
            }

            fn i18n_key_opt(self) -> Option<&'static str> {
                Some(self.i18n_key())
            }
        }
    };
}

/// Declares camelCase wire DTO structs and enums with `skip_serializing_none`,
/// `Debug`, `Clone`, `PartialEq`, `Serialize`, `Deserialize`, and `ts-gen` `TS`
/// + `optional_fields` derives in one place.
#[macro_export]
macro_rules! wire_types {
    () => {};
    (
        $(#[$meta:meta])*
        $vis:vis struct $name:ident {
            $($body:tt)*
        }
        $($rest:tt)*
    ) => {
        #[serde_with::skip_serializing_none]
        #[derive(Debug, Clone, PartialEq, serde::Serialize, serde::Deserialize)]
        #[cfg_attr(feature = "ts-gen", derive(ts_rs::TS))]
        #[cfg_attr(feature = "ts-gen", ts(optional_fields))]
        #[serde(rename_all = "camelCase")]
        $(#[$meta])*
        $vis struct $name {
            $($body)*
        }
        $crate::wire_types! { $($rest)* }
    };
    (
        $(#[$meta:meta])*
        $vis:vis enum $name:ident {
            $($body:tt)*
        }
        $($rest:tt)*
    ) => {
        #[serde_with::skip_serializing_none]
        #[derive(Debug, Clone, PartialEq, serde::Serialize, serde::Deserialize)]
        #[cfg_attr(feature = "ts-gen", derive(ts_rs::TS))]
        #[cfg_attr(feature = "ts-gen", ts(optional_fields))]
        $(#[$meta])*
        $vis enum $name {
            $($body)*
        }
        $crate::wire_types! { $($rest)* }
    };
}

macro_rules! wire_mirror_from {
    ($src:ty => $dst:ty { $($variant:ident),+ $(,)? }) => {
        impl From<$src> for $dst {
            fn from(value: $src) -> Self {
                match value {
                    $(<$src>::$variant => <$dst>::$variant,)+
                }
            }
        }
    };
}
pub(crate) use wire_mirror_from;
