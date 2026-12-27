// The settings form: each change saves the config file through Go, and a mark by the changed control says the result.
import { Service, type Config, type Status } from "./mygo";
import { $, $in, failed, msg, say, LOOP_WAIT_MS } from "./dom";
import { flash, grip, sortable, held, slide } from "./reorder";
import { keepTab } from "./sections";

const NAMES: Record<string, string> = {
  agents: "Agents",
  contributions: "Contributions",
  repos: "Repositories",
  stocks: "Stocks",
  mashup: "Mashup 2 x 2",
};
const FOUR = ["agents", "contributions", "repos", "stocks"]; // the views a mashup can show
const CORNERS = ["Top left", "Top right", "Bottom left", "Bottom right"]; // the mashup quadrants, as data-q counts them
const ICONS: Record<string, string> = { agents: "i-agents", contributions: "i-contrib", repos: "i-branch", stocks: "i-chart", mashup: "i-quad" };
const TICKER = /^[A-Z0-9][A-Z0-9.-]{0,19}$/; // the same rule as config.Parse

let cfg: Config;
let cfgErr = ""; // the error of the settings file, until it is good
let built: string[] = []; // the views that this program can show
let keySet = false;
let current = ""; // the current view of the loop: the display can still show the one before it, or none

// ---- save ----

let chain: Promise<void> = Promise.resolve();
/** queue runs `job` after the jobs before it. A job that fails does not stop the jobs after it. */
const queue = (job: () => Promise<void>) => (chain = chain.then(job).catch((e) => console.error(e)));

/**
 * Spot is where the result of a change shows: the live region of its group for a screen reader, the visible tag, the
 * row that an error goes under, and the end of the label line (px from the group corner) where a good result shows.
 */
type Spot = { live: HTMLElement; tag: HTMLElement; row: Element; x: number; y: number; ctl: HTMLElement };

/**
 * spotOf gives the {@link Spot} of control `el`. Its line is its switch, its row in a list, its legend or its label.
 * Read it before a save: the save can draw the row of `el` again.
 */
function spotOf(el: Element): Spot {
  // Step 1: the live region and the visible tag of the group
  const g = el.closest<HTMLElement>(".group")!, live = g.querySelector<HTMLElement>(".saved")!;
  let tag = g.querySelector<HTMLElement>(".tag");
  if (!tag) {
    tag = g.appendChild(document.createElement("p"));
    tag.className = "tag";
    tag.innerHTML = '<span aria-hidden="true"></span>'; // the live region says it
  }
  // Step 2: the end of the text of the label line
  const labels = [...((el as HTMLInputElement).labels ?? [])].filter((l) => !l.matches(".sr"));
  const line = el.closest(".switch, .check") ?? el.closest("li")?.querySelector(".check, .tickers__sym")
    ?? el.closest("fieldset")?.querySelector("legend") ?? labels[0] ?? el.closest(".field")?.querySelector(":scope > .field__label") ?? el;
  const r = document.createRange();
  r.selectNodeContents(line);
  const a = r.getBoundingClientRect(), b = g.getBoundingClientRect();
  const row = el.closest(".pair") ?? el.closest(".unit, .switch, .cells, .quads, .views, .adder, .vol, .row") ?? el;
  return { live, tag, row, x: a.right - b.left, y: a.top - b.top + a.height / 2, ctl: el as HTMLElement };
}

/** counted queues `job` as a change of the person: a hand edit waits until no such change is left. */
function counted(job: () => Promise<unknown>) {
  pending++;
  return queue(async () => {
    try {
      await job();
    } finally {
      pending--;
    }
  });
}

/** idOf names the control `el` for the mark: the mark keeps the error of one control until that control saves. */
const idOf = (el: Element) => el.id || (el as HTMLElement).dataset.key || el.getAttribute("name") || "";

/**
 * mark shows `text` as the result of a change of control `at` (or at its {@link Spot}): at the end of its label line
 * for a good result, which fades, and under its row for an error. The error stays until the next result of its own
 * control: a good result of another control does not show then. The live region of the group says the text.
 * @param retry - when given, the error offers a Retry button that runs it
 */
