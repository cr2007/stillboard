// The stillboard window: status, preview, actions and settings on the Go Service.
import { Service, events, type Config, type Frame, type Status } from "./mygo";
import { Panel } from "./panel";

const $ = <T extends HTMLElement = HTMLElement>(s: string) => document.querySelector<T>(s)!;
const $in = (s: string) => $<HTMLInputElement>(s);
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
/** failed gives the text of a failed save: it starts with "Not saved:" once. */
const failed = (e: unknown) => (/not saved/i.test(msg(e)) ? msg(e) : `Not saved: ${msg(e)}`);
const H = 3_600_000;
const hm = (ms: number) => new Date(ms).toTimeString().slice(0, 5);
const day = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short" });
/** when gives the time of `ms`, and the day too when it is not today. */
const when = (ms: number) => (new Date(ms).toDateString() === new Date().toDateString() ? hm(ms) : `${day.format(ms)} ${hm(ms)}`);

const LINK: Record<string, string> = {
  idle: "Not connected",
  connecting: "Connecting",
  connected: "Connected",
  not_found: "Not found",
  failed: "Failed",
};
const MODE: Record<string, string> = { per_update: "Per update", held: "Held link" };

let st: Status;
let cfg: Config;

// ---- top bar ----

/** bar shows the link state, the display name, the battery and the mode in the rail. */
function bar() {
  $("#st-conn").textContent = LINK[st.Link] ?? st.Link;
  // the page styles the state block from <html data-link>
  document.documentElement.dataset.link = st.Link in LINK ? st.Link : "idle";
  // an advert can have no name: the address stays reachable while the link is up
  const name = $("#st-name");
  name.textContent = st.Name || "No name";
  name.title = st.Name;
  name.classList.toggle("sub", !st.Name);
  $("#st-who").hidden = !st.Name && st.Link === "idle";
  const batt = $("#st-batt"), age = Date.now() - st.BatteryAt;
  // a reading older than 1 hour shows its age
  const v = (st.BatteryMV / 1000).toFixed(2) + " V" + (st.BatteryAt && age > H ? `, ${Math.floor(age / H)} h ago` : "");
  if (!st.BatteryMV) batt.textContent = "No reading";
  else if (st.BatteryPct < 0) batt.textContent = v;
  else batt.innerHTML = `${st.BatteryPct}%${st.BatteryPct < 10 ? ' <span class="low">Low</span>' : ""} <span class="sub">${v}</span>`;
  $("#st-mode").textContent = MODE[st.Mode] ?? st.Mode;
}

// The address shows only after a press of the eye button, and only then does the window ask for it.
const eye = $<HTMLButtonElement>("#eye"), addr = $("#st-addr");
let addrN = 0; // a late answer must not show an address that the person hid
/** eyeSet sets the pressed state and the label of the eye button. */
function eyeSet(on: boolean) {
  eye.setAttribute("aria-pressed", String(on));
  eye.setAttribute("aria-label", on ? "Hide the address" : "Show the address");
}
/** hideAddr hides the address and drops an answer that is still on its way. */
function hideAddr() {
  addrN++;
  addr.hidden = true;
  addr.textContent = "";
  eyeSet(false);
}
eye.addEventListener("click", async () => {
  if (eye.getAttribute("aria-pressed") === "true") return hideAddr();
  eyeSet(true);
  const n = ++addrN;
  try {
    const a = (await Service.address()) || "No address";
    if (n !== addrN) return;
    addr.textContent = a;
    addr.hidden = false;
  } catch (e) {
    if (n !== addrN) return;
    hideAddr();
    callErr = msg(e);
    alertBox();
  }
});
document.addEventListener("visibilitychange", () => document.hidden && hideAddr()); // a hide to the tray

// ---- alert ----

let callErr = ""; // a call that failed in this window, until the next status

