import { signal, Text, View } from "nsh";

import {
  type ModelCapability,
  ModelCapabilityValues,
  type ProviderBinding,
  type ProviderConnectionAdapter,
  type ProviderScene,
  type ProviderStatus,
  type ProviderUpdate,
} from "@vibevalley/protocol";

import { Icon } from "../../design/Icon";
import { createAction, createForm } from "../../infra/action";
import { api } from "../../infra/api";
import { providerQuery, settingsQuery, useQueryClient } from "../../infra/query";

export interface ProviderVendorMeta {
  readonly adapter: ProviderConnectionAdapter;
  readonly id: string;
  readonly name: string;
  readonly defaultBaseUrl: string;
  readonly consoleUrl: string;
  readonly consoleLabel: string;
  readonly keyPlaceholder: string;
  readonly capabilities: readonly ModelCapability[];
}

export const PROVIDER_CATALOG: readonly [ProviderVendorMeta, ...ProviderVendorMeta[]] = [
  {
    adapter: "deepseek",
    id: "deepseek",
    name: "DeepSeek",
    defaultBaseUrl: "https://api.deepseek.com",
    consoleUrl: "https://platform.deepseek.com/api_keys",
    consoleLabel: "platform.deepseek.com",
    keyPlaceholder: "sk-…",
    capabilities: ["chat"],
  },
  {
    adapter: "minimax",
    id: "minimax",
    name: "MiniMax",
    defaultBaseUrl: "https://api.minimaxi.com/v1",
    consoleUrl: "https://platform.minimaxi.com/",
    consoleLabel: "platform.minimaxi.com",
    keyPlaceholder: "eyJ… / sk-…",
    capabilities: ModelCapabilityValues.filter((c) => c !== "realtime" && c !== "image"),
  },
  {
    adapter: "moss",
    id: "moss",
    name: "MOSS",
    defaultBaseUrl: "https://api.mosi.cn/v1",
    consoleUrl: "https://platform.moss.cn/",
    consoleLabel: "platform.moss.cn",
    keyPlaceholder: "sk-…",
    capabilities: ModelCapabilityValues.filter((c) => c !== "chat"),
  },
  {
    adapter: "kimi",
    id: "kimi",
    name: "Kimi",
    defaultBaseUrl: "https://api.moonshot.cn/v1",
    consoleUrl: "https://platform.moonshot.cn/console/api-keys",
    consoleLabel: "platform.moonshot.cn",
    keyPlaceholder: "sk-…",
    capabilities: ["chat", "vision"],
  },
  {
    adapter: "openrouter",
    id: "openrouter",
    name: "OpenRouter",
    defaultBaseUrl: "https://openrouter.ai/api/v1",
    consoleUrl: "https://openrouter.ai/keys",
    consoleLabel: "openrouter.ai",
    keyPlaceholder: "sk-or-…",
    capabilities: ["chat", "vision", "image"],
  },
  {
    adapter: "qwen",
    id: "qwen",
    name: "Qwen",
    defaultBaseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    consoleUrl: "https://bailian.console.aliyun.com/?apiKey=1#/api-key",
    consoleLabel: "bailian.console.aliyun.com",
    keyPlaceholder: "sk-…",
    capabilities: ["chat", "vision", "image"],
  },
  {
    adapter: "zhipu",
    id: "zhipu",
    name: "Zhipu GLM",
    defaultBaseUrl: "https://open.bigmodel.cn/api/paas/v4",
    consoleUrl: "https://open.bigmodel.cn/usercenter/apikeys",
    consoleLabel: "open.bigmodel.cn",
    keyPlaceholder: "id.secret",
    capabilities: ["chat", "vision", "image"],
  },
  {
    adapter: "siliconflow",
    id: "siliconflow",
    name: "SiliconFlow",
    defaultBaseUrl: "https://api.siliconflow.cn/v1",
    consoleUrl: "https://cloud.siliconflow.cn/account/ak",
    consoleLabel: "cloud.siliconflow.cn",
    keyPlaceholder: "sk-…",
    capabilities: ["chat", "vision", "image"],
  },
  {
    adapter: "doubao",
    id: "doubao",
    name: "Doubao",
    defaultBaseUrl: "https://ark.cn-beijing.volces.com/api/v3",
    consoleUrl: "https://console.volcengine.com/ark/region:ark+cn-beijing/apiKey",
    consoleLabel: "console.volcengine.com",
    keyPlaceholder: "ark-…",
    capabilities: ["chat", "vision"],
  },
  {
    adapter: "openai",
    id: "openai",
    name: "OpenAI",
    defaultBaseUrl: "https://api.openai.com/v1",
    consoleUrl: "https://platform.openai.com/api-keys",
    consoleLabel: "platform.openai.com",
    keyPlaceholder: "sk-…",
    capabilities: [...ModelCapabilityValues],
  },
  {
    adapter: "anthropic",
    id: "anthropic",
    name: "Anthropic",
    defaultBaseUrl: "https://api.anthropic.com/v1",
    consoleUrl: "https://console.anthropic.com/settings/keys",
    consoleLabel: "console.anthropic.com",
    keyPlaceholder: "sk-ant-…",
    capabilities: ["chat", "vision"],
  },
  {
    adapter: "gemini",
    id: "gemini",
    name: "Gemini",
    defaultBaseUrl: "https://generativelanguage.googleapis.com/v1beta/openai",
    consoleUrl: "https://aistudio.google.com/apikey",
    consoleLabel: "aistudio.google.com",
    keyPlaceholder: "AIza…",
    capabilities: ["chat", "vision", "image"],
  },
  {
    adapter: "grok",
    id: "grok",
    name: "Grok",
    defaultBaseUrl: "https://api.x.ai/v1",
    consoleUrl: "https://console.x.ai/",
    consoleLabel: "console.x.ai",
    keyPlaceholder: "xai-…",
    capabilities: ["chat", "vision", "image"],
  },
  {
    adapter: "custom",
    id: "custom",
    name: "Custom (OpenAI-compatible)",
    defaultBaseUrl: "https://api.example.com/v1",
    consoleUrl: "https://platform.openai.com/docs/api-reference",
    consoleLabel: "OpenAI API",
    keyPlaceholder: "sk-…",
    capabilities: ["chat", "vision"],
  },
];

