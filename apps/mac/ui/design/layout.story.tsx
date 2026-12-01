import "../infra/polyfill";
import { mount, signal, Text, View } from "nsh";

import { Button } from "./Button";
import { Empty, ListCard, PageHeader, pageColumn, Split } from "./layout";
import { Tag } from "./Tag";

function EmptyStory() {
  const pending = signal(true);
  const clicked = signal(0);
  return (
    <View class="gap-2 p-4">
      <PageHeader
        testid="page-header"
        title="Dashboard"
        right={
          <Button testID="page-header-right" size="compact">
            Runs
          </Button>
        }
      />
      <PageHeader
        testid="page-header-column"
        title="Overview"
        width="manage"
        right={
          <Button testID="page-header-column-right" size="compact">
            Retro
          </Button>
        }
      />
      <View class={`${pageColumn.manage} px-6`}>
        <View testID="page-column-body" class="h-4 w-full bg-side" />
      </View>
      <View testID="narrow-tag" class="w-24">
        <Tag testid="narrow-tag-pill" tone="neutral" label="Release and publish 36 packages" />
      </View>
      <View class="flex-row items-center gap-3">
        <Button testID="settle-pending" onPress={() => pending.set(false)}>
          Settle
        </Button>
        <Text testID="empty-clicks">{`clicks:${clicked()}`}</Text>
      </View>
      <View class="grid grid-cols-2 gap-3">
        <Empty
          variant="firstRun"
          compact
          testid="empty-first-run"
          icon="notes"
          title="Start your first note"
          description="Draft specs, tables, or diagrams in one place."
          shortcut="⌘N"
          action={
            <Button testID="empty-primary" tone="primary" onPress={() => clicked.set(clicked() + 1)}>
              New note
            </Button>
          }
          secondaryAction={
            <Button testID="empty-secondary" onPress={() => clicked.set(clicked() + 10)}>
              From template
            </Button>
          }
        />
        <Empty variant="filtered" compact testid="empty-filtered" icon="search" title="No matches" description="Adjust your search." />
        <Empty variant="unselected" compact testid="empty-unselected" icon="repos" description="Select a repository" shortcut="⌘K" />
        <Empty variant="zero" compact testid="empty-zero" icon="check" title="All caught up" description="Nothing needs attention." />
        <Empty variant="error" compact testid="empty-error" icon="warn" title="Failed to load" description="Check connection." />
        <Empty variant="firstRun" compact testid="empty-gated" icon="issues" title="No issues yet" pending={pending()} delayMs={200} />
      </View>
      <View class="h-40">
        <Split
          edge
          list={
            <ListCard bare title="Channels" testid="split-list">
              <Text>WeChat</Text>
            </ListCard>
          }
        >
          <View testID="split-card" class="h-20 rounded-lg border border-line" />
        </Split>
      </View>
    </View>
  );
}

mount(EmptyStory);
