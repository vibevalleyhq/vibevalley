import "../infra/polyfill";
import { mount, signal, Text, View, type ViewRef } from "nsh";
import { Input } from "nsh/base";

import { EditSession, SelectionLayer } from "./Layer";
import { layers } from "./layerStack";
import { Menu, MenuItem } from "./Menu";
import { Popover } from "./Popover";

const behind = signal(0);
const draft = signal("Draft");
const committed = signal("Draft");
const editing = signal(false);
const selected = signal(false);
const menuChoice = signal("none");
let editRef: ViewRef | undefined;
let tableRef: ViewRef | undefined;

function Story() {
  return (
    <View class="flex-1 gap-4 bg-page p-6">
      <View class="flex-row gap-3">
        <View testID="behind" class="h-10 w-32 items-center justify-center bg-hover" onPress={() => behind.update((n) => n + 1)}>
          <Text>behind</Text>
        </View>
        <Popover
          layer="story-popover"
          popupClass="bg-elevated p-3"
          trigger={
            <View testID="popover-trigger" class="h-10 w-32 items-center justify-center bg-hover">
              <Text>popover</Text>
            </View>
          }
        >
          <Text testID="popover-content">inside</Text>
        </Popover>
        <Menu
          layer="story-menu"
          popupClass="bg-elevated p-2"
          trigger={
            <View testID="menu-trigger" class="h-10 w-32 items-center justify-center bg-hover">
              <Text>menu</Text>
            </View>
          }
        >
          <MenuItem testID="menu-item" onSelect={() => menuChoice.set("picked")}>
            <Text>pick</Text>
          </MenuItem>
        </Menu>
      </View>
      <View
        ref={(el) => {
          tableRef = el;
        }}
        class="flex-row gap-3"
      >
        <View testID="cell" class="h-10 w-32 items-center justify-center bg-side" onPress={() => selected.set(true)}>
          <Text>cell</Text>
        </View>
        <View
          ref={(el) => {
            editRef = el;
          }}
          class="h-10 w-48"
        >
          <If
            when={editing()}
            else={
              <View testID="title" class="h-10 justify-center" onPress={() => editing.set(true)}>
                <Text>{committed()}</Text>
              </View>
            }
          >
            <Input testID="title-input" autoFocus value={draft()} onChange={(e) => draft.set(e.value)} class="h-10" />
          </If>
        </View>
      </View>
      <EditSession
        active={editing()}
        name="story-title"
        inside={() => editRef}
        onCommit={() => {
          committed.set(draft());
          editing.set(false);
        }}
        onCancel={() => {
          draft.set(committed());
          editing.set(false);
        }}
      />
      <SelectionLayer active={selected()} name="story-cells" inside={() => tableRef} onClear={() => selected.set(false)} />
      <Text testID="status">{`behind:${behind()} committed:${committed()} selected:${selected()} menu:${menuChoice()} layers:${layers
        .entries()
        .map((e) => e.name)
        .join(",")}`}</Text>
    </View>
  );
}

mount(() => <Story />);