/** alertBox shows the call error or the link error, with Details for a long text and Try again for a link error. */
function alertBox() {
  // the ResizeObserver can call this before the first status; onStatus calls it again
  if (!st) return;
  const text =
    callErr ||
    (st.Link === "not_found" ? "Display not found. Put it in range and wake it."
      : st.Link === "connecting" ? "" // a try runs: the error of the last try is old
      : st.Error || (st.Link === "failed" ? "The display failed." : ""));
  const box = $("#alert-text"), more = $("#details");
  $("#alert").hidden = !text;
  if (box.textContent !== text) {
    box.textContent = text;
    more.setAttribute("aria-expanded", "false");
    more.textContent = "Details";
  }
  // a long error (a reply dump) shows 2 lines; Details shows the rest
  more.hidden = more.getAttribute("aria-expanded") === "false" && box.scrollHeight <= box.clientHeight;
  const retry = $("#retry");
  const had = document.activeElement === retry; // read it before the hide: a hidden control loses the focus
  retry.hidden = !!callErr || !!running;
  // a hidden button drops the focus to BODY: move it to Details, or to Send
  if (had && retry.hidden) ($("#alert").hidden || more.hidden ? $("#send") : more).focus();
}
$("#details").addEventListener("click", (e) => {
  const b = e.currentTarget as HTMLButtonElement, open = b.getAttribute("aria-expanded") !== "true";
  b.setAttribute("aria-expanded", String(open));
  b.textContent = open ? "Less" : "Details";
});
$("#retry").addEventListener("click", () => act("send"));
// the clamp is measured again when the text gets a size: on resize and when the window first shows
new ResizeObserver(alertBox).observe($("#alert-text"));

// ---- preview ----

const canvas = $<HTMLCanvasElement>("#frame"), ov = $in("#ov"), sheet = $(".sheet"), side = $(".side");
const panel = new Panel(canvas);
let sent = -1; // At of the last sent frame on the canvas

/**
 * fit scales the panel into the stage: its width and the window height. At 1 or more the scale is a whole
 * number, so 1-bit pixels stay sharp. Below 1 it scales down smooth, and meta says "Scaled".
 */
function fit() {
  // the panel hugs the canvas, so the room is measured on the stage, less the stage and glass padding and border,
  // and less the settings column when app.css puts it beside a tall panel
  const stage = canvas.closest<HTMLElement>(".stage")!, st = getComputedStyle(stage), g = getComputedStyle(canvas.parentElement!);
  const sh = getComputedStyle(sheet), beside = sh.getPropertyValue("--beside").trim() === "1";
  const sum = (...v: string[]) => v.reduce((a, x) => a + parseFloat(x), 0);
  const w = stage.clientWidth - sum(st.paddingLeft, st.paddingRight, g.paddingLeft, g.paddingRight, g.borderLeftWidth, g.borderRightWidth) - 8 // 8: the shadow
    - (beside ? sum(getComputedStyle(side).minWidth, sh.columnGap) : 0);
  const k = Math.min(w / canvas.width, (innerHeight * 0.7) / canvas.height);
  const s = k >= 1 ? Math.floor(k) : k;
  canvas.style.width = `${canvas.width * Math.max(s, 0.05)}px`;
  canvas.classList.toggle("is-scaled", s < 1);
  $("#meta-scale").textContent = s < 1 && !canvas.hidden ? "Scaled" : "";
}
new ResizeObserver(fit).observe(canvas.closest(".stage")!);
/** watchScale calls {@link fit} again when the device pixel ratio changes, as on a move to another screen. */
function watchScale() {
  matchMedia(`(resolution: ${devicePixelRatio}dppx)`).addEventListener("change", () => (fit(), watchScale()), { once: true });
}
addEventListener("resize", fit);

let shown: [Frame, boolean] | undefined; // what meta shows, so the time texts can age
/** meta writes the time, the refresh kind and the size of frame `f` under the panel. */
function meta(f: Frame, preview: boolean) {
  shown = [f, preview];
  const how: Record<string, string> = {
    full: `Full refresh, ${f.Secs.toFixed(1)} s`,
    partial: `Partial refresh, ${f.Secs.toFixed(1)} s`,
    unchanged: "No change",
  };
  $("#meta-when").textContent = !f.PNG ? "No frame yet" : preview ? "Preview only, not sent" : `Since ${when(f.At)}`;
  $("#meta-how").textContent = preview ? "" : (how[f.Refresh] ?? "");
  $("#meta-size").textContent = f.PNG ? `${f.W} x ${f.H}, 1 bit` : "";
}