export function mark(at: Element | Spot, text: string, error = false, retry?: () => void) {
  // Step 1: the live region; an empty one first, so the same text is read again
  const { live, tag, row, x, y, ctl } = at instanceof Element ? spotOf(at) : at, by = idOf(ctl);
  const otherError = live.dataset.tone === "error" && live.dataset.by !== by;
  if (otherError && !error) return;
  live.textContent = "";
  live.dataset.tone = tag.dataset.tone = error ? "error" : "";
  live.dataset.by = error ? by : "";
  setTimeout(() => (live.textContent = text), 30);
  // a region in a hidden pane is not read (WCAG 4.1.3): the status line of the page says it then
  if (live.closest("[hidden]")) say(text);
  // Step 2: the visible tag, with Retry; a Retry that stays keeps the focus
  tag.firstElementChild!.textContent = text;
  let b = tag.querySelector("button");
  if (retry) {
    b ??= tag.appendChild(Object.assign(document.createElement("button"), { type: "button", className: "link", textContent: "Retry" }));
    b.setAttribute("aria-describedby", live.id);
    b.onclick = retry;
  } else {
    if (b && b === document.activeElement) again(ctl).focus(); // a Retry that worked goes: the focus stays on the page
    b?.remove();
  }
  // Step 3: an error goes under its row; a good result lies over the sheet after its label, inside the group. A move
  // in the DOM drops the focus of Retry, so the tag moves only when it is not in place.
  if (error) {
    if (row.nextElementSibling !== tag) row.after(tag);
    tag.style.left = tag.style.top = "";
  } else {
    const g = live.closest<HTMLElement>(".group")!;
    if (tag.parentElement !== g) g.append(tag);
    tag.style.top = `${y}px`;
    tag.style.left = `${Math.max(0, Math.min(x + 8, g.clientWidth - tag.offsetWidth))}px`;
  }
  tag.toggleAttribute("data-on", true);
  clearTimeout(Number(tag.dataset.t));
  if (!error) tag.dataset.t = String(setTimeout(() => tag.removeAttribute("data-on"), 1800));
}

/** clear takes the error of control `el` away, when its group shows that error and not the one of another control. */
function clear(el: Element) {
  const { live, tag } = spotOf(el);
  if (live.dataset.by !== idOf(el)) return;
  live.textContent = live.dataset.tone = live.dataset.by = ""; // a tone that stays would hide each later Saved
  tag.removeAttribute("data-on");
}

/** fileError shows on the Views pane why the settings file takes no change, or takes the old text away when `e` is "". */
function fileError(e: string) {
  const newer = e.includes("newer stillboard"); // config.NewerText: the file is good
  if (newer) mark(viewList, "A newer stillboard made the settings file. This version reads it but does not change it.", true);
  else if (e) mark(viewList, `The settings file has an error: ${e}. The file takes no change until it is good.`, true);
  else if (cfgErr) clear(viewList);
  cfgErr = e;
}

/** refuse shows on the error line of field `el` why its value was not taken. */
function refuse(el: Element, text: string) {
  el.setAttribute("aria-invalid", "true");
  $(`#${el.id}-err`).textContent = text;
}
/** accept takes the error of {@link refuse} away: field `el` holds a good value again. */
function accept(el: Element) {
  if (!el.hasAttribute("aria-invalid")) return;
  el.removeAttribute("aria-invalid");
  $(`#${el.id}-err`).textContent = "";
}

/** keeps says whether the field `el` keeps its text: it has the focus, or `own` and it holds a refused value. */
const keeps = (el: HTMLInputElement, own: boolean) => el === document.activeElement || (own && !el.validity.valid);
/** put writes the config value `v` into field `el`, unless the field {@link keeps} its text. */
function put(el: HTMLInputElement, v: string | number, own: boolean) {
  if (keeps(el, own)) return;
  el.value = String(v);
  accept(el);
}

/**
 * fill puts the config values into the settings controls. A field that {@link keeps} its text is not drawn. `own`
 * is the draw after a save of this window: what the person has not saved stays, also a volume that is not applied.
 */
function fill(own = false) {
  renderViews(own);
  $in("#chirp-on").checked = cfg.alerts.chirp;
  document.querySelectorAll<HTMLInputElement>('input[name="gap"]').forEach((r) => (r.checked = Number(r.value) === cfg.alerts.gap_min));
  if (own && !$("#vol-apply").hidden) volCost(); // the chirp can differ now, and the cost names what Apply does
  else volume(cfg.alerts.volume);
  document.querySelectorAll<HTMLInputElement>('input[name="mode"]').forEach((r) => (r.checked = r.value === cfg.display.mode));
  if (!keeps(gapIn, own)) gapShow(cfg.display.refresh_gap_s); // the unit stays too: it gives the text its meaning
  put($in("#full-after"), cfg.display.full_after, own);
  $in("#mask").checked = cfg.board.mask_secrets;
  document.querySelectorAll<HTMLInputElement>('input[name="theme"]').forEach((r) => (r.checked = r.value === cfg.app.theme));
}

let pending = 0; // the saves that wait or run
let rev = ""; // the revision of config.json that this window knows: a status with another one is a hand edit

