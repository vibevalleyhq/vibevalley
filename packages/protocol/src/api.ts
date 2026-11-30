// The endpoint surface: Handlers, endpoints and subscriptions are generated from Rust into endpoints.gen.ts;
// endpoint.ts holds what is not per-op (envelopes, business codes, paths).
export * from "./endpoint";
export { endpoints, type Handlers, type SubscriptionName, type SubscriptionTypes } from "./endpoints.gen";