let drawN = 0; // a slow preview call must not win over a newer draw
/** draw shows the sent frame, or a preview when the overlay switch is on or nothing was sent yet. */
async function draw(refresh: string) {
  // Step 1: get the frame
  const n = ++drawN;
  let f: Frame;
  try {
    f = ov.checked || !st.Frame.PNG ? await Service.preview(ov.checked) : st.Frame;
  } catch {
    if (n !== drawN) return;
    canvas.hidden = true;
    $("#no-frame").hidden = false;
    $("#meta-when").textContent = "No frame to show";
    return;
  }
  if (n !== drawN) return;
  // Step 2: label it and size the canvas
  const preview = f !== st.Frame;
  canvas.setAttribute("aria-label", ov.checked ? "Preview of the needs you overlay" : preview ? "Preview of the board" : "The frame on the display");
  meta(f, preview);
  // no frame and no preview: the bezel says so, in place of an empty canvas of the wrong size
  canvas.hidden = !f.PNG;
  $("#no-frame").hidden = !!f.PNG;
  // the size is known from the frame before its PNG is decoded, so the panel does not jump
  if (f.W && f.H) document.documentElement.dataset.shape = f.H > f.W ? "tall" : "wide";
  if (f.W && f.H && (canvas.width !== f.W || canvas.height !== f.H)) {
    canvas.width = f.W;
    canvas.height = f.H;
    fit();
  }
  // Step 3: paint it, with the refresh replay
  if (f.PNG) await panel.show(f.PNG, refresh);
}
ov.addEventListener("change", () => draw("")); // a preview is not sent, so no refresh replay

// ---- actions ----

type Act = "send" | "full" | "chirp" | "volume";
const BTN: Partial<Record<Act, [HTMLButtonElement, string, (s: number) => string]>> = {
  send: [$("#send"), "Send now", (s) => `Sending ${s} s`],
  full: [$("#full"), "Full refresh", () => "Refreshing"],
  chirp: [$("#chirp"), "Test chirp", () => "Chirping"],
};
let running: Act | "" = ""; // the action that runs, from Status.Busy or a press in this window
let taken = false; // the loop took the action
let tick = 0;
let chirpT = 0;
let t0 = 0;

/** label sets the text of the button of action `a`. */
function label(a: Act, text: string) {
  BTN[a]?.[0].querySelector(".btn__label")!.replaceChildren(text);
}

/** start marks action `a` as running: its button counts the seconds and the other buttons lock. */
function start(a: Act) {
  const old = running && running !== a ? BTN[running] : undefined; // an action from the tray replaces the old one
  if (old) {
    delete old[0].dataset.state;
    label(running as Act, old[1]);
  }
  running = a;
  t0 = performance.now();
  clearInterval(tick);
  const b = BTN[a];
  if (b) {
    b[0].dataset.state = "";
    const show = () => label(a, b[2](Math.floor((performance.now() - t0) / 1000)));
    show();
    tick = window.setInterval(show, 250);
  }
  buttons();
}

const live = $("#live"); // the result of an action, for a screen reader
/** say gives `text` to a screen reader, also when it is the same text as before. */
function say(text: string) {
  live.textContent = "";
  setTimeout(() => (live.textContent = text), 30);
}

/** finish ends the running action. When `ok`, it says the result; a chirp also shows "Chirp sent" for a short time. */
function finish(ok = true) {
  const a = running;
  running = "";
  clearInterval(tick);
  const b = a && BTN[a];
  if (b) {
    delete b[0].dataset.state;
    label(a, b[1]);
    if (ok && !st.Error) {
      say(a === "chirp" ? "Chirp sent" : "Sent");
      if (a === "chirp") {
        label(a, "Chirp sent");
        clearTimeout(chirpT);
        chirpT = window.setTimeout(() => !running && label(a, b[1]), 1600);
      }
    }
  }
  buttons();
}

/** buttons locks the action buttons while an action runs or the display is not reachable, and sets the hint. */
function buttons() {
  const off = !!running || st.Link === "connecting" || st.Link === "not_found";
  for (const [a, [b]] of Object.entries(BTN)) {
    // the running button stays focusable: it is aria-disabled, and act() ignores its presses
    b.disabled = a === running ? false : a === "chirp" ? !!running : off;
    if (a === running) b.setAttribute("aria-disabled", "true");
    else b.removeAttribute("aria-disabled");
  }
  $(".hint").textContent = quitting
    ? "Sending the stop frame"
    : running === "volume" ? "The display restarts now." : "The next frame goes out when an agent changes state.";
}