/**
 * write reads the config, applies `change` and saves it. When the file changed between the read and the save, Go
 * refuses and write starts again from a new read, so a hand edit and a volume are kept. The last save that waits
 * draws what it wrote.
 */
async function write(change: (c: Config) => void) {
  for (let n = 0; ; n++) {
    const at = await Service.configRev(); // before the read: a change in between only makes the save refuse
    const next = await Service.config();
    change(next);
    try {
      await Service.saveConfig(next, at);
      rev = await Service.configRev();
      cfg = await Service.config().catch(() => next); // as Go keeps it: with no view on, Go turns Agents on
      if (pending === 1) fill(true); // rev names this file now, so no status draws a hand edit that it holds
      return;
    } catch (e) {
      if (n >= 3 || !/file changed/.test(msg(e))) throw e;
    }
  }
}

/**
 * save writes the config with one change. Saves run one after another, and each reads the file again,
 * so a hand edit and an earlier save are kept. A failure puts the controls back and says what broke.
 * `done` is the text of a good result.
 */
function save(el: HTMLInputElement | HTMLButtonElement | HTMLSelectElement, change: (c: Config) => void, done = "Saved") {
  // Step 1: check the field
  if (!el.checkValidity()) {
    const i = el as HTMLInputElement;
    return refuse(i, i.dataset.invalid ?? `Use a whole number from ${i.min} to ${i.max}.`);
  }
  accept(el);
  // Step 2: save after the saves before it. A press can draw its row again, so `el` can be gone when the save ends.
  const at = spotOf(el);
  counted(async () => {
    try {
      await write(change);
      fileError(""); // Go saves only to a good file
      mark(at, done);
    } catch (e) {
      cfg = await Service.config().catch(() => cfg);
      if (pending === 1) fill(); // a newer change of the person is not put back
      mark(at, failed(e), true, () => save(again(el) as typeof el, change, done));
    }
  });
}

/**
 * byKeys orders items as `keys` names them. An item that `keys` does not name (a hand edit since the list was
 * drawn) goes after them and keeps its place, so a reorder never drops it. Array.sort is stable.
 */
const byKeys = <T,>(keys: string[], key: (x: T) => string) => (a: T, b: T) => {
  const rank = (x: T) => { const i = keys.indexOf(key(x)); return i < 0 ? keys.length : i; };
  return rank(a) - rank(b);
};

/** on saves the change of each control that matches `sel` through {@link save}. The change sees the control as it was. */
const on = (sel: string, change: (c: Config, v: Pick<HTMLInputElement, "checked" | "value" | "valueAsNumber">) => void) =>
  document.querySelectorAll<HTMLInputElement>(sel).forEach((el) =>
    el.addEventListener("change", () => {
      const v = { checked: el.checked, value: el.value, valueAsNumber: el.valueAsNumber };
      save(el, (c) => change(c, v));
    }),
  );

// ---- views ----

const viewList = $("#view-list");

/** view gives the view `name` of config `c`. Parse keeps every view in the config. */
const view = (c: Config, name: string) => c.views.find((x) => x.name === name)!;

/**
 * keyed finds the enabled control with data-key `key` in `list`, else an enabled control of the same row.
 * The row is the key less its last part: "BRK-B-rm" is in row "BRK-B" (a ticker can hold a hyphen).
 */
const keyed = (list: HTMLElement, key: string) =>
  list.querySelector<HTMLElement>(`[data-key="${CSS.escape(key)}"]:not(:disabled, [hidden])`) ??
  list.querySelector<HTMLElement>(`[data-key^="${CSS.escape(key.slice(0, key.lastIndexOf("-")))}-"]:not(:disabled, [hidden])`);

/** again gives control `el`, or the control with its data-key in the row that a draw put in its place. */
const again = (el: HTMLElement) => (el.isConnected || !el.dataset.key ? el : (keyed(document.body, el.dataset.key) ?? el));

/**
 * renderViews shows the views in their config order (grip, on or off, Show) and the settings of each view. It waits
 * while a grip is pressed: see {@link held}. `own` is as in {@link fill}.
 */
