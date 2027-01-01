// The stillboard window: the state rail, the alert and the actions; preview.ts and settings.ts do the rest.
import { Service, events, type Status } from "./mygo";
import { $, msg, say, LOOP_WAIT_MS } from "./dom";
import { ageMeta, fit, showFrame, watchScale } from "./preview";
import { mark, settingsStatus, startSettings, viewMoved } from "./settings";
import { startSections } from "./sections";

startSections(); // before the first paint, so the layout does not shift

const H = 3_600_000;
const LINK: Record<string, string> = {
  idle: "Not connected",
  connecting: "Connecting",
  connected: "Connected",
  not_found: "Not found",
  failed: "Failed",
};
const MODE: Record<string, string> = { per_update: "Per update", held: "Held link" };

let st: Status;
let lost = false; // the last link fault is not yet followed by a connect

// ---- state rail ----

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
  const batt = $("#st-batt"), age = Date.now() - st.BatteryAt;
  // a reading older than 1 hour shows its age
  const v = (st.BatteryMV / 1000).toFixed(2) + " V" + (st.BatteryAt && age > H ? `, ${Math.floor(age / H)} h ago` : "");
  if (!st.BatteryMV) batt.textContent = "No reading";
  else if (st.BatteryPct < 0) batt.textContent = v;
  else batt.innerHTML = `${st.BatteryPct}%${st.BatteryPct < 10 ? ' <span class="low">Low</span>' : ""} <span class="sub">${v}</span>`;
  $("#st-mode").textContent = MODE[st.Mode] ?? st.Mode;
}

