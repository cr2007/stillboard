// Mockup behaviour. The real app gets frames and status from the Go side.
const $ = (s) => document.querySelector(s);
const reduce = matchMedia("(prefers-reduced-motion: reduce)");
const W = 800, H = 480;

const canvas = $("#frame"), ctx = canvas.getContext("2d", { willReadFrequently: true });
const img = $("#frame-img"), panel = $("#panel");

// Read a token as RGB through the canvas, so colours stay in :root.
function tokenRGB(name) {
  const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
  c.fillStyle = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  c.fillRect(0, 0, 1, 1);
  return c.getImageData(0, 0, 1, 1).data;
}
const PAPER = tokenRGB("--epaper-paper"), INK = tokenRGB("--epaper-ink");

// Fixed paper grain: a small luminance change per pixel, the same on every draw.
const grain = new Int8Array(W * H);
for (let i = 0, s = 7; i < grain.length; i++) { s = (s * 1103515245 + 12345) >>> 0; grain[i] = ((s >>> 16) % 7) - 3; }

async function bits(src) {
  const im = new Image(); im.src = src; await im.decode();
  const c = document.createElement("canvas"); c.width = W; c.height = H;
  const x = c.getContext("2d", { willReadFrequently: true }); x.drawImage(im, 0, 0);
  const d = x.getImageData(0, 0, W, H).data, out = new Uint8Array(W * H);
  for (let i = 0; i < out.length; i++) out[i] = d[i * 4] < 128 ? 1 : 0;
  return out;
}

function paint(frame, ghost) {
  const id = ctx.createImageData(W, H), d = id.data;
  for (let i = 0; i < frame.length; i++) {
    let c = frame[i] ? INK : PAPER, mix = 0;
    if (ghost && ghost[i] && !frame[i]) mix = ghost.level;
    const g = frame[i] ? 0 : grain[i];
    for (let k = 0; k < 3; k++) d[i * 4 + k] = c[k] + (INK[k] - c[k]) * mix + g;
    d[i * 4 + 3] = 255;
  }
  ctx.putImageData(id, 0, 0);
}
const fill = (rgb) => { ctx.fillStyle = `rgb(${rgb[0]} ${rgb[1]} ${rgb[2]})`; ctx.fillRect(0, 0, W, H); };
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

let shown, frames = {};
async function show(name, mode) {
  const next = frames[name];
  if (reduce.matches || !shown) { paint(next); shown = next; return; }
  panel.dataset.busy = "";
  if (mode === "full") {
    const inv = shown.map((b) => 1 - b);
    paint(inv); await wait(160); fill(INK); await wait(160); fill(PAPER); await wait(160);
    paint(next);
  } else {
    const ghost = Object.assign(shown.slice(), { level: 0.45 });
    paint(next, ghost); await wait(260);
    ghost.level = 0.18; paint(next, ghost); await wait(260);
    paint(next);
  }
  shown = next; delete panel.dataset.busy;
}

const nowHM = () => new Date().toTimeString().slice(0, 5);
function meta(how) { $("#meta-when").textContent = `Since ${nowHM()}`; $("#meta-how").textContent = how; }

(async () => {
  frames.board = await bits("board2.png");
  frames.overlay = await bits("overlay4-shadow.png");
  img.hidden = true; canvas.hidden = false; canvas.removeAttribute("aria-hidden");
  canvas.setAttribute("role", "img"); canvas.setAttribute("aria-label", img.alt);
  paint(frames.board); shown = frames.board;
})();

const current = () => ($("#ov").checked ? "overlay" : "board");
let partials = 0;

$("#ov").addEventListener("change", () => { show(current(), "partial"); meta("Preview only, not sent"); });

document.querySelectorAll('input[name="zoom"]').forEach((r) =>
  r.addEventListener("change", () => (panel.dataset.zoom = r.value)));

// Send now: the button holds the work; the panel answers when the frame lands.
$("#send").addEventListener("click", async (e) => {
  const b = e.currentTarget, label = b.querySelector(".btn__label");
  b.disabled = true; b.dataset.state = "sending";
  const t0 = performance.now(), tick = setInterval(() => {
    label.textContent = `Sending ${((performance.now() - t0) / 1000).toFixed(0)} s`;
  }, 250);
  label.textContent = "Sending 0 s";
  await wait(1800);
  clearInterval(tick);
  const full = $("#full-after").valueAsNumber > 0 && ++partials > $("#full-after").valueAsNumber;
  if (full) partials = 0;
  await show(current(), full ? "full" : "partial");
  meta(full ? "Full refresh, 4.8 s" : "Partial refresh, 12.9 s");
  label.textContent = "Send now"; b.disabled = false; delete b.dataset.state;
});

$("#full").addEventListener("click", async (e) => {
  e.currentTarget.disabled = true;
  await show(current(), "full"); partials = 0;
  meta("Full refresh, 4.8 s"); e.currentTarget.disabled = false;
});

// Settings save on change; the group head says so for a moment.
document.querySelectorAll("[data-save]").forEach((el) => el.addEventListener("change", () => {
  const s = el.closest(".group").querySelector(".saved");
  s.textContent = "Saved"; s.dataset.on = ""; clearTimeout(s._t);
  s._t = setTimeout(() => delete s.dataset.on, 1800);
  if (el.name === "conn") $("#st-mode").textContent = el.value;
}));

// Volume restarts the display, so it waits for a yes.
const vol = $("#vol"); let volSaved = vol.value;
vol.addEventListener("input", () => {
  $("#vol-out").textContent = vol.value;
  $("#vol-apply").hidden = vol.value === volSaved;
});
$("#vol-cancel").addEventListener("click", () => { vol.value = volSaved; $("#vol-out").textContent = volSaved; $("#vol-apply").hidden = true; });
$("#vol-ok").addEventListener("click", (e) => {
  volSaved = vol.value; $("#vol-apply").hidden = true;
  const s = e.currentTarget.closest(".group").querySelector(".saved");
  s.textContent = "Saved, display restarts"; s.dataset.on = ""; clearTimeout(s._t);
  s._t = setTimeout(() => delete s.dataset.on, 2500);
});

$("#chirp").addEventListener("click", async (e) => {
  const b = e.currentTarget, l = b.querySelector(".btn__label");
  b.disabled = true; l.textContent = "Chirping"; await wait(1200);
  l.textContent = "Chirp sent"; await wait(1600);
  l.textContent = "Test chirp"; b.disabled = false;
});

$("#copy").addEventListener("click", async (e) => {
  const b = e.currentTarget;
  try { await navigator.clipboard.writeText($(".file code").textContent); b.textContent = "Copied"; }
  catch { b.textContent = "Could not copy"; }
  setTimeout(() => (b.textContent = "Copy path"), 2500);
});

// Mockup only: walk the connection states.
const conn = $("#st-conn"), alertBox = $("#alert");
document.querySelectorAll('input[name="state"]').forEach((r) => r.addEventListener("change", () => {
  const s = r.value;
  conn.dataset.tone = { live: "live", connecting: "wait", lost: "error" }[s];
  conn.textContent = { live: "Connected", connecting: "Connecting", lost: "Not found" }[s];
  alertBox.hidden = s !== "lost";
  $("#send").disabled = s !== "live"; $("#full").disabled = s !== "live";
}));
$("#retry").addEventListener("click", () => {
  document.querySelector('input[name="state"][value="connecting"]').click();
});
