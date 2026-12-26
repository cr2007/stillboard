// Development only: a fake of mygo-runtime for `bun run fake`, so the page runs in a normal browser.
// vite.config.ts uses it in place of mygo-runtime only in the "fake" mode. Drive it from the console:
// fake.edit((c) => (c.display.full_share = 0.5)) is a hand edit of the file.
// fake.set({ Link: "not_found" }) or fake.set({ Link: "failed", Error: "write failed" }).
// ?data=worst (or empty, small, mid, tall) loads a scene from fixtures.ts; the switch at the bottom picks one.
// ?frame=480x800 sets the frame and preview size of the scene. fake.frame(128, 296) sends a frame of a new size, as
// a rotation or size change of the display does while the window is open.
// ?startms=800 delays the first status, as the slower calls of the real app do at start.
// ?nostart makes the first status call fail, as when the Go side cannot start.
// The theme is not shown: the real app sets the window theme, which a page cannot. Emulate the scheme in the browser.
import type { Config, Frame, Status } from "./mygo";
import { scenes } from "./fixtures";
import board from "../../board/testdata/board-800x480.png?url";
import overlay from "../../board/testdata/overlay-800x480.png?url";

const q = new URLSearchParams(location.search);
const key = q.get("data") ?? "demo";
const scene = scenes[key] ?? scenes.demo!;

// the board goldens (fixed fixture data) give a real board for each size that has one; other sizes scale the mockup
const goldens = import.meta.glob<string>("../../board/testdata/{board,overlay}-*.png", { query: "?url", import: "default", eager: true });
/** golden gives the URL of the board golden (`i` 1: with the overlay) of size `w` x `h`, or undefined. */
const golden = (i: number, w: number, h: number) => goldens[`../../board/testdata/${i ? "overlay" : "board"}-${w}x${h}.png`];
/** img loads the image at `url`. */
const img = (url: string) => new Promise<HTMLImageElement>((ok) => { const i = new Image(); i.onload = () => ok(i); i.src = url; });
const pngs = Promise.all([img(board), img(overlay)]);
/** png gives a 1-bit PNG of the mockup frame `i`, scaled to `w` x `h`, like a frame from the loop. */
const png = async (i: number, w: number, h: number) => {
  const c = document.createElement("canvas");
  c.width = w;
  c.height = h;
  const x = c.getContext("2d")!;
  x.fillStyle = "#fff";
  x.fillRect(0, 0, w, h);
  const g = golden(i, w, h);
  x.drawImage(g ? await img(g) : (await pngs)[i]!, 0, 0, w, h);
  const d = x.getImageData(0, 0, w, h);
  for (let p = 0; p < d.data.length; p += 4) d.data[p] = d.data[p + 1] = d.data[p + 2] = d.data[p]! < 128 ? 0 : 255;
  x.putImageData(d, 0, 0);
  return c.toDataURL("image/png");
};
const size = q.get("frame")?.split("x").map(Number) as [number, number] | undefined;
let [fw, fh] = size ?? scene.frame ?? [800, 480];
let [pw, ph] = size ?? scene.preview ?? [fw, fh];
/** frame gives the mockup frame `i` as the loop sends it, at the current frame size. */
const frame = async (i: number, Refresh = "", Secs = 0): Promise<Frame> =>
  ({ PNG: await png(i, fw, fh), W: fw, H: fh, At: Date.now(), Refresh, Secs });
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
let startMs = Number(q.get("startms")) || 0;

const listeners = new Set<(s: Status) => void>();
const first = scene.frame || size ? await frame(0, "partial", 12.9) : { PNG: "", W: 0, H: 0, At: 0, Refresh: "", Secs: 0 };
if (scene.frameAgeH) first.At -= scene.frameAgeH * 3_600_000;
// NOT_FOUND is the status of a display that is not found, as Go gives it.
const NOT_FOUND = {
  Link: "not_found",
  Error: "The display does not answer. Make sure that it is on, charged and near this computer. stillboard tries again by itself.",
  Detail: "ble: display not found: no advert for 3 min",
};
let st: Status = {
  Link: "connected", Busy: "", Error: "", Detail: "", Name: "OD-desk", Mode: "per_update",
  BatteryMV: 3730, BatteryPct: 47, BatteryAt: Date.now(), Frame: first, View: "agents", ConfigRev: "0", ...scene.status,
  ...(q.get("link") ? { Link: q.get("link")! } : {}), // ?link=not_found starts in that state
};
if (q.get("link") === "not_found") Object.assign(st, NOT_FOUND);
// VIEWS are the view names in the default order of config.Default.
const VIEWS = ["agents", "contributions", "repos", "stocks", "mashup"];
/**
 * complete does what config.Parse does to the views: it adds the missing ones at the end, off, with their defaults,
 * and turns agents on when no view is on.
 */
