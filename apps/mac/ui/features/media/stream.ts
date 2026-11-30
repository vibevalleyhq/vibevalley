import { api } from "../../infra/api";

const POLL_MS = 250;

export function playSpeech(id: string, changed: (state: "playing" | "done" | "finished") => void, failed: (error: string) => void) {
  let stopped = false;
  let finished = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const clear = () => {
    clearTimeout(timer);
    timer = undefined;
  };
  const problem = (error: unknown) => failed(error instanceof Error ? error.message : String(error));
  const stop = () => {
    if (stopped) return;
    stopped = true;
    clear();
    void api.host.speechStop({ id }).catch(problem);
  };
  const schedule = () => {
    if (!stopped && !finished) {
      timer = setTimeout(() => void poll(), POLL_MS);
    }
  };
  const poll = async () => {
    if (stopped || finished) return;
    try {
      const state = await api.host.speechState({ id });
      if (stopped) return;
      if (state.problem) {
        finished = true;
        clear();
        failed(state.problem);
      } else if (state.phase === "idle") {
        finished = true;
        clear();
        changed("finished");
      } else if (state.phase === "draining") {
        changed("done");
      }
    } catch (error) {
      finished = true;
      stop();
      problem(error);
    } finally {
      if (!stopped && !finished) {
        schedule();
      }
    }
  };
  void api.host
    .speechStart({ id })
    .then(async () => {
      if (stopped) {
        await api.host.speechStop({ id });
        return;
      }
      changed("playing");
      schedule();
    })
    .catch((error: unknown) => {
      if (!stopped) {
        stopped = true;
        problem(error);
      }
    });
  return stop;
}