function renderViews(own = false) {
  if (held(viewList, () => renderViews(own))) return;
  // Step 1: one row per view; the focus stays on its control
  const key = (document.activeElement as HTMLElement | null)?.dataset.key;
  viewList.replaceChildren(
    ...cfg.views.map((v) => {
      const li = document.createElement("li");
      const name = NAMES[v.name] ?? v.name, has = built.includes(v.name), shown = current === v.name;
      // static markup only: names go in through dataset and textContent, never through HTML
      li.innerHTML = `<label class="check"><input type="checkbox"><svg class="ico" aria-hidden="true"><use></use></svg><span></span></label>
        <span class="views__acts"><button class="link" type="button"></button><span class="views__note"></span></span>`;
      li.append(grip(v.name, name)); // the box comes first: the grip never touches it
      const box = li.querySelector("input")!, show = li.querySelector<HTMLButtonElement>(".views__acts button")!;
      box.dataset.key = `${v.name}-on`;
      show.dataset.key = `${v.name}-show`;
      li.querySelector(".check span")!.textContent = name;
      li.querySelector(".check use")!.setAttribute("href", `#${ICONS[v.name] ?? "i-views"}`);
      const note = li.querySelector<HTMLElement>(".views__note")!;
      note.textContent = !has ? "Not built yet" : shown ? "Current view" : ""; // set at the press of Show, before a send
      note.toggleAttribute("data-on", has && shown); // a state with a shape, as the board marks one
      note.id = `${v.name}-note`;
      box.setAttribute("aria-describedby", note.id); // Tab to the box says the state; an empty note says nothing
      box.checked = v.on && has;
      box.disabled = !has;
      box.addEventListener("change", () => {
        const now = box.checked, last = !now && !cfg.views.some((x) => x.on && x.name !== v.name);
        save(box, (c) => (view(c, v.name).on = now), last ? "Saved. Agents is on: one view must be on." : undefined);
      });
      show.hidden = !v.on || !has || shown;
      /** free makes Show ready for a press. */
      const free = () => {
        show.textContent = "Show";
        show.setAttribute("aria-label", `Show ${name} now`);
        show.removeAttribute("aria-disabled");
      };
      free();
      // The display takes seconds: the press shows at once that it was heard. aria-disabled keeps the focus on the button.
      show.addEventListener("click", () => {
        if (show.getAttribute("aria-disabled")) return;
        if (!cfgErr) clear(viewList); // the error of an earlier press
        show.textContent = "Showing";
        show.setAttribute("aria-label", `Showing ${name}`);
        show.setAttribute("aria-disabled", "true");
        // a new view draws the list again; none comes when the loop is stuck or the tray goes back to the old view
        Service.showView(v.name).then(() => setTimeout(free, LOOP_WAIT_MS), (e) => (free(), mark(viewList, msg(e), true)));
      });
      return li;
    }),
  );
  if (key) keyed(viewList, key)?.focus();
  // Step 2: the settings of each built view; a field keeps what the person types
  for (const id of ["repos", "mashup"]) $(`#${id}`).hidden = !built.includes(id);
  $("#t-stocks").hidden = !built.includes("stocks"); // a hidden pane is one that is not selected: its tab hides
  keepTab();
  const stocks = cfg.views.find((v) => v.name === "stocks");
  const repos = cfg.views.find((v) => v.name === "repos");
  $in("#repos-private").checked = !!repos?.private;
  put($in("#repos-days"), repos?.active_days ?? 30, own);
  const show = cfg.views.find((v) => v.name === "mashup")?.show ?? FOUR;
  document.querySelectorAll<HTMLSelectElement>("#mashup select").forEach((s, q) => {
    if (!s.options.length) s.replaceChildren(...FOUR.map((n) => new Option(NAMES[n]!, n)));
    s.value = show[q]!;
  });
  put($in("#fetch-at"), stocks?.fetch_at ?? "06:00", own);
  renderTickers(stocks?.tickers ?? []);
  // Step 3: the stock key and Fetch now
  $("#key-state").textContent = keySet ? "Key set" : "No key";
  $("#key-clear").hidden = !keySet;
  fetchLock();
}

sortable(viewList, (keys, b) => save(b, (c) => c.views.sort(byKeys(keys, (v) => v.name))));

on("#repos-private", (c, el) => (view(c, "repos").private = el.checked));
on("#repos-days", (c, el) => (view(c, "repos").active_days = Number(el.value)));
on("#fetch-at", (c, el) => (view(c, "stocks").fetch_at = el.value));
document.querySelectorAll<HTMLSelectElement>("#mashup select").forEach((s) =>
  s.addEventListener("change", () => {
    const pick = s.value, q = Number(s.dataset.q);
    // a view that shows elsewhere swaps with the one here: the result names the other quadrant, which gets the ring
    const was = view(cfg, "mashup").show ?? FOUR, j = was.indexOf(pick), moved = was[q]!, swap = j >= 0 && j !== q;
    save(s, (c) => {
      const m = view(c, "mashup"), show = [...(m.show ?? FOUR)], k = show.indexOf(pick);
      if (k >= 0) show[k] = show[q]!; // the view leaves its old quadrant: the two swap
      show[q] = pick;
      m.show = show;
    }, swap ? `Saved. ${NAMES[moved]} moved to ${CORNERS[j]}.` : undefined);
    if (swap) queue(async () => void (view(cfg, "mashup").show?.[j] === moved && flash($(`#mashup select[data-q="${j}"]`))));
  }),
);

