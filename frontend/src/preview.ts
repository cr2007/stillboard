// The preview: the sent frame or a board preview on the canvas, with its time, refresh kind and size below.
import { Service, type Frame } from "./mygo";
import { $, $in } from "./dom";
import { Panel } from "./panel";

const hm = (ms: number) => new Date(ms).toTimeString().slice(0, 5);
const day = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short" });
/** when gives the time of `ms`, and the day too when it is not today. */
const when = (ms: number) => (new Date(ms).toDateString() === new Date().toDateString() ? hm(ms) : `${day.format(ms)} ${hm(ms)}`);

const canvas = $<HTMLCanvasElement>("#frame"), ov = $in("#ov"), sheet = $(".sheet"), side = $(".side");
const stage = canvas.closest<HTMLElement>(".stage")!;
const panel = new Panel(canvas);
let sent: Frame; // the last sent frame
let shown: [Frame, boolean] | undefined; // what meta shows, so the time texts can age
let drawN = 0; // a slow preview call must not win over a newer draw
let drawn = ""; // the PNG on the canvas
let lost = false; // the display is not reachable: the sent frame can be old

/**
 * fit scales the panel into the stage: its width and the window height. At 1 or more the scale is a whole
 * number, so 1-bit pixels stay sharp. Below 1 it scales down smooth, and meta says "Scaled".
 */
export function fit() {
  // the room is the stage less its padding, the glass padding and border, and the settings column when app.css
  // puts it beside a tall panel
  const st = getComputedStyle(stage), g = getComputedStyle(canvas.parentElement!);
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
// the ruler has the width of the stage and no height: a fit that changes the stage height cannot loop (WebKit)
new ResizeObserver(fit).observe($(".stage__ruler"));
addEventListener("resize", fit);

/** watchScale calls {@link fit} again when the device pixel ratio changes, as on a move to another screen. */
export function watchScale() {
  matchMedia(`(resolution: ${devicePixelRatio}dppx)`).addEventListener("change", () => (fit(), watchScale()), { once: true });
}

/**
 * meta writes the head and the image name of frame `f`, and its time, refresh kind and size under it. A lost display
 * makes the sent frame the last one: the window cannot know what the display shows now.
 */
function meta(f: Frame, preview: boolean) {
  shown = [f, preview];
  const how: Record<string, string> = {
    full: `Full refresh, ${f.Secs.toFixed(1)} s`,
    partial: `Partial refresh, ${f.Secs.toFixed(1)} s`,
    unchanged: "No change",
  };
  $("#meta-when").textContent = !f.PNG ? "No frame yet" : preview ? "Preview only, not sent" : `Sent ${when(f.At)}`;
  $("#meta-how").textContent = preview ? "" : (how[f.Refresh] ?? "");
  $("#meta-size").textContent = f.PNG ? `${f.W} x ${f.H}, 1 bit` : "";
  $("#panel-head").textContent = preview ? "Preview, not sent" : lost ? "Last sent frame" : "On the display";
  // the image says what the head says
  canvas.setAttribute("aria-label", ov.checked ? 'Preview of the "needs you" overlay' : preview ? "Preview of the board" : lost ? "The last sent frame" : "The frame on the display");
}

/** ageMeta writes the frame texts again, so "Sent" follows the date with no new frame. */
export const ageMeta = () => shown && meta(...shown);

/** draw shows the sent frame, or a preview when the overlay switch is on or nothing was sent yet. */
async function draw(refresh: string) {
  // Step 1: get the frame
  const n = ++drawN;
  let f: Frame;
  try {
    f = ov.checked || !sent.PNG ? await Service.preview(ov.checked) : sent;
  } catch {
    if (n !== drawN) return;
    canvas.hidden = true;
    $("#no-frame").hidden = false;
    $("#meta-when").textContent = "No frame to show";
    return;
  }
  if (n !== drawN) return;
  // Step 2: label it and size the canvas
  const preview = f !== sent;
  meta(f, preview);
  canvas.hidden = !f.PNG;
  $("#no-frame").hidden = !!f.PNG;
  // the frame gives the size before its PNG is decoded, so the panel does not jump
  if (f.W && f.H) document.documentElement.dataset.shape = f.H > f.W ? "tall" : "wide";
  if (f.W && f.H && (canvas.width !== f.W || canvas.height !== f.H)) {
    canvas.width = f.W;
    canvas.height = f.H;
    fit();
  }
  // Step 3: paint it, with the refresh replay. The same picture with no refresh is on the canvas already.
  if (!f.PNG || (!refresh && f.PNG === drawn)) return;
  drawn = f.PNG;
  await panel.show(f.PNG, refresh);
}
ov.addEventListener("change", () => draw("")); // a preview is not sent, so no refresh replay

/**
 * showFrame draws the sent frame `f` with its refresh replay, when it is not the frame on the canvas already. While no
 * frame was sent, each status asks for the preview again: the view, the settings or the agents can differ.
 * `off` says that the display is not reachable.
 */
export function showFrame(f: Frame, off: boolean) {
  const was = lost;
  lost = off;
  if (f.PNG && f.At === sent?.At) return void (was !== off && ageMeta());
  sent = f;
  void draw(f.Refresh);
}