let press = 0; // counts presses, so an old guard does not stop a new action
/** act runs a press of Send now, Full refresh or Test chirp. A status event with Busy then takes it over. */
async function act(a: "send" | "full" | "chirp") {
  if (running) return;
  const n = ++press;
  callErr = "";
  taken = false;
  start(a);
  alertBox();
  // the loop never took the press (an error before the send): free the buttons after 100 s.
  // The loop reads a press only between passes, and one pass can hold a send of up to about 48 s.
  const guard = setTimeout(() => {
    if (press !== n || running !== a || taken) return;
    finish(false);
    callErr = "The display did not start the command. Try again.";
    alertBox();
  }, 100_000);
  try {
    await { send: Service.sendNow, full: Service.fullRefresh, chirp: Service.testChirp }[a]();
  } catch (e) {
    clearTimeout(guard);
    callErr = msg(e);
    finish(false);
    alertBox();
  }
}
$("#send").addEventListener("click", () => act("send"));
$("#full").addEventListener("click", () => act("full"));
$("#chirp").addEventListener("click", () => act("chirp"));

// ---- status ----

/** onStatus takes a new status from Go and updates the rail, the actions, the views and the preview. */
function onStatus(s: Status) {
  if (st && st.Name !== s.Name) hideAddr(); // another display
  const moved = st?.View !== s.View;
  st = s;
  callErr = "";
  if (s.Busy) {
    if (s.Busy !== running) start(s.Busy as Act); // also an action from the tray
    taken = true;
  } else if (running && taken) finish();
  bar();
  alertBox();
  buttons();
  if (moved && cfg) renderViews(); // the view on the display moved
  if (s.Frame.At !== sent) {
    sent = s.Frame.At;
    draw(s.Frame.Refresh);
  }
}

// ---- settings ----

let savedN = 0;
/** savedOf gives the "Saved" mark of the settings group of `el`, with an id for aria-describedby. */
const savedOf = (el: Element) => {
  const s = el.closest(".group")!.querySelector<HTMLElement>(".saved")!;
  s.id ||= `saved-${++savedN}`;
  return s;
};
/** mark shows `text` in the "Saved" mark of the group of `el`. A good result fades; an error stays. */
function mark(el: Element, text: string, error = false) {
  const s = savedOf(el);
  if (error) text = text.replace(/(?:[A-Za-z]:)?[\\/][^\s:"]*[\\/]([^\s:"\\/]+)/g, "$1"); // a file name, not its full path
  s.textContent = ""; // an empty live region first, so the same text is read again
  s.dataset.tone = error ? "error" : "";
  s.toggleAttribute("data-on", true);
  clearTimeout(Number(s.dataset.t));
  setTimeout(() => (s.textContent = text), 30);
  if (!error) s.dataset.t = String(setTimeout(() => s.removeAttribute("data-on"), 1800));
}

/** fill puts the config values into the settings controls. */
function fill() {
  renderViews();
  $in("#chirp-on").checked = cfg.alerts.chirp;
  document.querySelectorAll<HTMLInputElement>('input[name="gap"]').forEach((r) => (r.checked = Number(r.value) === cfg.alerts.gap_min));
  volume(cfg.alerts.volume);
  document.querySelectorAll<HTMLInputElement>('input[name="mode"]').forEach((r) => (r.checked = r.value === cfg.display.mode));
  $in("#gap-s").value = String(cfg.display.refresh_gap_s);
  $in("#full-after").value = String(cfg.display.full_after);
  $in("#mask").checked = cfg.board.mask_secrets;
  document.querySelectorAll<HTMLInputElement>('input[name="theme"]').forEach((r) => (r.checked = r.value === cfg.app.theme));
}

let chain: Promise<void> = Promise.resolve();
/**
 * save writes the config with one change. Saves run one after another, and each reads the file again,
 * so a hand edit and an earlier save are kept. A failure puts the controls back and says what broke.
 */
function save(el: HTMLInputElement | HTMLButtonElement | HTMLSelectElement, change: (c: Config) => void) {
  const help = el.dataset.help; // the help text of the field, when it has one
  const err = document.getElementById(`${el.id}-err`); // a help line by the field, when it has one
  if (err) err.textContent = "";
  if (!el.checkValidity()) {
    const i = el as HTMLInputElement, text = i.dataset.invalid ?? `Use a whole number from ${i.min} to ${i.max}.`;
    el.setAttribute("aria-invalid", "true");
    el.setAttribute("aria-describedby", err?.id ?? savedOf(el).id);
    if (err) return void (err.textContent = text);
    return mark(el, text, true);
  }
  el.removeAttribute("aria-invalid");
  if (help) el.setAttribute("aria-describedby", help);
  else el.removeAttribute("aria-describedby");
  chain = chain.then(async () => {
    try {
      const next = await Service.config();
      change(next);
      await Service.saveConfig(next);
      cfg = next;
      if (cfgErr) { // the file is good now: the old file error is stale
        cfgErr = "";
        Object.assign(savedOf($("#views")), { textContent: "" }).removeAttribute("data-on");
      }
      mark(el, "Saved");
    } catch (e) {
      cfg = await Service.config().catch(() => cfg);
      fill();
      mark(el, failed(e), true);
    }
  });
}