// ---- tickers: the order of the list is the order of the tiles ----

const tickerList = $("#tickers"), tickerIn = $in("#ticker-new"), tickerAdd = $<HTMLButtonElement>("#ticker-add");
let focusNext = ""; // the control that takes the focus at the next render

/** renderTickers shows one row per symbol, after a press on a grip ends ({@link held}). A moved row slides from its old place. */
function renderTickers(list: string[]) {
  if (held(tickerList, () => renderTickers(list))) return;
  // Step 1: one row per symbol
  const key = focusNext || (tickerList.contains(document.activeElement) ? (document.activeElement as HTMLElement).dataset.key : "");
  focusNext = "";
  const before = new Map([...tickerList.children].map((li) => [(li as HTMLElement).dataset.sym, li.getBoundingClientRect().top]));
  tickerList.replaceChildren(
    ...list.map((s, i) => {
      const li = document.createElement("li");
      li.dataset.sym = s;
      li.innerHTML = `<span class="tickers__sym"></span>
        <span class="views__acts"><button class="icon-btn" type="button"><svg class="ico" aria-hidden="true"><use href="#i-trash"/></svg></button></span>`;
      li.append(grip(s, s));
      li.querySelector(".tickers__sym")!.textContent = s;
      const rm = li.querySelector<HTMLButtonElement>(".views__acts button")!;
      rm.dataset.key = `${s}-rm`;
      rm.setAttribute("aria-label", `Remove ${s}`);
      rm.title = `Remove ${s}`;
      rm.addEventListener("click", () => {
        focusNext = `${list[i + 1] ?? list[i - 1] ?? ""}-rm`; // the next Remove, else the one before, else the Add field
        tickerEdit(rm, (t) => t.splice(Math.max(t.indexOf(s), 0), t.indexOf(s) < 0 ? 0 : 1));
      });
      return li;
    }),
  );
  if (key) (keyed(tickerList, key) ?? (key.endsWith("-rm") ? tickerIn : null))?.focus();
  // Step 2: slide each moved row from its old place; a new row has none
  const rs = [...tickerList.children] as HTMLElement[];
  slide(rs, new Map(rs.map((li) => [li, before.get(li.dataset.sym) ?? li.getBoundingClientRect().top])));
}

/** tickerEdit changes the list at once, then saves it. The save reads the file again, so a failure puts the list back. */
function tickerEdit(el: HTMLButtonElement | HTMLInputElement, change: (t: string[]) => void) {
  const mine = view(cfg, "stocks");
  mine.tickers = [...(mine.tickers ?? [])];
  change(mine.tickers);
  save(el, (c) => {
    const v = view(c, "stocks");
    v.tickers = [...(v.tickers ?? [])];
    change(v.tickers);
  });
  renderTickers(mine.tickers); // after save: this removes `el`
}

// The sort works on the list of the file: a ticker that a hand edit added since the list was drawn stays.
sortable(tickerList, (keys, b) => tickerEdit(b, (t) => void t.sort(byKeys(keys, (x) => x))));

/** addTicker checks the typed symbol as config.Parse does, and adds it or says what is wrong next to the field. */
function addTicker() {
  const s = tickerIn.value.trim().toUpperCase(), now = view(cfg, "stocks").tickers ?? [];
  const bad = !s ? "Type a symbol first."
    : !TICKER.test(s) ? `"${s}" is not a symbol. Use capital letters, digits, "." and "-", up to 20 characters.`
    : now.includes(s) ? `${s} is in the list already.`
    : now.length >= 6 ? "The list is full. It holds 6 tickers. Remove one first." : "";
  if (bad) return refuse(tickerIn, bad);
  tickerIn.value = "";
  accept(tickerIn);
  tickerEdit(tickerAdd, (t) => void (t.includes(s) || t.push(s)));
}
tickerAdd.addEventListener("click", () => (addTicker(), tickerIn.focus()));
tickerIn.addEventListener("keydown", (e) => e.key === "Enter" && (e.preventDefault(), addTicker()));
tickerIn.addEventListener("input", () => accept(tickerIn));

// ---- stock key and Fetch now ----

