use std::sync::Arc;

use vibevalley_kit::http::Client;

use crate::ai::providers::anthropic::AnthropicClient;
use crate::ai::providers::build_http_client;
use crate::ai::providers::gemini::GeminiClient;
use crate::ai::providers::openai_compat::{OpenAiCompatClient, OpenAiDialect};
use crate::ai::retry::RetryPolicy;
use crate::ai::stream::CancelToken;
use crate::ai::types::{ChatRequest, Completion, Delta, ModelClient};
use crate::{BrainError, Result};
use vibevalley_oar::BoxFuture;

#[derive(Debug, Clone)]
pub enum ProviderEndpoint {
    OpenAiCompat {
        base_url: String,
        dialect: OpenAiDialect,
        key: Option<String>,
    },
    Anthropic {
        base_url: String,
        key: Option<String>,
    },
    Gemini {
        base_url: String,
        key: Option<String>,
    },
}

#[derive(Debug, Clone)]
pub struct ResolvedTarget {
    pub endpoint: ProviderEndpoint,
    pub model: String,
}

#[derive(Debug, Clone, Default)]
pub struct RoutedPlan {
    pub targets: Vec<ResolvedTarget>,
    pub web_search: bool,
}

pub struct RoutedModelClient {
    resolver: Arc<dyn Fn(&str) -> RoutedPlan + Send + Sync>,
    retry: RetryPolicy,
    client: Client,
}

impl RoutedModelClient {
    pub fn new(resolver: Arc<dyn Fn(&str) -> RoutedPlan + Send + Sync>) -> Self {
        Self {
            resolver,
            retry: RetryPolicy::default(),
            client: build_http_client(),
        }
    }

    pub fn with_retry(mut self, policy: RetryPolicy) -> Self {
        self.retry = policy;
        self
    }

    async fn complete_target(
        &self,
        target: &ResolvedTarget,
        request: &ChatRequest,
        cancel: &CancelToken,
        on: &mut (dyn FnMut(Delta) + Send),
    ) -> Result<Completion> {
        match &target.endpoint {
            ProviderEndpoint::OpenAiCompat { base_url, dialect, key } => {
                let key = key.clone();
                let client = OpenAiCompatClient::new(base_url.clone(), *dialect, Arc::new(move || key.clone()))
                    .with_http_client(self.client.clone())
                    .with_retry(self.retry);
                client.complete_cancellable_async(request, cancel, on).await
            }
            ProviderEndpoint::Anthropic { base_url, key } => {
                let key = key.clone();
                let client = AnthropicClient::new(base_url.clone(), Arc::new(move || key.clone()))
                    .with_http_client(self.client.clone())
                    .with_retry(self.retry);
                client.complete_cancellable_async(request, cancel, on).await
            }
            ProviderEndpoint::Gemini { base_url, key } => {
                let key = key.clone();
                let client = GeminiClient::new(base_url.clone(), Arc::new(move || key.clone()))
                    .with_http_client(self.client.clone())
                    .with_retry(self.retry);
                client.complete_cancellable_async(request, cancel, on).await
            }
        }
    }

    async fn complete_cancellable_async(&self, request: &ChatRequest, cancel: &CancelToken, on: &mut (dyn FnMut(Delta) + Send)) -> Result<Completion> {
        if cancel.is_cancelled() {
            return Err(BrainError::Cancelled);
        }
        let plan = (self.resolver)(&request.model);
        if plan.targets.is_empty() {
            return Err(BrainError::NoKey);
        }

        let total = plan.targets.len();
        for (idx, target) in plan.targets.iter().enumerate() {
            if cancel.is_cancelled() {
                return Err(BrainError::Cancelled);
            }
            let target_request = ChatRequest {
                model: target.model.clone(),
                web_search: request.web_search || plan.web_search,
                ..request.clone()
            };
            let mut emitted_any_delta = false;
            let mut wrapped_on = |delta: Delta| {
                emitted_any_delta = true;
                on(delta);
            };
            match self.complete_target(target, &target_request, cancel, &mut wrapped_on).await {
                Ok(completion) => return Ok(completion),
                Err(err) => {
                    let can_failover = idx + 1 < total
                        && !emitted_any_delta
                        && !cancel.is_cancelled()
                        && matches!(err, BrainError::NoKey | BrainError::Network(_) | BrainError::Model(_));
                    if can_failover {
                        continue;
                    }
                    return Err(err);
                }
            }
        }

        Err(BrainError::NoKey)
    }
}

impl ModelClient for RoutedModelClient {
    fn complete<'a>(&'a self, request: &'a ChatRequest, on: &'a mut (dyn FnMut(Delta) + Send)) -> BoxFuture<'a, Result<Completion>> {
        Box::pin(async move { self.complete_cancellable_async(request, &CancelToken::never(), on).await })
    }

    fn complete_cancellable<'a>(
        &'a self,
        request: &'a ChatRequest,
        cancel: &'a CancelToken,
        on: &'a mut (dyn FnMut(Delta) + Send),
    ) -> BoxFuture<'a, Result<Completion>> {
        Box::pin(self.complete_cancellable_async(request, cancel, on))
    }
}