/** on saves the change of each control that matches `sel` through {@link save}. */
const on = (sel: string, change: (c: Config, el: HTMLInputElement) => void) =>
  document.querySelectorAll<HTMLInputElement>(sel).forEach((el) => el.addEventListener("change", () => save(el, (c) => change(c, el))));

// ---- views ----

const NAMES: Record<string, string> = {
  agents: "Agents",
  contributions: "Contributions",
  repos: "Repositories",
  stocks: "Stocks",
  mashup: "Mashup 2 x 2",
};
const FOUR = ["agents", "contributions", "repos", "stocks"]; // the views a mashup can show
let built: string[] = []; // the views that this program can show
let keySet = false;
const viewList = $("#views");

/** viewSave saves a change of the views, then reads the config again: Parse can turn agents on. */
function viewSave(el: HTMLInputElement | HTMLButtonElement | HTMLSelectElement, change: (c: Config) => void) {
  save(el, change);
  chain = chain.then(async () => {
    cfg = await Service.config().catch(() => cfg);
    renderViews();
  });
}

/**
 * keyed finds the enabled control with data-key `key` in `list`, else an enabled control of the same row.
 * The row is the key less its last part: "BRK-B-up" is in row "BRK-B" (a ticker can hold a hyphen).
 */
const keyed = (list: HTMLElement, key: string) =>
  list.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]:not(:disabled)`) ??
  list.querySelector<HTMLElement>(`[data-key^="${CSS.escape(key.slice(0, key.lastIndexOf("-")))}-"]:not(:disabled)`);

/** swap moves the item at `j` one place by `d` (-1 up, 1 down) when both places exist. */
const swap = <T>(a: T[], j: number, d: number) => {
  if (j >= 0 && a[j + d] !== undefined) [a[j], a[j + d]] = [a[j + d]!, a[j]!];
};

/** renderViews shows the views in their config order: on or off, Show, and Up and Down to set the order. */
function renderViews() {
  // Step 1: one row per view; the focus stays on its control
  const key = (document.activeElement as HTMLElement | null)?.dataset.key; // the focus stays on its control
  viewList.replaceChildren(
    ...cfg.views.map((v, i) => {
      const li = document.createElement("li");
      const name = NAMES[v.name] ?? v.name, has = built.includes(v.name), shown = st?.View === v.name;
      // static markup only: names go in through dataset and textContent, never through HTML
      li.innerHTML = `<label class="check"><input type="checkbox"><span></span></label>
        <span class="views__acts">
          <button class="link" type="button">Show</button>
          <button class="link" type="button">Up</button>
          <button class="link" type="button">Down</button>
        </span>
        <span class="views__note"></span>`;
      const box = li.querySelector("input")!, [show, up, down] = li.querySelectorAll("button");
      box.dataset.key = `${v.name}-on`;
      show!.dataset.key = `${v.name}-show`;
      up!.dataset.key = `${v.name}-up`;
      down!.dataset.key = `${v.name}-down`;
      li.querySelector(".check span")!.textContent = name;
      li.querySelector(".views__note")!.textContent = !has ? "Not built yet" : shown ? "On the display" : "";
      box.checked = v.on && has;
      box.disabled = !has;
      box.addEventListener("change", () => viewSave(box, (c) => (c.views.find((x) => x.name === v.name)!.on = box.checked)));
      show!.hidden = !v.on || !has || shown;
      show!.setAttribute("aria-label", `Show ${name} now`);
      show!.addEventListener("click", () => Service.showView(v.name).catch((e) => mark(show!, msg(e), true)));
      for (const [b, d] of [[up!, -1], [down!, 1]] as const) {
        b.setAttribute("aria-label", `Move ${name} ${d < 0 ? "up" : "down"}`);
        b.disabled = !cfg.views[i + d];
        b.addEventListener("click", () =>
          viewSave(b, (c) => swap(c.views, c.views.findIndex((x) => x.name === v.name), d)),
        );
      }
      return li;
    }),
  );
  if (key) keyed(viewList, key)?.focus();
  // Step 2: the settings of each built view
  for (const id of ["stocks", "repos", "mashup"]) $(`#${id}`).hidden = !built.includes(id);
  const stocks = cfg.views.find((v) => v.name === "stocks");
  const repos = cfg.views.find((v) => v.name === "repos");
  $in("#repos-private").checked = !!repos?.private;
  if (document.activeElement !== $in("#repos-days")) $in("#repos-days").value = String(repos?.active_days ?? 30);
  const show = cfg.views.find((v) => v.name === "mashup")?.show ?? FOUR;
  document.querySelectorAll<HTMLSelectElement>("#mashup select").forEach((s, q) => {
    if (!s.options.length) s.replaceChildren(...FOUR.map((n) => new Option(NAMES[n]!, n)));
    s.value = show[q]!;
  });
  if (document.activeElement !== $in("#fetch-at")) $in("#fetch-at").value = stocks?.fetch_at ?? "06:00";
  renderTickers(stocks?.tickers ?? []);
  // Step 3: the stock key and Fetch now
  $("#key-state").textContent = keySet ? "Key set" : "No key";
  $("#key-clear").hidden = !keySet;
  fetchBtn.disabled = !keySet || Date.now() < fetchLock;
}