// The key goes to its own file through Go. The page never shows it, only whether one is set.
const keyIn = $in("#stock-key");
/** setKey saves the stock key, or removes it when `key` is empty, and shows only whether a key is set. */
async function setKey(b: HTMLButtonElement, key: string) {
  if (b.hasAttribute("aria-disabled")) return;
  b.setAttribute("aria-disabled", "true"); // the button keeps the focus while it waits
  try {
    await Service.setStockKey(key);
    keyIn.value = "";
    keySet = !!key.trim();
    renderViews(true);
    if (!fetchWhy.textContent) asked(); // Go fetches with a new key by itself
    mark(keyIn, key ? "Saved" : "Removed");
  } catch (e) {
    mark(keyIn, failed(e), true);
  } finally {
    b.removeAttribute("aria-disabled");
  }
}
$("#key-save").addEventListener("click", (e) => {
  if (!keyIn.value.trim()) return mark(keyIn, "Type the key first.");
  void setKey(e.currentTarget as HTMLButtonElement, keyIn.value);
});
const keyClear = $<HTMLButtonElement>("#key-clear");
keyClear.addEventListener("click", () => {
  const ask = Object.assign(document.createElement("span"), { className: "ask", role: "group", ariaLabel: "Remove the key?" });
  ask.innerHTML = `<span>Remove the key?</span><button class="btn btn--small" type="button">Remove</button><button class="link" type="button">Cancel</button>`;
  const [yes, no] = ask.querySelectorAll("button");
  /** done ends the question and gives the focus back: to Remove key (`back`), else to the key field. */
  const done = (back: boolean) => {
    ask.remove();
    (back ? keyClear : keyIn).focus();
  };
  yes!.addEventListener("click", async () => !yes!.hasAttribute("aria-disabled") && (await setKey(yes!, ""), done(false)));
  no!.addEventListener("click", () => done(true));
  ask.addEventListener("keydown", (e) => e.key === "Escape" && done(true));
  keyClear.after(ask); // app.css hides Remove key beside its question, also when a draw of the views shows it
  no!.focus(); // the safe answer first
});

// Each fetch asks once per ticker, so the button rests for a minute after it and says so.
const fetchBtn = $<HTMLButtonElement>("#stocks-fetch"), fetchLabel = fetchBtn.querySelector<HTMLElement>(".btn__label")!;
const fetchText = fetchLabel.textContent!, waitText = fetchLabel.dataset.wide!; // both from the markup
const fetchWhy = $("#fetch-why");
let rest = 0; // the timer of the rest, 0 when none runs
/**
 * fetchLock locks Fetch now while it rests, or while Go would ask nothing, and says why. Go fetches only for a view that
 * runs: Stocks is on, or an on mashup shows it. A locked button keeps the focus: a hand edit can lock it at any time.
 */
function fetchLock() {
  const stocks = view(cfg, "stocks"), mashup = view(cfg, "mashup");
  const inMashup = mashup.on && !!mashup.show?.includes("stocks"), runs = stocks.on || inMashup;
  fetchWhy.textContent = !keySet ? "Add a stock key to fetch."
    : !stocks.tickers?.length ? "Add a ticker to fetch."
    : !runs ? "Turn on Stocks in the Views tab to fetch." : "";
  fetchLabel.textContent = rest ? waitText : fetchText;
  if (rest || fetchWhy.textContent) fetchBtn.setAttribute("aria-disabled", "true");
  else fetchBtn.removeAttribute("aria-disabled");
}
/** asked starts the rest: Go asks for each ticker now. */
function asked() {
  clearTimeout(rest);
  rest = window.setTimeout(() => ((rest = 0), fetchLock()), 60_000);
  fetchLock();
}
fetchBtn.addEventListener("click", async () => {
  if (fetchBtn.hasAttribute("aria-disabled")) return;
  clear(fetchBtn);
  fetchBtn.setAttribute("aria-disabled", "true"); // a second press waits for the answer
  try {
    await Service.fetchStocks();
    asked();
  } catch (e) {
    fetchLock();
    mark(fetchBtn, msg(e), true);
  }
});

// ---- alerts, display, app ----

on("#chirp-on", (c, el) => (c.alerts.chirp = el.checked));
on('input[name="gap"]', (c, el) => (c.alerts.gap_min = Number(el.value)));
on('input[name="mode"]', (c, el) => (c.display.mode = el.value));

