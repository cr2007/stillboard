// Development only: a fake of mygo-runtime for `bun run fake`, so the page runs in a normal browser.
// vite.config.ts uses it in place of mygo-runtime only in the "fake" mode. Drive it from the console:
// fake.set({ Link: "not_found" }) or fake.set({ Link: "failed", Error: "write failed" }).
import type { Config, Frame, Status } from "./mygo";
import board from "../../docs/design/app-mockup/board2.png?url";
import overlay from "../../docs/design/app-mockup/overlay4-shadow.png?url";

const png = async (url: string) => {
  const b = await (await fetch(url)).blob();
  return new Promise<string>((ok) => {
    const r = new FileReader();
    r.onload = () => ok(r.result as string);
    r.readAsDataURL(b);
  });
};
const pngs = Promise.all([png(board), png(overlay)]);
const frame = async (i: number, Refresh = "", Secs = 0): Promise<Frame> =>
  ({ PNG: (await pngs)[i]!, W: 800, H: 480, At: Date.now(), Refresh, Secs });
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

const listeners = new Set<(s: Status) => void>();
let st: Status = {
  Link: "connected", Busy: "", Error: "", Name: "OD-desk", Mode: "per_update",
  BatteryMV: 3730, BatteryPct: 47, BatteryAt: Date.now(), Frame: await frame(0, "partial", 12.9),
};
let cfg: Config = {
  views: [{ name: "agents", on: true }],
  alerts: { chirp: true, gap_min: 5, volume: 10 },
  display: { mode: "per_update", refresh_gap_s: 30, full_after: 5, full_share: 0.2 },
  board: { mask_secrets: true },
};
let login = false;
let shown = 0;

function set(p: Partial<Status>) {
  st = { ...st, ...p };
  listeners.forEach((l) => l(st));
}

// action runs one queued action the way the loop does: Busy, a try, then the result.
async function action(Busy: string, ms: number, done: () => Promise<Partial<Status>>) {
  await wait(150);
  set({ Busy, Link: st.Link === "connected" ? "connected" : "connecting" });
  await wait(ms);
  if (st.Link === "not_found" || (fake.lost && Busy !== "")) {
    set({ Busy: "", Link: "not_found", Error: "display not found" });
    return;
  }
  set({ Busy: "", Link: "connected", Error: "", ...(await done()) });
}

const fake = { set, lost: false };
(window as unknown as { fake: typeof fake }).fake = fake;

const service: Record<string, (...a: never[]) => unknown> = {
  "Service.Status": () => st,
  "Service.Config": () => structuredClone(cfg),
  "Service.ConfigPath": () => "/home/you/.config/stillboard/config.json",
  "Service.Address": () => "C4:4F:33:1A:2B:3C",
  "Service.OpenAtLogin": () => login,
  "Service.SetOpenAtLogin": (on: boolean) => void (login = on),
  "Service.SaveConfig": (c: Config) => {
    if (c.display.refresh_gap_s < 0) throw new Error("config: display.refresh_gap_s must be 0 or more");
    cfg = c;
    set({ Mode: c.display.mode });
  },
  "Service.SendNow": () => void action("send", 2600, async () => ({ Frame: await frame((shown ^= 1), "partial", 2.6) })),
  "Service.FullRefresh": () => void action("full", 3400, async () => ({ Frame: await frame(shown, "full", 3.4) })),
  "Service.TestChirp": () => void action("chirp", 1200, async () => ({})),
  "Service.ApplyVolume": (v: number) => {
    cfg.alerts.volume = v;
    void action("volume", 2000, async () => ({}));
  },
  "Service.Preview": (ov: boolean) => frame(ov ? 1 : shown),
};

export function bind<A extends unknown[], R>(method: string, args: (...a: A) => unknown[]) {
  const f = async (...a: A) => (service[method]! as (...x: unknown[]) => R)(...args(...a));
  return Object.assign(f, { with: () => f });
}

export function event<T>(name: string) {
  return {
    name,
    on(l: (p: T) => void) {
      listeners.add(l as never);
      return () => void listeners.delete(l as never);
    },
    once(l: (p: T) => void) {
      const off = this.on((p) => (off(), l(p)));
      return off;
    },
  };
}
