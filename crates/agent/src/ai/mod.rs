//! Layer 0 model communication: protocol types, cancellable SSE streaming,
//! retry policies, model catalog, and multi-protocol provider clients.

pub mod models;
pub mod providers;
pub mod retry;
pub mod stream;
pub mod types;

#[cfg(test)]
mod tests;

pub use models::{Price, model_price, register_dynamic_price};
pub use providers::anthropic::AnthropicClient;
pub use providers::deepseek::{AccountBalance, BalanceEntry, OpenAiClient};
pub use providers::gemini::GeminiClient;
pub use providers::openai_compat::{OpenAiCompatClient, OpenAiDialect, sync_openrouter_pricing};
pub use providers::routing::{ProviderEndpoint, ResolvedTarget, RoutedModelClient, RoutedPlan};
pub use stream::{CancelHandle, CancelToken};
pub use types::ModelClient;