// The refresh gap shows in seconds or minutes. The config keeps seconds; minutes start when the gap is whole minutes.
const gapIn = $in("#gap-s"), gapUnits = [...document.querySelectorAll<HTMLInputElement>('input[name="gap-unit"]')];
let gapPicked = false;
/** gapUnit gives the seconds in one step of the picked unit: 1 or 60. */
const gapUnit = () => Number(gapUnits.find((r) => r.checked)?.value ?? 1);
/** gapShow shows `secs` in the picked unit, with the range of that unit. */
function gapShow(secs: number) {
  const whole = secs >= 60 && secs % 60 === 0 ? "60" : "1";
  if (!gapPicked) for (const r of gapUnits) r.checked = r.value === whole;
  const u = gapUnit(), max = 3600 / u, word = u === 1 ? "seconds" : "minutes";
  Object.assign(gapIn, { max: String(max), step: u === 1 ? "1" : "any" });
  gapIn.dataset.invalid = `Use a number from 0 to ${max} ${word}.`;
  $("#gap-range").textContent = `From 0 to ${max} ${word}.`;
  gapIn.value = String(+(secs / u).toFixed(2));
  accept(gapIn);
}
for (const r of gapUnits)
  r.addEventListener("change", () => {
    const oldUnit = r.value === "1" ? 60 : 1;
    const secs = gapIn.checkValidity() ? Math.round(gapIn.valueAsNumber * oldUnit) : cfg.display.refresh_gap_s;
    gapPicked = true;
    gapShow(secs); // the same time in the new unit: nothing to save, but the number in the field is another one
    say(`The wait is ${gapIn.value} ${r.labels![0]!.textContent}`);
  });
gapIn.addEventListener("change", () => {
  const secs = Math.round(gapIn.valueAsNumber * gapUnit()); // the unit of now: a Retry can come after a new unit
  save(gapIn, (c) => {
    gapPicked = true; // the typed number is in this unit: no later draw changes the unit
    c.display.refresh_gap_s = secs;
  });
});
on("#full-after", (c, el) => (c.display.full_after = el.valueAsNumber));
on("#mask", (c, el) => (c.board.mask_secrets = el.checked));
on('input[name="theme"]', (c, el) => (c.app.theme = el.value));

// Volume restarts the display, so it waits for a yes.
const vol = $in("#vol");
/** volume shows the saved volume `v` and hides Apply. */
function volume(v: number) {
  if ($("#vol-apply").contains(document.activeElement)) vol.focus(); // its row hides: the focus stays on the volume
  vol.value = String(v);
  $("#vol-out").textContent = String(v);
  $("#vol-apply").hidden = true;
}
const volOk = $<HTMLButtonElement>("#vol-ok"), volOnly = $<HTMLButtonElement>("#vol-only"), chirpOn = $in("#chirp-on");
const volBtns = document.querySelectorAll("#vol-apply button"); // Apply, Apply only and Cancel lock together
/** volCost says what Apply does before the press: it restarts the display, and with the chirp off it can turn it on. */
function volCost() {
  const off = !chirpOn.checked;
  $("#vol-cost").textContent = "Not applied yet. " + (off
    ? `The chirp is off. "Turn on and apply" turns it on at ${vol.value} and restarts the display.`
    : `Apply restarts the display with volume ${vol.value}.`);
  volOk.querySelector(".btn__label")!.textContent = off ? "Turn on and apply" : "Apply and restart";
  volOnly.hidden = !off;
}
vol.addEventListener("input", () => {
  const row = $("#vol-apply"), hid = row.hidden;
  $("#vol-out").textContent = vol.value;
  row.hidden = vol.valueAsNumber === cfg.alerts.volume;
  volCost();
  if (hid && !row.hidden) say($("#vol-cost").textContent!); // once: the slider says each later value by itself
});
chirpOn.addEventListener("change", volCost);
$("#vol-cancel").addEventListener("click", () => {
  if (volOk.hasAttribute("aria-disabled")) return; // the display can still take the volume
  volume(cfg.alerts.volume);
  // the error of an Apply goes with its change: no Retry is left that restarts the display for nothing
  if (spotOf(vol).live.dataset.by === "vol") mark(vol, "Cancelled");
});
// Apply is done when the display has taken the volume: the status says Busy "volume", then the result.
let applying: { busy: boolean; end: (err: string) => void } | null = null;
/** applyVolume sends the volume to the display and waits until the display took it. With `chirp`, it turns the chirp on first. */
async function applyVolume(chirp: boolean) {
  // Step 1: one press, one restart; the chirp save goes first in the queue. The buttons stay focusable while it runs.
  if (volOk.hasAttribute("aria-disabled")) return;
  const v = vol.valueAsNumber, old = cfg.alerts.volume; // before the chirp save: it reads the file, which Go may change
  for (const b of volBtns) b.setAttribute("aria-disabled", "true");
  volOk.dataset.state = ""; // the running look of main.ts
  if (chirp && !chirpOn.checked) {
    chirpOn.checked = true; // no change event: the cost line and the button label follow by hand
    volCost();
    save(chirpOn, (c) => (c.alerts.chirp = true));
  }
  // Step 2: wait for the result in the status (see settingsStatus)
  const silent = "the display did not answer"; // it may still take the volume: the file keeps it
  let refused = false, restored = Promise.resolve();
  try {
    const result = new Promise<string>((end) => {
      applying = { busy: false, end };
      setTimeout(() => end(silent), LOOP_WAIT_MS);
    });
    await Service.applyVolume(v);
    const err = await result;
    refused = !!err && err !== silent;
    if (err) throw new Error(err);
    cfg.alerts.volume = v;
    volume(v);
    mark(vol, "Saved, display restarts");
  } catch (e) {
    // Step 3: Go wrote the volume to the file before the display refused it. The file gets back the volume that
    // the display has, in the save queue, so no status shows the new value as applied. Apply stays.
    if (refused) {
      restored = counted(() => write((c) => (c.alerts.volume = old)));
    }
    mark(vol, failed(e), true, () => void applyVolume(false));
  } finally {
    applying = null;
    await restored; // Apply waits for the restore: a new press must not race it
    for (const b of volBtns) b.removeAttribute("aria-disabled");
    delete volOk.dataset.state;
  }
}
volOk.addEventListener("click", () => void applyVolume(true));
volOnly.addEventListener("click", () => void applyVolume(false));