const complete = (c: Config) => {
  for (const name of VIEWS) if (!c.views.some((v) => v.name === name)) c.views.push({ name, on: false });
  for (const v of c.views) {
    if (v.name === "repos") v.active_days ||= 30;
    if (v.name === "stocks") v.fetch_at ||= "06:00";
    if (v.name === "mashup" && !v.show?.length) v.show = VIEWS.slice(0, 4);
  }
  if (!c.views.some((v) => v.on)) c.views.find((v) => v.name === "agents")!.on = true;
  return c;
};
let keySet = scene.keySet ?? false;
let cfg: Config = complete(scene.config ?? {
  views: [{ name: "agents", on: true }],
  version: 1,
  alerts: { chirp: true, gap_min: 5, volume: 10 },
  display: { mode: "per_update", refresh_gap_s: 30, full_after: 5, full_share: 0.2, tick_min: 5, sleep_gate: true },
  board: { mask_secrets: true },
  app: { theme: "system" },
});
let rev = 0; // the revision of the config file: a save, a volume or a hand edit makes the next one
let afterConfig: (() => void) | undefined; // runs once after the next Config call, as a hand edit in between does
let cfgError = scene.configError ?? ""; // the error of the file, until the next hand edit
let failNext = ""; // the next SaveConfig fails with this text
let login = false;
let shown = 0;

/** set changes the status and sends it to the listeners, as a status event does. Like Go (Service.update), each status carries the file rev. */
function set(p: Partial<Status>) {
  st = { ...st, ...p, ConfigRev: String(rev) };
  listeners.forEach((l) => l(st));
}

/**
 * action queues one action. The call answers at once, like the Go queue: a full queue rejects, a stopped loop never
 * answers. `at` is what the loop sets when it takes the action, before the send: it stays when the send fails.
 */
function action(Busy: string, ms: number, done: () => Promise<Partial<Status>>, at: Partial<Status> = {}) {
  if (fake.full) throw new Error(fake.full);
  if (!scene.hang) void run(Busy, ms, done, at);
}
/**
 * run does one queued action the way the loop does: Busy, a try, then the result. A send of the current view takes the
 * error away before its try, but not the error of a lost display. With fake.holds no try starts, and the action ends
 * with that message.
 */
async function run(Busy: string, ms: number, done: () => Promise<Partial<Status>>, at: Partial<Status>) {
  await wait(150);
  const clears = (Busy === "send" || Busy === "full") && !at.View && st.Link !== "not_found";
  set({ ...at, ...(clears && { Error: "", Detail: "" }), Busy, Link: st.Link === "connected" || fake.holds ? st.Link : "connecting" });
  if (fake.holds) return set({ Busy: "", Error: fake.holds, Detail: "" });
  await wait(ms);
  if (st.Link === "not_found" || fake.lost) {
    set({ Busy: "", ...NOT_FOUND });
    return;
  }
  set({ Busy: "", Link: "connected", Error: "", Detail: "", ...(await done()) });
}

/** fake is the console handle; its `edit` changes the config like a hand edit of the file does. */
const fake = {
  set,
  lost: false,
  previews: 0, // the calls of Service.Preview
  holds: "", // the message of a send that waits for a sleeping panel or for the first fetch: fake.frame then sends it
  asked: 0, // the requests that Fetch now and a new key send, one for each ticker
  full: scene.fail?.send ?? "", // the error of a full queue: each action fails with it until it is ""
  /** file gives the config file. */
  file: () => structuredClone(cfg),
  /** edit changes the file as a hand edit does. With `error` the edit broke the file: Go keeps the last good config. */
  edit: (f: (c: Config) => void, error = "") => (f(cfg), (cfgError = error), set({ ConfigRev: String(++rev) })),
  /** afterNextRead runs `f` right after the next Config call: a hand edit between the read and the save. */
  afterNextRead: (f: (c: Config) => void) => (afterConfig = () => fake.edit(f)),
  /** failNextSave makes the next SaveConfig fail with `text`. */
  failNextSave: (text: string) => (failNext = text),
  frame: async (w: number, h: number, refresh = "full") => {
    [fw, fh, pw, ph] = [w, h, w, h];
    set({ Link: "connected", Error: "", Detail: "", Frame: await frame(shown, refresh, 3.4) });
  },
};
(window as unknown as { fake: typeof fake }).fake = fake;

