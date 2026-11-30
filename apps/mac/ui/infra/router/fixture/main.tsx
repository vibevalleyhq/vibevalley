// Test entry of a router whose outlet keeps two routes alive (keepAlive.test.tsx).
import "../../polyfill";
import { keymap, mount, signal, Text, untracked, View } from "nsh";

import { useActive } from "../../base/activity";
import { useInterval } from "../../base/timer";
import { defineQuery } from "../../query/cache";
import { useQuery } from "../../query/solid";
import { Link, Outlet, Router, Routes, useLocation, type RouteDefinition } from "../../router";

const mounts: Record<string, number> = {};
const lastKey = signal("none");
const fetches: Record<string, number> = {};
const polls = signal<Record<string, number>>({});
const pollQuery = defineQuery({
  key: (name: string) => ["poll", name],
  fetch: (name: string) => {
    fetches[name] = (fetches[name] ?? 0) + 1;
    polls.set({ ...fetches });
    return Promise.resolve(fetches[name]);
  },
});

function Page(props: { name: string }) {
  const name = untracked(() => props.name);
  mounts[name] = (mounts[name] ?? 0) + 1;
  const mounted = mounts[name];
  const active = useActive();
  const location = useLocation();
  const ticks = signal(0);
  useInterval(() => ticks.update((n) => n + 1), 1000);
  useQuery(() => pollQuery(name), { interval: () => 1000 });
  keymap.bind("mod+j", () => lastKey.set(name), { when: "always" });
  return (
    <View testID={`page-${name}`}>
      <Text>{`${name} mounted ${mounted}`}</Text>
      <Text>{`${name} active ${String(active())} at ${location().pathname}`}</Text>
      <Text>{`${name} ticks ${ticks()}`}</Text>
      <Text>{`${name} polls ${polls()[name] ?? 0}`}</Text>
    </View>
  );
}

const page = (name: string, keepAlive: boolean): RouteDefinition => ({
  path: `/${name}/*`,
  meta: { keepAlive },
  component: () => <Page name={name} />,
});

const routes: readonly RouteDefinition[] = [
  {
    layout: () => (
      <View class="flex-1">
        <Link href="/a">
          <Text>go a</Text>
        </Link>
        <Link href="/a/deep">
          <Text>go a deep</Text>
        </Link>
        <Link href="/b">
          <Text>go b</Text>
        </Link>
        <Link href="/c">
          <Text>go c</Text>
        </Link>
        <Link href="/t">
          <Text>go t</Text>
        </Link>
        <Text testID="last-key">{`key ${lastKey()}`}</Text>
        <Outlet keepAlive={2} />
      </View>
    ),
    children: [{ path: "/", component: () => <Text>home</Text> }, page("a", true), page("b", true), page("c", true), page("t", false)],
  },
];

mount(() => (
  <Router>
    <Routes routes={routes} fallback={() => <Text>missing</Text>} invalid={() => <Text>invalid</Text>} />
  </Router>
));