// The address is personal data: the window asks Go for it only after a press of the eye button.
const eye = $<HTMLButtonElement>("#eye"), addr = $("#st-addr");
let addrN = 0; // a late answer must not show an address that the person hid
/** hideAddr hides the address and drops an answer that is still on its way. */
function hideAddr() {
  addrN++;
  addr.hidden = true;
  addr.textContent = "";
  eye.setAttribute("aria-pressed", "false");
}
eye.addEventListener("click", async () => {
  if (eye.getAttribute("aria-pressed") === "true") return hideAddr();
  eye.setAttribute("aria-pressed", "true"); // its name stays "Show the address" (APG toggle button)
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

let alertText = ""; // the message in the alert, without the detail

/**
 * alertBox shows the call error or the link error, with Details for an error text or a cut call error, and Try again
 * for a link error. The live alert is the text alone. A try of the loop hides and shows Try again, which is outside it,
 * and keeps the text, so a screen reader says nothing new and Details stays open.
 */
function alertBox() {
  // the ResizeObserver can call this before the first status; onStatus calls it again
  if (!st) return;
  const text = callErr || st.Error;
  const box = $("#alert-text"), more = $("#details"), retry = $("#retry");
  const at = document.activeElement!, inBox = $("#alert").contains(at); // a hidden control loses the focus, so read it first
  $("#alert").hidden = !text;
  $("#alert").toggleAttribute("data-call", !!callErr); // only a call error is clamped: a link error says its remedy whole
  if (alertText !== text) {
    alertText = text;
    more.setAttribute("aria-expanded", "false");
    more.textContent = "Details";
  }
  const open = more.getAttribute("aria-expanded") === "true";
  const detail = callErr ? "" : st.Detail;
  const full = open && detail ? `${text}\n${detail}` : text;
  if (box.textContent !== full) box.textContent = full;
  // a long call error shows 4 lines; Details shows the rest
  more.hidden = !open && !detail && box.scrollHeight <= box.clientHeight;
  retry.hidden = !!callErr || !!running || st.Link === "connecting";
  // the focus must not drop to BODY: it goes to the other control of the box, else to Send now, which also tries again
  if (inBox && at.closest("[hidden]")) ([more, retry].find((b) => !b.closest("[hidden]")) ?? $("#send")).focus();
}
$("#details").addEventListener("click", (e) => {
  const b = e.currentTarget as HTMLButtonElement, open = b.getAttribute("aria-expanded") !== "true";
  b.setAttribute("aria-expanded", String(open));
  b.textContent = open ? "Less" : "Details";
  alertBox();
});
$("#retry").addEventListener("click", () => act("send"));
// the clamp is measured again when the text gets a size: on resize and when the window first shows
new ResizeObserver(alertBox).observe($("#alert-text"));

// ---- actions ----

type Press = "send" | "full" | "chirp"; // an action with a button
type Act = Press | "volume";
/** Btn is the button of an action, its label, its label while it runs, and its call. */
type Btn = [HTMLButtonElement, string, string, () => Promise<unknown>];
const BTN: Record<Press, Btn> & { volume?: Btn } = {
  send: [$("#send"), "Send now", "Sending", Service.sendNow],
  full: [$("#full"), "Full refresh", "Refreshing", Service.fullRefresh],
  chirp: [$("#chirp"), "Test chirp", "Chirping", Service.testChirp],
};
let running: Act | "" = ""; // the action that runs, from Status.Busy or a press in this window
let taken = false; // the loop took the action
let quitting = false;
let tick = 0;
let chirpT = 0;
let t0 = 0;
let alertAtStart = ""; // the message in the alert when the action started
let waits = false; // the last send that a press asked for ended with a message: its frame can go out later by itself

/** label sets the text of the button of action `a`. */
function label(a: Act, text: string) {
  BTN[a]?.[0].querySelector(".btn__label")!.replaceChildren(text);
}

/** start marks action `a` as running: Send now counts the seconds and the other buttons lock. */
function start(a: Act) {
  const old = running && running !== a ? BTN[running] : undefined; // an action from the tray replaces the old one
  if (old) {
    delete old[0].dataset.state;
    label(running as Act, old[1]);
  }
  running = a;
  if (a === "chirp") chirpBox("");
  alertAtStart = alertText;
  t0 = performance.now();
  clearInterval(tick);
  const b = BTN[a];
  if (b) {
    b[0].dataset.state = "";
    label(a, b[2]);
    if (a === "send") {
      // the seconds are not in the name: a screen reader would read the focused button again each second
      const secs = document.createElement("span");
      secs.setAttribute("aria-hidden", "true");
      const show = () => (secs.textContent = ` ${Math.floor((performance.now() - t0) / 1000)} s`);
      show();
      b[0].querySelector(".btn__label")!.append(secs);
      tick = window.setInterval(show, 250);
    }
  }
  buttons();
}

/** chirpBox shows by Test chirp the first sentence of why it did not play; "" hides the box. The status line or the alert gives it whole. */
function chirpBox(why: string) {
  $("#chirp-err").hidden = !why;
  $("#chirp-why").textContent = why.replace(/\. .*$/s, ".");
}

/** finish ends the running action. When `ok`, it says the result once; a chirp also shows "Chirp sent" for a short time. */
function finish(ok = true) {
  const a = running;
  running = "";
  clearInterval(tick);
  const b = a && BTN[a];
  if (b) {
    delete b[0].dataset.state;
    label(a, b[1]);
    const oldError = st.Error === alertText && alertText === alertAtStart; // the alert reads only a new text
    if (ok && a !== "chirp") waits = !!st.Error;
    if (a === "chirp") chirpBox(ok ? st.Refused || st.Error : callErr);
    if (ok && a === "chirp" && st.Refused) say(`The chirp did not play. ${st.Refused}`);
    else if (ok && !st.Error) {
      say(a === "chirp" ? "Chirp sent" : "Sent");
      if (a === "chirp") {
        label(a, "Chirp sent");
        clearTimeout(chirpT);
        chirpT = window.setTimeout(() => !running && label(a, b[1]), 1600);
      }
    } else if (ok && oldError) say(st.Error);
  }
  buttons();
}

/** buttons locks the action buttons while an action runs or the display is not reachable, and sets the hint. */
function buttons() {
  const off = !!running || st.Link === "connecting" || st.Link === "not_found";
  for (const [a, [b]] of Object.entries(BTN)) {
    // a locked button keeps the focus: it is aria-disabled, and its click does nothing
    const lock = a === running || (a === "chirp" ? !!running : off);
    if (lock) b.setAttribute("aria-disabled", "true");
    else b.removeAttribute("aria-disabled");
  }
  // Test chirp is far from the hint, so the hint describes it only while another action locks it
  if (running && running !== "chirp") BTN.chirp[0].setAttribute("aria-describedby", "hint");
  else if (!$("#chirp-err").hidden) BTN.chirp[0].setAttribute("aria-describedby", "chirp-why");
  else BTN.chirp[0].removeAttribute("aria-describedby");
  $("#hint").textContent = quitting ? "Sending the stop frame"
    : running === "volume" ? "The display takes the new volume."
    : running ? "The other buttons wait until this ends."
    : st.Link === "not_found" ? "Send now and Full refresh wait for the display."
    : st.Link === "connecting" ? "Connecting to the display."
    // a frame can wait here with no change of the board: for a new try, a panel that sleeps or the first fetch of a view
    : st.Error ? "The next frame can wait. See the message below."
    : "The next frame goes out when the board changes.";
}

let press = 0; // counts presses, so an old guard does not stop a new action
/** act runs a press of Send now, Full refresh or Test chirp. A status event with Busy then takes it over. */
async function act(a: Press) {
  if (running) return;
  const n = ++press;
  callErr = "";
  taken = false;
  start(a);
  alertBox();
  // A press that the loop did not take in this time failed before the send: free the buttons.
  const guard = setTimeout(() => {
    if (press !== n || running !== a || taken) return;
    callErr = "The display did not start the command. Try again.";
    finish(false);
    alertBox();
  }, LOOP_WAIT_MS);
  try {
    await BTN[a][3]();
  } catch (e) {
    clearTimeout(guard);
    callErr = msg(e);
    finish(false);
    alertBox();
  }
}
for (const a of ["send", "full", "chirp"] as const) BTN[a][0].addEventListener("click", (e) => !(e.currentTarget as Element).hasAttribute("aria-disabled") && act(a));

// Quit waits for the stop frame, up to 45 s.
$("#quit").addEventListener("click", async (e) => {
  const b = e.currentTarget as HTMLButtonElement, text = b.querySelector(".btn__label")!;
  if (b.hasAttribute("aria-disabled")) return;
  b.setAttribute("aria-disabled", "true"); // the button keeps the focus while it waits
  text.replaceChildren("Quitting");
  quitting = true;
  buttons();
  try {
    await Service.quit();
  } catch (e) {
    quitting = false;
    b.removeAttribute("aria-disabled");
    text.replaceChildren("Quit");
    buttons();
    mark(b, msg(e), true);
  }
});

// ---- status ----

/** onStatus takes a new status from Go and updates the rail, the actions, the views and the preview. */
function onStatus(s: Status) {
  if (st && st.Name !== s.Name) hideAddr(); // another display
  const moved = st?.View !== s.View, sent = !!st && st.Frame.At !== s.Frame.At;
  const fault = s.Link === "not_found" || s.Link === "failed";
  const back = lost && s.Link === "connected";
  lost = fault || (lost && s.Link === "connecting"); // a try in between is not yet back
  st = s;
  callErr = "";
  if (s.Busy) {
    if (s.Busy !== running) start(s.Busy as Act); // also an action from the tray
    taken = true;
  } else if (running && taken) finish();
  if (waits && sent) {
    waits = false;
    say("Sent");
  }
  bar();
  alertBox();
  buttons();
  if (back) say("Display connected");
  if (moved) viewMoved(s.View);
  showFrame(s.Frame, lost);
  void settingsStatus(s);
}

// ---- start ----

// A status event that comes while the first calls run is newer than their status.
let early: Status | undefined;
const off = events.status.on((s) => (early = s));
try {
  const [first, cfg, path, login, cfgErr, built, keySet] = await Promise.all([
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
  startSettings({ cfg, path, login, cfgErr, built, keySet, rev: first.ConfigRev });
  fit();
  watchScale();
  onStatus(early ?? first);
  // the clamp of the alert is measured again once the fonts have loaded
  void document.fonts.ready.then(alertBox);
  // the time texts ("2 h ago", "Sent") age with no event
  setInterval(() => (bar(), ageMeta()), 60_000);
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