/** parse checks the limits config.Parse checks, with its error text. */
function parse(c: Config) {
  const stocks = c.views.find((v) => v.name === "stocks");
  if ((stocks?.tickers?.length ?? 0) > 6) throw new Error("config: views: stocks can have at most 6 tickers");
  (stocks?.tickers ?? []).forEach((s, i, all) => {
    if (!/^[A-Z0-9][A-Z0-9.-]{0,19}$/.test(s)) throw new Error(`config: views: stocks ticker "${s}" must be capital letters, digits, "." and "-"`);
    if (all.indexOf(s) < i) throw new Error(`config: views: stocks ticker "${s}" is in the list twice`);
  });
  const repos = c.views.find((v) => v.name === "repos");
  if ((repos?.active_days ?? 30) < 1 || (repos?.active_days ?? 30) > 365) throw new Error("config: views: repos active_days must be 1 to 365");
  if (stocks?.fetch_at && !/^([01]\d|2[0-3]):[0-5]\d$/.test(stocks.fetch_at)) throw new Error(`config: views: stocks fetch_at must be HH:MM, got "${stocks.fetch_at}"`);
  const show = c.views.find((v) => v.name === "mashup")?.show ?? [];
  if (show.length !== 4) throw new Error("config: views: mashup show must name 4 views");
  show.forEach((n, i) => {
    if (!VIEWS.slice(0, 4).includes(n)) throw new Error(`config: views: mashup cannot show "${n}"`);
    if (show.indexOf(n) !== i) throw new Error(`config: views: mashup shows "${n}" twice`);
  });
  if (c.display.refresh_gap_s < 0 || c.display.refresh_gap_s > 3600) throw new Error("config: display.refresh_gap_s must be 0 to 3600");
  if (c.display.full_after < 0 || c.display.full_after > 100) throw new Error("config: display.full_after must be 0 to 100");
  if (c.display.tick_min < 5 || c.display.tick_min > 60) throw new Error("config: display.tick_min must be 5 to 60");
  if (![1, 5, 10].includes(c.alerts.gap_min)) throw new Error("config: alerts.gap_min must be 1, 5 or 10");
  if (!["light", "dark", "system"].includes(c.app.theme)) throw new Error("config: app.theme must be light, dark or system, got \"" + c.app.theme + "\"");
}

/**
 * ask counts the requests of a stocks fetch. As in Go, a fetch asks only for a view that runs: Stocks is on, or an on
 * mashup shows it.
 */
function ask() {
  const on = (name: string) => cfg.views.find((v) => v.name === name && v.on);
  const runs = on("stocks") || on("mashup")?.show?.includes("stocks");
  if (keySet && runs) fake.asked += cfg.views.find((v) => v.name === "stocks")!.tickers?.length ?? 0;
}

