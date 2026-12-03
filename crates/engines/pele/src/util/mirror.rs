//! Exhaustive declarative mirror-enum conversion macro for `vibevalley-pele` (leaf crate).

macro_rules! mirror_enum {
    (
        $vis:vis const fn $name:ident($src:ty) -> Option<$dst:ty> {
            $($variant:ident),+ $(,)?
        }
        extra {
            $($pat:pat => $expr:expr),+ $(,)?
        }
    ) => {
        $vis const fn $name(value: $src) -> Option<$dst> {
            match value {
                $(<$src>::$variant => Some(<$dst>::$variant),)+
                $($pat => $expr,)+
            }
        }
    };
    (
        $vis:vis const fn $name:ident($src:ty) -> $dst:ty {
            $($variant:ident),+ $(,)?
        }
    ) => {
        $vis const fn $name(value: $src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
            }
        }
    };
    (
        $vis:vis const fn $name:ident($src:ty) -> $dst:ty {
            $($variant:ident),+ $(,)?
        }
        extra {
            $($pat:pat => $expr:expr),+ $(,)?
        }
    ) => {
        $vis const fn $name(value: $src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
                $($pat => $expr,)+
            }
        }
    };
}

pub(crate) use mirror_enum;