let late: Status | null = null; // a hand edit that waits for the focus to leave a field
addEventListener("focusout", () => setTimeout(() => late && void settingsStatus(late))); // after the focus moved on
/**
 * settingsStatus takes a status: it ends an Apply of the volume, and reads the settings again after a hand edit. A
 * hand edit waits (`late`) while a save runs or the focus is in a field, then draws through {@link fill}.
 */
export async function settingsStatus(s: Status) {
  if (applying && s.Busy === "volume") applying.busy = true;
  else if (applying?.busy) applying.end(s.Error || s.Refused);
  if (!s.ConfigRev || s.ConfigRev === rev) return;
  // A field that takes typing or a drag keeps what the person does; a checkbox or radio has nothing half done.
  const typing = document.activeElement?.matches("input:not([type=checkbox], [type=radio]), select");
  if (pending || applying || typing) return void (late = s);
  late = null;
  // A status that waited (late) can carry a rev older than the window's own last write: ask for the rev of now.
  const now = await Service.configRev().catch(() => s.ConfigRev);
  if (now === rev) return;
  rev = now;
  cfg = await Service.config().catch(() => cfg);
  fill();
  fileError(await Service.configError()); // the hand edit can break the file or correct it
}

const login = $in("#login");
// the switch keeps the focus while Go answers; a press in that time changes nothing
login.addEventListener("click", (e) => login.hasAttribute("aria-disabled") && e.preventDefault());
login.addEventListener("change", async () => {
  const before = !login.checked;
  login.setAttribute("aria-disabled", "true");
  try {
    await Service.setOpenAtLogin(login.checked);
    mark(login, "Saved");
  } catch (e) {
    login.checked = before;
    mark(login, failed(e), true);
  } finally {
    login.removeAttribute("aria-disabled");
  }
});

let copyT = 0;
$("#copy").addEventListener("click", async (e) => {
  const text = (e.currentTarget as HTMLButtonElement).querySelector(".btn__label")!; // the icon stays
  try {
    await navigator.clipboard.writeText($("#path").textContent ?? "");
    text.textContent = "Copied";
  } catch {
    text.textContent = "Could not copy";
  }
  clearTimeout(copyT);
  copyT = window.setTimeout(() => (text.textContent = "Copy path"), 2500);
});

// ---- start ----

/** startSettings fills the form from the first answers of Go and shows an error of the settings file. */
export function startSettings(first: { cfg: Config; path: string; login: boolean; cfgErr: string; built: string[]; keySet: boolean; rev: string }) {
  ({ cfg, built, keySet, rev } = first);
  $(".settings").inert = false;
  $("#path").textContent = first.path;
  login.checked = first.login;
  fill();
  fileError(first.cfgErr);
}

/** viewMoved marks view `name` as the current view in the views list. */
export function viewMoved(name: string) {
  current = name;
  renderViews(true);
}

// Until the first answer of Go, the views list shows its rows in the default order, so the form keeps its size
// when the real config comes. The form is inert until then: no save can use these rows.
cfg = { views: Object.keys(NAMES).map((name) => ({ name, on: name === "agents" })) } as Config;
built = Object.keys(NAMES);
current = "agents";
renderViews();