export const vendorMeta = (adapter: ProviderConnectionAdapter): ProviderVendorMeta =>
  PROVIDER_CATALOG.find((v) => v.adapter === adapter) ?? PROVIDER_CATALOG[0];

export const requiredCapabilityForScene = (scene: ProviderScene): ModelCapability => {
  switch (scene) {
    case "orchestrator":
    case "polish":
      return "chat";
    case "transcription":
      return "asr";
    case "speech":
    case "speakers":
    case "voiceDesign":
      return "tts";
    case "live":
      return "realtime";
    case "vision":
    case "understanding":
      return "vision";
    case "image":
      return "image";
  }
};

export interface DiscoveredModelOption {
  readonly connection: string;
  readonly providerName: string;
  readonly model: string;
  readonly value: string;
}

export const encodeBindingValue = (binding: ProviderBinding | undefined): string => (binding ? `${binding.connection}::${binding.model}` : "");

export const parseBindingValue = (raw: string): ProviderBinding | null => {
  if (!raw) return null;
  const idx = raw.indexOf("::");
  if (idx <= 0) return null;
  return { connection: raw.slice(0, idx), model: raw.slice(idx + 2) };
};

/** Discovered models from enabled, keyed connections matching `capability`. */
export const discoveredModelsForCapability = (status: ProviderStatus, capability: ModelCapability): readonly DiscoveredModelOption[] => {
  const out: DiscoveredModelOption[] = [];
  for (const conn of status.connections) {
    if (!conn.enabled || conn.key.source === null) continue;
    for (const model of conn.models) {
      if (model.capabilities.length > 0 && !model.capabilities.includes(capability)) continue;
      out.push({
        connection: conn.id,
        providerName: conn.name || vendorMeta(conn.adapter).name,
        model: model.id,
        value: `${conn.id}::${model.id}`,
      });
    }
  }
  return out;
};

const editableProviderUpdate = (status: ProviderStatus): ProviderUpdate => ({
  revision: status.revision,
  connections: status.connections.map(({ key: _key, models: _models, verification: _verification, baseUrl, ...rest }) => ({
    ...rest,
    ...(baseUrl !== undefined ? { baseUrl } : {}),
  })),
  orchestrator: status.orchestrator,
  polish: status.polish,
  image: status.image,
  understanding: status.understanding,
  speech: status.speech,
  live: status.live,
  speakers: status.speakers,
  voiceDesign: status.voiceDesign,
  transcription: status.transcription,
  vision: status.vision,
  scenePolicies: status.scenePolicies,
  ...(status.webSearch !== undefined
    ? {
        webSearch: {
          engine: status.webSearch.engine,
          ...(status.webSearch.baseUrl !== undefined ? { baseUrl: status.webSearch.baseUrl } : {}),
        },
      }
    : {}),
});

/** Shared provider draft form controller used across `ModelProvidersPage` and `ModelsPage`. */
export function createProviderDraft(initial: ProviderStatus) {
  const client = useQueryClient();
  const base = signal(initial);
  const accept = (status: ProviderStatus) => {
    base.set(status);
    form.accept(editableProviderUpdate(status));
    action.clearError();
    client.setData(providerQuery(), () => ({ value: status }));
  };
  const form = createForm<ProviderUpdate, ProviderStatus>({
    initialValues: editableProviderUpdate(initial),
    submit: async (values, abortSignal) => {
      const saved = await api.provider.update(values, { signal: abortSignal });
      accept(saved);
      await client.invalidate({ key: settingsQuery().key });
      return saved;
    },
  });
  const action = createAction({
    onError: () => form.clearError(),
  });
  return {
    base: () => base(),
    draft: form.data,
    dirty: form.dirty,
    pending: () => form.pending() || action.pending(),
    error: () => form.error() ?? action.error(),
    setDraft: (next: ProviderUpdate | ((prev: ProviderUpdate) => ProviderUpdate)) => {
      action.clearError();
      form.setData(next);
    },
    accept,
    reset: () => accept(base()),
    save: form.run,
    runAction: action.run,
    invalidateSettings: () => client.invalidate({ key: settingsQuery().key }),
  };
}

/** Shared inline refusal pill for provider & model routing forms. */
export function ProviderErrorPill(props: { readonly error: string | undefined }) {
  return (
    <If when={props.error}>
      {(why) => (
        <View class="flex-row items-center gap-1.5 self-start rounded-md bg-bad-soft px-2.5 py-1">
          <Icon name="cross" size={12} />
          <Text testID="provider-error" role="alert" class="min-w-0 text-xs font-medium text-berry">
            {why()}
          </Text>
        </View>
      )}
    </If>
  );
}
