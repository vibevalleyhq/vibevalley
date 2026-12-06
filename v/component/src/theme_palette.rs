// Generated from design/tokens.json by scripts/gen/tokens.ts — do not edit by hand.

use nsh_core::prelude::{rgb, rgba};

use crate::theme::UiPalette;

impl UiPalette {
    pub const LIGHT: Self = Self {
        page: rgb(0xfcfcfb).to_hsla(),
        side: rgb(0xf6f5f3).to_hsla(),
        ink: rgb(0x1c1917).to_hsla(),
        muted: rgb(0x5e5852).to_hsla(),
        faint: rgb(0x716a64).to_hsla(),
        line: rgba(0x1c19_1714).to_hsla(),
        hover: rgba(0x1c19_170a).to_hsla(),
        selected: rgba(0x1c19_1711).to_hsla(),
        accent: rgb(0x4d7a2a).to_hsla(),
        leaf: rgb(0x74a046).to_hsla(),
        wheat: rgb(0xe5a93c).to_hsla(),
        berry: rgb(0xa83a2c).to_hsla(),
        water: rgb(0x2c6aa3).to_hsla(),
        ok_soft: rgb(0xe8f0de).to_hsla(),
        ok_ink: rgb(0x3b6125).to_hsla(),
        bad_soft: rgb(0xf8e4e0).to_hsla(),
        warn_ink: rgb(0x94531f).to_hsla(),
        code_surface: rgb(0xf3f1ee).to_hsla(),
        code_ink: rgb(0x1c1917).to_hsla(),
        inline_code_bg: rgb(0xf6f5f3).to_hsla(),
    };

    pub const DARK: Self = Self {
        page: rgb(0x191816).to_hsla(),
        side: rgb(0x151412).to_hsla(),
        ink: rgb(0xecebe8).to_hsla(),
        muted: rgb(0xb0aba4).to_hsla(),
        faint: rgb(0x928c85).to_hsla(),
        line: rgba(0xeceb_e81f).to_hsla(),
        hover: rgba(0xeceb_e814).to_hsla(),
        selected: rgba(0xeceb_e820).to_hsla(),
        accent: rgb(0x7fae4f).to_hsla(),
        leaf: rgb(0x8dbb5c).to_hsla(),
        wheat: rgb(0xe5a93c).to_hsla(),
        berry: rgb(0xe88272).to_hsla(),
        water: rgb(0x6aa6dc).to_hsla(),
        ok_soft: rgb(0x253819).to_hsla(),
        ok_ink: rgb(0xb4d98c).to_hsla(),
        bad_soft: rgb(0x3d211c).to_hsla(),
        warn_ink: rgb(0xe6ac67).to_hsla(),
        code_surface: rgb(0x0e0d0c).to_hsla(),
        code_ink: rgb(0xe7e5e2).to_hsla(),
        inline_code_bg: rgb(0x151412).to_hsla(),
    };
}