const service: Record<string, (...a: never[]) => unknown> = {
  "Service.Status": async () => {
    if (q.has("nostart")) throw new Error("the service did not answer");
    if (startMs) await wait(startMs);
    startMs = 0;
    return st;
  },
  "Service.Config": () => {
    const c = structuredClone(cfg);
    const run = afterConfig;
    afterConfig = undefined;
    if (run) run();
    return c;
  },
  "Service.ConfigRev": () => String(rev),
  "Service.ConfigPath": () => scene.path ?? "/home/you/.config/stillboard/config.json",
  "Service.Address": () => scene.address ?? "C4:4F:33:1A:2B:3C",
  "Service.OpenAtLogin": () => login,
  "Service.SetOpenAtLogin": async (on: boolean) => {
    await wait(scene.slowMs ?? 0);
    if (scene.fail?.login) throw new Error(scene.fail.login);
    login = on;
  },
  "Service.ConfigError": () => cfgError,
  "Service.SaveConfig": async (c: Config, at: string) => {
    await wait(scene.slowMs ?? 0);
    if (failNext) {
      const e = failNext;
      failNext = "";
      throw new Error(e);
    }
    if (at !== String(rev)) throw new Error("the settings file changed; try again");
    if (cfgError) throw new Error(`The settings file has an error: ${cfgError}. Fix the file, then try again.`);
    parse(c);
    if (scene.fail?.save) throw new Error(scene.fail.save);
    cfg = complete(structuredClone(c)); // the page keeps its own object, as with Go
    rev++;
    setTimeout(() => set({ Mode: c.display.mode })); // like the loop of Go: the status comes after the call returns
  },
  "Service.Quit": () => wait(scene.slowMs ?? 0),
  "Service.SendNow": () => action("send", 2600, async () => ({ Frame: await frame((shown ^= 1), "partial", 2.6) })),
  "Service.FullRefresh": () => action("full", 3400, async () => ({ Frame: await frame(shown, "full", 3.4) })),
  "Service.TestChirp": () => action("chirp", 1200, async () => ({})),
  "Service.ApplyVolume": (v: number) => {
    if (scene.fail?.volume) throw new Error(scene.fail.volume);
    cfg.alerts.volume = v;
    rev++;
    action("volume", 2000, async () => ({ ConfigRev: String(rev) }));
  },
  "Service.BuiltViews": () => scene.built ?? VIEWS,
  "Service.NextView": () => {
    const on = cfg.views.filter((v) => v.on && (scene.built ?? VIEWS).includes(v.name)).map((v) => v.name);
    const next = on[(on.indexOf(st.View) + 1) % on.length]!;
    if (next !== st.View) action("full", 3400, async () => ({ Frame: await frame((shown ^= 1), "full", 4.8) }), { View: next });
  },
  "Service.ShowView": (name: string) => {
    if (name !== st.View) action("full", 3400, async () => ({ Frame: await frame((shown ^= 1), "full", 4.8) }), { View: name });
  },
  "Service.StockKeySet": () => keySet,
  "Service.FetchStocks": () => {
    if (fake.full) throw new Error(fake.full);
    ask();
  },
  "Service.SetStockKey": async (key: string) => {
    await wait(scene.slowMs ?? 0);
    if (/\s/.test(key.trim())) throw new Error("the key has a space or a character that is not in a key");
    keySet = !!key.trim();
    if (!fake.full) ask(); // Go fetches with a new key by itself
  },
  // the picture follows the view, as in Go: the overlay mockup stands for each view but the agent board
  "Service.Preview": async (ov: boolean) => (fake.previews++, { PNG: await png(ov || st.View !== "agents" ? 1 : shown, pw, ph), W: pw, H: ph, At: Date.now(), Refresh: "", Secs: 0 }),
};

// The data switch: plain chrome, not part of the page under test. A pick reloads with ?data=, so a reload keeps it.
const bar = document.createElement("nav");
bar.setAttribute("aria-label", "Fake data");
bar.style.cssText =
  "position:fixed;left:50%;bottom:12px;transform:translateX(-50%);z-index:9999;display:flex;gap:2px;padding:3px;background:#e5e5e5;border-radius:999px;font:12px system-ui,sans-serif;box-shadow:0 1px 4px #0003;max-width:calc(100vw - 16px);overflow-x:auto";
if (q.has("nobar")) bar.hidden = true; // ?nobar: a clean page for screenshots
for (const [k, s] of Object.entries(scenes)) {
  const a = document.createElement("a");
  a.href = `?data=${k}`;
  a.textContent = s.label;
  if (k === key) a.setAttribute("aria-current", "true");
  a.style.cssText = `padding:4px 10px;border-radius:999px;color:#222;text-decoration:none;white-space:nowrap;${k === key ? "background:#fff;box-shadow:0 1px 2px #0002" : ""}`;
  bar.append(a);
}
document.body.append(bar);

/** bind stands in for mygo-runtime bind: a call of `method` goes to the fake service. */
export function bind<A extends unknown[], R>(method: string, args: (...a: A) => unknown[]) {
  const f = async (...a: A) => (service[method]! as (...x: unknown[]) => R)(...args(...a));
  return Object.assign(f, { with: () => f });
}

/** event stands in for mygo-runtime event: every listener gets each {@link set}. */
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
