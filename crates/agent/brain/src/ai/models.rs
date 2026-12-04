use std::collections::HashMap;
use std::sync::LazyLock;

use vibevalley_kit::sync::RwLock;

use crate::ai::types::Usage;

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Price {
    pub input: f64,
    pub output: f64,
    pub cache_read: f64,
}

#[derive(Debug, Clone, PartialEq)]
pub struct ModelSpec {
    pub id: &'static str,
    pub display_name: &'static str,
    pub context_window: usize,
    pub effort_levels: &'static [&'static str],
    pub price: Price,
    pub is_default: bool,
}

pub const DEFAULT_MODEL: &str = "deepseek-flash";

const CATALOG: [ModelSpec; 15] = [
    ModelSpec {
        id: "deepseek-flash",
        display_name: "DeepSeek Flash",
        context_window: 128_000,
        effort_levels: &["high", "max"],
        price: Price {
            input: 0.14,
            output: 0.28,
            cache_read: 0.028,
        },
        is_default: true,
    },
    ModelSpec {
        id: "deepseek-v4-pro",
        display_name: "DeepSeek V4 Pro",
        context_window: 128_000,
        effort_levels: &["high", "max"],
        price: Price {
            input: 1.74,
            output: 3.48,
            cache_read: 0.145,
        },
        is_default: false,
    },
    ModelSpec {
        id: "deepseek-chat",
        display_name: "DeepSeek Chat",
        context_window: 128_000,
        effort_levels: &[],
        price: Price {
            input: 0.14,
            output: 0.28,
            cache_read: 0.028,
        },
        is_default: false,
    },
    ModelSpec {
        id: "deepseek-reasoner",
        display_name: "DeepSeek Reasoner",
        context_window: 128_000,
        effort_levels: &[],
        price: Price {
            input: 0.55,
            output: 2.19,
            cache_read: 0.14,
        },
        is_default: false,
    },
    ModelSpec {
        id: "MiniMax-M2.5",
        display_name: "MiniMax M2.5",
        context_window: 1_000_000,
        effort_levels: &["high"],
        price: Price {
            input: 0.30,
            output: 1.20,
            cache_read: 0.03,
        },
        is_default: false,
    },
    ModelSpec {
        id: "kimi-k2-0905-preview",
        display_name: "Kimi K2",
        context_window: 256_000,
        effort_levels: &[],
        price: Price {
            input: 0.60,
            output: 2.50,
            cache_read: 0.15,
        },
        is_default: false,
    },
    ModelSpec {
        id: "moonshot-v1-128k",
        display_name: "Moonshot v1 128K",
        context_window: 128_000,
        effort_levels: &[],
        price: Price {
            input: 0.84,
            output: 0.84,
            cache_read: 0.84,
        },
        is_default: false,
    },
    ModelSpec {
        id: "qwen-max",
        display_name: "Qwen Max",
        context_window: 128_000,
        effort_levels: &["high"],
        price: Price {
            input: 1.60,
            output: 6.40,
            cache_read: 0.32,
        },
        is_default: false,
    },
    ModelSpec {
        id: "glm-4-plus",
        display_name: "GLM-4 Plus",
        context_window: 128_000,
        effort_levels: &["high"],
        price: Price {
            input: 0.70,
            output: 0.70,
            cache_read: 0.14,
        },
        is_default: false,
    },
    ModelSpec {
        id: "gpt-4.1",
        display_name: "GPT-4.1",
        context_window: 1_047_576,
        effort_levels: &["low", "medium", "high"],
        price: Price {
            input: 2.00,
            output: 8.00,
            cache_read: 0.50,
        },
        is_default: false,
    },
    ModelSpec {
        id: "gpt-4o",
        display_name: "GPT-4o",
        context_window: 128_000,
        effort_levels: &[],
        price: Price {
            input: 2.50,
            output: 10.00,
            cache_read: 1.25,
        },
        is_default: false,
    },
    ModelSpec {
        id: "claude-sonnet-4-20250514",
        display_name: "Claude Sonnet 4",
        context_window: 200_000,
        effort_levels: &["high", "max"],
        price: Price {
            input: 3.00,
            output: 15.00,
            cache_read: 0.30,
        },
        is_default: false,
    },
    ModelSpec {
        id: "gemini-2.5-pro",
        display_name: "Gemini 2.5 Pro",
        context_window: 1_048_576,
        effort_levels: &["high", "max"],
        price: Price {
            input: 1.25,
            output: 10.00,
            cache_read: 0.31,
        },
        is_default: false,
    },
    ModelSpec {
        id: "gemini-2.5-flash",
        display_name: "Gemini 2.5 Flash",
        context_window: 1_048_576,
        effort_levels: &["high"],
        price: Price {
            input: 0.15,
            output: 0.60,
            cache_read: 0.0375,
        },
        is_default: false,
    },
    ModelSpec {
        id: "grok-3",
        display_name: "Grok 3",
        context_window: 131_072,
        effort_levels: &["high"],
        price: Price {
            input: 3.00,
            output: 15.00,
            cache_read: 0.75,
        },
        is_default: false,
    },
];

type DynamicPriceTable = RwLock<HashMap<String, (Option<usize>, Price)>>;

static DYNAMIC_PRICES: LazyLock<DynamicPriceTable> = LazyLock::new(|| RwLock::new(HashMap::new()));

pub fn catalog() -> &'static [ModelSpec] {
    &CATALOG
}

pub(crate) fn strip_provider_prefix(id: &str) -> &str {
    id.split_once('/').map(|(_, rest)| rest).unwrap_or(id)
}

pub fn find_model(id: &str) -> Option<&'static ModelSpec> {
    let id = id.strip_prefix("deepseek-official/").unwrap_or(id);
    let id = if id.is_empty() { DEFAULT_MODEL } else { id };
    CATALOG.iter().find(|spec| spec.id == id)
}

pub fn deepseek_price(model: &str) -> Option<Price> {
    find_model(model).map(|spec| spec.price)
}

pub fn register_dynamic_price(model_id: &str, context_window: Option<usize>, price: Price) {
    let trimmed = model_id.trim();
    if trimmed.is_empty() {
        return;
    }
    DYNAMIC_PRICES.write().insert(trimmed.to_string(), (context_window, price));
}

pub fn dynamic_model_info(model: &str) -> Option<(Option<usize>, Price)> {
    let map = DYNAMIC_PRICES.read();
    if let Some(entry) = map.get(model) {
        return Some(*entry);
    }
    let stripped = strip_provider_prefix(model);
    if let Some(entry) = map.get(stripped) {
        return Some(*entry);
    }
    if let Some((_, tail)) = model.rsplit_once('/')
        && let Some(entry) = map.get(tail)
    {
        return Some(*entry);
    }
    None
}

pub fn model_price(model: &str) -> Option<Price> {
    if let Some((_, price)) = dynamic_model_info(model) {
        return Some(price);
    }
    let stripped = strip_provider_prefix(model);
    let tail = model.rsplit_once('/').map(|(_, rest)| rest).unwrap_or(model);
    find_model(model)
        .or_else(|| (!stripped.is_empty()).then(|| find_model(stripped)).flatten())
        .or_else(|| (!tail.is_empty()).then(|| find_model(tail)).flatten())
        .map(|spec| spec.price)
}

/// US dollars for `usage`; cache hits are part of `usage.input`.
pub fn charge_usd(price: Price, usage: Usage) -> f64 {
    let fresh = usage.input.saturating_sub(usage.cache_read) as f64;
    (fresh * price.input + usage.output as f64 * price.output + usage.cache_read as f64 * price.cache_read) / 1_000_000.0
}
