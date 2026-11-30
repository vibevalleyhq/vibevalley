import { computed, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { TemplateCategoryValues } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { TextInput } from "../../design/Field";
import { Icon } from "../../design/Icon";
import { PageBody, PageHeader } from "../../design/layout";
import { Segmented } from "../../design/Segmented";
import { Hint } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api } from "../../infra/api";
import { ready, useAgentTemplates, useQueryClient, useRuntimes } from "../../infra/query";
import { Link as A } from "../../infra/router";
import { type CategoryFilter, categoryLabel, TemplateCard, templateCategoryOf } from "./TemplateCard";

export function TemplatesPage() {
  const templates = useAgentTemplates();
  const runtimes = useRuntimes();
  const client = useQueryClient();
  const category = signal<CategoryFilter>("all");
  const path = signal("");
  const adding = createAct();
  const all = computed(() => ready(templates, []));
  const filtered = computed(() => (category() === "all" ? all() : all().filter((tpl) => templateCategoryOf(tpl) === category())));
  const canAdd = computed(() => !adding.busy() && Boolean(path().trim()));
  const categoryOptions = computed(() => [
    { value: "all" as const, label: categoryLabel("all"), count: all().length },
    ...TemplateCategoryValues.map((cat) => ({
      value: cat,
      label: categoryLabel(cat),
      count: all().filter((tpl) => templateCategoryOf(tpl) === cat).length,
    })),
  ]);
  const add = () => {
    const at = path().trim();
    if (!at) return;
    return adding.run(async () => {
      const got = await api.agent.template.add({ path: at });
      await client.invalidate({ prefix: ["agent-templates"] });
      path.set("");
      toast(t("web.agent.templates.added", { name: got.name }));
    });
  };
  return (
    <View class="h-full min-h-0 flex-1 bg-page">
      <PageHeader
        width="manage"
        title={
          <View class="min-w-0 flex-row items-center gap-1.5">
            <A
              href="/agents"
              accessibilityLabel={t("web.agent.all")}
              class="group flex-row items-center gap-1 rounded-md px-1.5 py-0.5 focus-visible:outline-2 focus-visible:outline-focus hover:bg-hover"
            >
              <Icon name="back" size={12} tone="muted" />
              <Text class="text-xs text-muted group-hover:text-ink">{t("web.agent.all")}</Text>
            </A>
            <Text class="text-xs text-faint">/</Text>
            <Text role="header" class="min-w-0 truncate text-sm font-semibold text-ink">
              {t("web.agent.templates.title")}
            </Text>
            <Hint text={t("web.agent.templates.intro")} />
          </View>
        }
      />
      <Scroll testID="templates-page" class="min-h-0 flex-1" contentClass="pt-5 pb-8">
        <PageBody width="manage" class="px-6">
          <View class="flex-row items-center gap-2">
            <TextInput
              testID="template-folder"
              accessibilityLabel={t("web.agent.templates.folder")}
              placeholder={t("web.agent.templates.folderHint")}
              value={path()}
              onInput={(v) => path.set(v)}
              onSubmit={() => void add()}
              wide={false}
              class="h-7 min-w-0 flex-1"
            />
            <Button testID="template-add" disabled={!canAdd()} onPress={() => void add()}>
              {t("web.agent.templates.add")}
            </Button>
          </View>
          <Segmented
            testid="templates-category-filter"
            label={t("web.agent.templates.title")}
            value={category()}
            onChange={(v) => category.set(v)}
            options={categoryOptions()}
          />
          <View class="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
            <Each of={filtered()} key={(template) => template.id}>
              {(template) => <TemplateCard template={template()} runtimes={ready(runtimes, [])} navigateOnAdopt />}
            </Each>
          </View>
        </PageBody>
      </Scroll>
    </View>
  );
}
