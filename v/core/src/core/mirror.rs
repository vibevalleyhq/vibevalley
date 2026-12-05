//! Declarative generation of exhaustive 1-to-1 mirror enum conversions.
//!
//! When two enums live in separate crates and cannot be unified into a single
//! shared type (for example a CLI `clap::ValueEnum` mirroring a wire enum, or
//! an engine-specific enum mirroring a protocol enum), use [`crate::mirror_enum!`]
//! instead of writing repetitive `A::X => B::X` match arms by hand.

/// Generates exhaustive 1-to-1 enum conversions without hand-written mirror arms.
///
/// Supported forms:
/// - One-way `From`:
///   `mirror_enum!(impl From<Src> for Dst { A, B, C });`
/// - One-way `From` with extra non-mirror arms:
///   `mirror_enum!(impl From<Src> for Dst { A, B } extra { Src::C => Dst::B });`
/// - Bidirectional `From`:
///   `mirror_enum!(impl From<Left> <-> Right { A, B, C });`
/// - One-way function (orphan-rule-safe for two foreign types):
///   `mirror_enum!(pub(super) fn to_dst(Src) -> Dst { A, B } extra { Src::C => Dst::B });`
/// - Bidirectional functions (orphan-rule-safe for two foreign types):
///   `mirror_enum!(fn to_b(A) -> B, fn to_a(B) -> A { X, Y, Z });`
#[macro_export]
macro_rules! mirror_enum {
    (
        impl From<$src:ty> for $dst:ty {
            $($variant:ident),+ $(,)?
        }
    ) => {
        impl ::core::convert::From<$src> for $dst {
            fn from(value: $src) -> Self {
                match value {
                    $(<$src>::$variant => <$dst>::$variant,)+
                }
            }
        }
    };
    (
        impl From<$src:ty> for $dst:ty {
            $($variant:ident),+ $(,)?
        }
        extra {
            $($pat:pat => $expr:expr),+ $(,)?
        }
    ) => {
        impl ::core::convert::From<$src> for $dst {
            fn from(value: $src) -> Self {
                match value {
                    $(<$src>::$variant => <$dst>::$variant,)+
                    $($pat => $expr,)+
                }
            }
        }
    };
    (
        impl From<$left:ty> <-> $right:ty {
            $($variant:ident),+ $(,)?
        }
    ) => {
        $crate::mirror_enum!(impl From<$left> for $right { $($variant),+ });
        $crate::mirror_enum!(impl From<$right> for $left { $($variant),+ });
    };
    (
        $vis:vis fn $name:ident($src:ty) -> Option<$dst:ty> {
            $($variant:ident),+ $(,)?
        }
        extra {
            $($pat:pat => $expr:expr),+ $(,)?
        }
    ) => {
        $vis fn $name(value: $src) -> Option<$dst> {
            match value {
                $(<$src>::$variant => Some(<$dst>::$variant),)+
                $($pat => $expr,)+
            }
        }
    };
    (
        $vis:vis fn $name:ident($src:ty) -> $dst:ty {
            $($variant:ident),+ $(,)?
        }
    ) => {
        $vis fn $name(value: $src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
            }
        }
    };
    (
        $vis:vis fn $name:ident(&$src:ty) -> $dst:ty {
            $($variant:ident),+ $(,)?
        }
        extra {
            $($pat:pat => $expr:expr),+ $(,)?
        }
    ) => {
        $vis fn $name(value: &$src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
                $($pat => $expr,)+
            }
        }
    };
    (
        $vis:vis fn $name:ident($src:ty) -> $dst:ty {
            $($variant:ident),+ $(,)?
        }
        extra {
            $($pat:pat => $expr:expr),+ $(,)?
        }
    ) => {
        $vis fn $name(value: $src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
                $($pat => $expr,)+
            }
        }
    };
    (
        $vis_ab:vis fn $to_b:ident($a:ty) -> $b:ty,
        $vis_ba:vis fn $to_a:ident($b2:ty) -> $a2:ty {
            $($variant:ident),+ $(,)?
        }
    ) => {
        $crate::mirror_enum!($vis_ab fn $to_b($a) -> $b { $($variant),+ });
        $crate::mirror_enum!($vis_ba fn $to_a($b2) -> $a2 { $($variant),+ });
    };
}

#[cfg(test)]
mod tests {
    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    enum Left {
        Alpha,
        Beta,
    }

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    enum Right {
        Alpha,
        Beta,
    }

    #[derive(Debug, Clone, Copy, PartialEq, Eq)]
    enum Extended {
        Alpha,
        Beta,
        Gamma,
    }

    mirror_enum!(impl From<Left> <-> Right { Alpha, Beta });
    mirror_enum!(fn ext_to_left(Extended) -> Left { Alpha, Beta } extra { Extended::Gamma => Left::Beta });
    mirror_enum!(fn left_to_right(Left) -> Right, fn right_to_left(Right) -> Left { Alpha, Beta });

    #[test]
    fn mirror_enum_conversions_roundtrip() {
        assert_eq!(Right::from(Left::Alpha), Right::Alpha);
        assert_eq!(Left::from(Right::Beta), Left::Beta);
        assert_eq!(ext_to_left(Extended::Alpha), Left::Alpha);
        assert_eq!(ext_to_left(Extended::Beta), Left::Beta);
        assert_eq!(ext_to_left(Extended::Gamma), Left::Beta);
        assert_eq!(left_to_right(Left::Beta), Right::Beta);
        assert_eq!(right_to_left(Right::Alpha), Left::Alpha);
    }
}