/** view gives the view `name` of config `c`. Parse keeps every view in the config. */
const view = (c: Config, name: string) => c.views.find((x) => x.name === name)!;
on("#repos-private", (c, el) => (view(c, "repos").private = el.checked));
on("#repos-days", (c, el) => (view(c, "repos").active_days = Number(el.value)));
on("#fetch-at", (c, el) => (view(c, "stocks").fetch_at = el.value));
document.querySelectorAll<HTMLSelectElement>("#mashup select").forEach((s) =>
  s.addEventListener("change", () =>
    viewSave(s, (c) => {
      const m = view(c, "mashup"), show = [...(m.show ?? FOUR)], q = Number(s.dataset.q), j = show.indexOf(s.value);
      if (j >= 0) show[j] = show[q]!; // the view leaves its old quadrant: the two swap
      show[q] = s.value;
      m.show = show;
    }),
  ),
);
// ---- tickers: the order of the list is the order of the tiles ----

const tickerList = $("#tickers"), tickerIn = $in("#ticker-new"), tickerAdd = $("#ticker-add");
const TICKER = /^[A-Z0-9][A-Z0-9.-]{0,19}$/; // the same rule as config.Parse
let focusNext = ""; // the control that takes the focus at the next render

/** renderTickers shows one row per symbol. A moved row slides from its old place (transform only). */
function renderTickers(list: string[]) {
  // Step 1: one row per symbol
  const key = focusNext || (tickerList.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.key : "");
  focusNext = "";
  const before = new Map([...tickerList.children].map((li) => [(li as HTMLElement).dataset.sym, li.getBoundingClientRect().top]));
  tickerList.replaceChildren(
    ...list.map((s, i) => {
      const li = document.createElement("li");
      li.dataset.sym = s;
      li.innerHTML = `<span class="tickers__sym"></span>
        <span class="views__acts">
          <button class="link" type="button">Up</button>
          <button class="link" type="button">Down</button>
          <button class="link" type="button">Remove</button>
        </span>`;
      li.querySelector(".tickers__sym")!.textContent = s;
      const [up, down, rm] = li.querySelectorAll("button");
      rm!.dataset.key = `${s}-rm`;
      rm!.setAttribute("aria-label", `Remove ${s}`);
      for (const [b, d, dir] of [[up!, -1, "up"], [down!, 1, "down"]] as const) {
        b.dataset.key = `${s}-${dir}`;
        b.setAttribute("aria-label", `Move ${s} ${dir}`);
        b.disabled = !list[i + d];
        b.addEventListener("click", () => tickerEdit(b, (t) => swap(t, t.indexOf(s), d)));
      }
      rm!.addEventListener("click", () => {
        focusNext = `${list[i + 1] ?? list[i - 1] ?? ""}-rm`; // the next Remove, else the one before, else the Add field
        tickerEdit(rm!, (t) => t.splice(Math.max(t.indexOf(s), 0), t.indexOf(s) < 0 ? 0 : 1));
      });
      return li;
    }),
  );
  if (key) (keyed(tickerList, key) ?? (key.endsWith("-rm") ? tickerIn : null))?.focus();
  // Step 2: slide each moved row from its old place
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  for (const li of tickerList.children as HTMLCollectionOf<HTMLElement>) {
    const dy = (before.get(li.dataset.sym) ?? li.getBoundingClientRect().top) - li.getBoundingClientRect().top;
    if (!dy) continue;
    li.style.transform = `translateY(${dy}px)`;
    void li.offsetWidth;
    li.style.transition = "transform 160ms var(--ease-out)";
    li.style.transform = "";
    setTimeout(() => (li.style.transition = ""), 200);
  }
}

/** tickerEdit changes the list at once, then saves it. The save reads the file again, so a failure puts the list back. */
function tickerEdit(el: HTMLButtonElement | HTMLInputElement, change: (t: string[]) => void) {
  const mine = view(cfg, "stocks");
  mine.tickers = [...(mine.tickers ?? [])];
  change(mine.tickers);
  renderTickers(mine.tickers);
  viewSave(el, (c) => {
    const v = view(c, "stocks");
    v.tickers = [...(v.tickers ?? [])];
    change(v.tickers);
  });
}

/** addTicker checks the typed symbol as config.Parse does, and adds it or says what is wrong next to the field. */
function addTicker() {
  const s = tickerIn.value.trim().toUpperCase(), now = view(cfg, "stocks").tickers ?? [];
  const bad = !s ? "Type a symbol first."
    : !TICKER.test(s) ? `"${s}" is not a symbol. Use capital letters, digits, "." and "-", up to 20 characters.`
    : now.includes(s) ? `${s} is in the list already.`
    : now.length >= 6 ? "The list is full. It holds 6 tickers. Remove one first." : "";
  tickerIn.setAttribute("aria-invalid", String(!!bad));
  $("#ticker-err").textContent = bad; // by the field, so it shows where the person looks
  if (bad) return;
  tickerIn.value = "";
  tickerIn.removeAttribute("aria-invalid");
  tickerEdit(tickerAdd as HTMLButtonElement, (t) => void (t.includes(s) || t.push(s)));
}
tickerAdd.addEventListener("click", () => (addTicker(), tickerIn.focus()));
tickerIn.addEventListener("keydown", (e) => e.key === "Enter" && (e.preventDefault(), addTicker()));
tickerIn.addEventListener("input", () => (tickerIn.removeAttribute("aria-invalid"), ($("#ticker-err").textContent = "")));

// The key goes to its own file through Go. The page never shows it, only whether one is set.
const keyIn = $in("#stock-key");
/** setKey saves the stock key, or removes it when `key` is empty, and shows only whether a key is set. */
async function setKey(b: HTMLButtonElement, key: string) {
  b.disabled = true;
  try {
    await Service.setStockKey(key);
    keyIn.value = "";
    keySet = !!key.trim();
    renderViews();
    mark(keyIn, key ? "Saved" : "Removed");
  } catch (e) {
    mark(keyIn, failed(e), true);
  } finally {
    b.disabled = false;
  }
}
$("#key-save").addEventListener("click", (e) => {
  if (!keyIn.value.trim()) return mark(keyIn, "Type the key first.", true);
  void setKey(e.currentTarget as HTMLButtonElement, keyIn.value);
});
$("#key-clear").addEventListener("click", (e) => void setKey(e.currentTarget as HTMLButtonElement, ""));

// Fetch now: each press asks once per ticker, so the button rests for a minute after a press. The button itself says
// so: a badge in the group head is too far from the press to see.
const fetchBtn = $<HTMLButtonElement>("#stocks-fetch"), fetchLabel = fetchBtn.querySelector(".btn__label")!;
let fetchLock = 0;
fetchBtn.addEventListener("click", () => {
  fetchLock = Date.now() + 60_000;
  fetchBtn.disabled = true;
  fetchLabel.textContent = "Asked, wait 1 min";
  setTimeout(() => {
    fetchLabel.textContent = "Fetch now";
    fetchBtn.disabled = !keySet;
  }, 60_000);
  Service.fetchStocks().catch((e) => mark(fetchBtn, msg(e), true));
});

on("#chirp-on", (c, el) => (c.alerts.chirp = el.checked));
on('input[name="gap"]', (c, el) => (c.alerts.gap_min = Number(el.value)));
on('input[name="mode"]', (c, el) => (c.display.mode = el.value));
on("#gap-s", (c, el) => (c.display.refresh_gap_s = el.valueAsNumber));
on("#full-after", (c, el) => (c.display.full_after = el.valueAsNumber));
on("#mask", (c, el) => (c.board.mask_secrets = el.checked));
on('input[name="theme"]', (c, el) => (c.app.theme = el.value));

// Volume restarts the display, so it waits for a yes.
const vol = $in("#vol");
/** volume shows the saved volume `v` and hides Apply. */
function volume(v: number) {
  vol.value = String(v);
  $("#vol-out").textContent = String(v);
  $("#vol-apply").hidden = true;
}
vol.addEventListener("input", () => {
  $("#vol-out").textContent = vol.value;
  $("#vol-apply").hidden = vol.valueAsNumber === cfg.alerts.volume;
});
$("#vol-cancel").addEventListener("click", () => volume(cfg.alerts.volume));
$("#vol-ok").addEventListener("click", async (e) => {
  const ok = e.currentTarget as HTMLButtonElement, v = vol.valueAsNumber;
  ok.disabled = true; // one press, one restart
  try {
    await Service.applyVolume(v);
    cfg.alerts.volume = v;
    volume(v);
    mark(vol, "Saved, display restarts");
  } catch (e) {
    mark(vol, failed(e), true);
  } finally {
    ok.disabled = false;
  }
});

const login = $in("#login");
login.addEventListener("change", async () => {
  const before = !login.checked;
  login.disabled = true;
  try {
    await Service.setOpenAtLogin(login.checked);
    mark(login, "Saved");
  } catch (e) {
    login.checked = before;
    mark(login, failed(e), true);
  } finally {
    login.disabled = false;
  }
});

// Quit waits for the stop frame, up to 45 s.
let quitting = false;
$("#quit").addEventListener("click", async (e) => {
  const b = e.currentTarget as HTMLButtonElement, text = b.querySelector(".btn__label")!;
  b.disabled = true;
  text.replaceChildren("Quitting");
  quitting = true;
  buttons();
  try {
    await Service.quit();
  } catch (e) {
    quitting = false;
    b.disabled = false;
    text.replaceChildren("Quit");
    buttons();
    mark(b, msg(e), true);
  }
});

let copyT = 0;
$("#copy").addEventListener("click", async (e) => {
  const b = e.currentTarget as HTMLButtonElement;
  try {
    await navigator.clipboard.writeText($("#path").textContent ?? "");
    b.textContent = "Copied";
  } catch {
    b.textContent = "Could not copy";
  }
  clearTimeout(copyT);
  copyT = window.setTimeout(() => (b.textContent = "Copy path"), 2500);
});

// ---- start ----

// A status event that comes while the first calls run is newer than their status.
let early: Status | undefined;
const off = events.status.on((s) => (early = s));
let first: Status, cfgErr: string;
try {
  [first, cfg, $("#path").textContent, login.checked, cfgErr, built, keySet] = await Promise.all([
    Service.status(),
    Service.config(),
    Service.configPath(),
    Service.openAtLogin(),
    Service.configError(),
    Service.builtViews(),
    Service.stockKeySet(),
  ]);
  off();
  events.status.on(onStatus);
  fill();
  fit();
  watchScale();
  onStatus(early ?? first);
  if (cfgErr) mark($("#views"), `The settings file has an error: ${cfgErr}. The last good settings show.`, true);
  // the clamp of the alert is measured again once the fonts have loaded
  void document.fonts.ready.then(alertBox);
  // the time texts ("2 h ago", "Since") age with no event
  setInterval(() => (bar(), shown && meta(...shown)), 60_000);
} catch (e) {
  off();
  // no status came, so the block must not say "Starting" for ever
  document.documentElement.dataset.link = "idle";
  $("#st-conn").textContent = "Not connected";
  $("#alert").hidden = false;
  $("#alert-text").textContent = `The window could not start: ${msg(e)}`;
  $("#details").hidden = true;
  $("#retry").hidden = true;
}

// A switch the person turns leaves a short ghost of its old thumb, like a partial refresh.
document.querySelectorAll<HTMLInputElement>(".switch input").forEach((i) =>
  i.addEventListener("change", () => {
    const t = i.nextElementSibling as HTMLElement;
    t.removeAttribute("data-ghost");
    void t.offsetWidth; // start the animation again on a fast second turn
    t.setAttribute("data-ghost", "");
  }),
);
