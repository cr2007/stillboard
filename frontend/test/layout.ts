// Layout checks of the app window in a real browser, driven by PinchTab. Development only: not part of the page.
// This is a manual tool. No workflow or `bun test` run starts it. Run it by hand with bun, as shown below.
//
// Start the fake page on a free localhost port, then run a check from frontend/:
//   bunx --bun vite --mode fake --port 5191 --strictPort --host 127.0.0.1 &
//   bunx --bun -p axe-core@4.14.1 bun test/layout.ts http://127.0.0.1:5191 matrix [FILTER]
//   bun test/layout.ts http://127.0.0.1:5191 shift [FILTER]
//   bun test/layout.ts http://127.0.0.1:5191 pixels DIR   (DIR holds board-WxH.png from `stillboard render`)
//   bun test/layout.ts http://127.0.0.1:5191 golden [--update]
// Each check uses one PinchTab tab, closes it at the end (PinchTab keeps a last tab), and exits 1 when a check fails.
import { mkdirSync, existsSync } from "node:fs";
import { join, resolve } from "node:path";

const [base = "http://127.0.0.1:5191", mode = "matrix", arg = ""] = process.argv.slice(2);
if (!/^http:\/\/(127\.0\.0\.1|localhost):\d+$/.test(base)) throw new Error("the page must be on localhost");

// The canvas shapes: each panel size at rotation 0 or 180 (as is) and 90 or 270 (turned).
const PANELS: [number, number][] = [[296, 128], [400, 300], [800, 480], [1600, 1200]];
const SHAPES = PANELS.flatMap(([w, h]) => [[w, h], [h, w]] as [number, number][]);
const WINDOWS: [number, number][] = [[390, 844], [960, 640], [1440, 900], [1080, 1920], [3440, 1440], [3840, 2160]];
const THEMES = ["light", "dark"];
const ZOOMS = [1, 2];
// zoom 2 only up to 1920 px wide, so the browser stays small (this machine has little free memory)
const zooms = (w: number) => (w > 1920 ? [1] : ZOOMS);

// ---- PinchTab ----

// pt runs the PinchTab CLI. It is async, so the file server of the check keeps answering while a call waits.
async function pt(...args: string[]): Promise<string> {
  const r = Bun.spawn(["pinchtab", ...args], { stdout: "pipe", stderr: "pipe" });
  const [out, err, code] = await Promise.all([new Response(r.stdout).text(), new Response(r.stderr).text(), r.exited]);
  if (code !== 0) throw new Error(`pinchtab ${args[0]}: ${err || out}`);
  return out.trim();
}
let tab = "";
// js runs expr in the page and gives its result; expr returns JSON text, or a promise of it.
async function js<T>(expr: string): Promise<T> {
  const out = JSON.parse(await pt("eval", "--tab", tab, "--json", "--await-promise", `Promise.resolve(${expr}).then(JSON.stringify)`));
  return JSON.parse(out.result) as T;
}
const sleep = (ms: number) => Bun.sleep(ms);
// new screenshots go here, out of git (build/ is ignored)
const SHOTS = resolve(import.meta.dir, "../../build/layout-shots");

// open sets the window (zoom 2 is half the CSS px at 2 device px each) and the colour scheme, then loads the page.
async function open(w: number, h: number, zoom: number, theme: string, query: string) {
  await pt("set", "viewport", String(Math.round(w / zoom)), String(Math.round(h / zoom)), "--dpr", String(zoom), "--tab", tab);
  await pt("set", "media", "prefers-color-scheme", theme, "--tab", tab);
  await pt("nav", `${base}/?nobar&${query}`, "--tab", tab);
  await ready();
}
// ready waits for the fonts and the frame on the canvas.
async function ready() {
  for (let i = 0; i < 100; i++) {
    if (await js<boolean>(`document.fonts.status === "loaded" && !!document.documentElement.dataset.shape && !!window.fake`)) break;
    await sleep(100);
  }
  await sleep(400); // the PNG decode and paint
}

// A small localhost server for files the page cannot reach: axe-core from the bunx cache, and render PNGs.
function serve(files: Record<string, string>) {
  return Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    fetch(req) {
      const f = files[new URL(req.url).pathname];
      return f && existsSync(f)
        ? new Response(Bun.file(f), { headers: { "access-control-allow-origin": "*" } })
        : new Response("not found", { status: 404 });
    },
  });
}

// ---- checks in the page ----

// page gives the failures of one cell: horizontal overflow, an element past the side of the window, and a control
// that no vertical scroll can reach.
const PAGE = `(() => {
  const de = document.documentElement, vw = de.clientWidth, fails = [];
  const name = (el) => el.id ? "#" + el.id : el.tagName.toLowerCase() + (el.className && typeof el.className === "string" ? "." + el.className.split(" ")[0] : "");
  if (de.scrollWidth !== de.clientWidth || document.body.scrollWidth > document.body.clientWidth) fails.push("overflow " + de.scrollWidth + " > " + vw);
  for (const el of document.querySelectorAll("body *")) {
    if (el.closest(".sr, nav[aria-label='Fake data'], .panel__glass > canvas")) continue;
    const r = el.getBoundingClientRect();
    if (!r.width && !r.height) continue;
    if (r.right > vw + 0.5 || r.left < -0.5) fails.push("past the side: " + name(el) + " " + Math.round(r.left) + ".." + Math.round(r.right));
  }
  const H = de.scrollHeight;
  for (const el of document.querySelectorAll("button, input, a[href], [tabindex]")) {
    const r = el.getBoundingClientRect();
    if (!r.width && !r.height) continue;
    if (r.left < -0.5 || r.right > vw + 0.5 || r.top + scrollY < -0.5 || r.bottom + scrollY > H + 0.5) fails.push("control out of reach: " + name(el));
  }
  return [...new Set(fails)].slice(0, 6);
})()`;

// AXE runs axe-core (served by the check) on the page, WCAG 2.2 A and AA and best practice, without the fake's own bar.
const AXE = (url: string) => `(async () => {
  if (!window.axe) await new Promise((ok, no) => { const s = document.createElement("script"); s.src = "${url}"; s.onload = ok; s.onerror = no; document.head.append(s); });
  const r = await axe.run({ exclude: [["nav[aria-label='Fake data']"]] }, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"] } });
  return r.violations.map((v) => v.id + " (" + v.nodes.length + ")");
})()`;

async function matrix() {
  // bunx -p axe-core puts its package bin folder first in PATH; axe-core is not a dependency of the page
  const bin = process.env.PATH!.split(":").find((p) => /\/axe-core@[^/]+\/node_modules\/\.bin$/.test(p));
  const axePath = bin ? resolve(bin, "../axe-core/axe.min.js") : "";
  if (!existsSync(axePath)) throw new Error("run the matrix through: bunx --bun -p axe-core@4.14.1 bun test/layout.ts URL matrix");
  const srv = serve({ "/axe.js": axePath });
  const axeUrl = `http://127.0.0.1:${srv.port}/axe.js`;
  const rows: string[] = [];
  let bad = 0;
  const cell = async (label: string, w: number, h: number, zoom: number, theme: string, shape: [number, number]) => {
    if (arg && !label.includes(arg)) return; // a filter, for example "390x844"
    await open(w, h, zoom, theme, `frame=${shape[0]}x${shape[1]}`);
    const fails = [...(await js<string[]>(PAGE)), ...(await js<string[]>(AXE(axeUrl))).map((v) => "axe " + v)];
    if (fails.length) {
      bad++; // a failing cell keeps its screenshot; a passing one takes none
      mkdirSync(SHOTS, { recursive: true });
      await pt("screenshot", "--tab", tab, "-o", join(SHOTS, `fail-${label.replaceAll("\t", "-").replace("%", "")}.png`), "--scale", String(Math.min(1, 1280 / w)));
    }
    rows.push(`${label}\t${fails.length ? "FAIL " + fails.join("; ") : "pass"}`);
    console.log(rows.at(-1));
  };
  for (const shape of SHAPES)
    for (const [w, h] of WINDOWS)
      for (const theme of THEMES)
        for (const zoom of zooms(w)) await cell(`${shape.join("x")}\t${w}x${h}\t${theme}\t${zoom * 100}%`, w, h, zoom, theme, shape);
  // WCAG 1.4.10: 320 CSS px wide, no scroll in two directions
  for (const shape of SHAPES) for (const theme of THEMES) await cell(`${shape.join("x")}\treflow 320x256\t${theme}\t100%`, 320, 256, 1, theme, shape);
  srv.stop();
  console.log(`\n${rows.length - bad} of ${rows.length} cells pass`);
  return bad === 0;
}

// ---- layout shift ----

// The shift check measures the boxes of the page itself: in a headless PinchTab tab the Layout Instability API
// reports a shift only when the browser happens to paint a frame, so it can miss one. MARK keeps every element
// and its place now; MOVED gives the elements that moved since MARK (1 px or more), with the place before and after.
const MARK = `(() => {
  window.__els = [...document.querySelectorAll("body *")].filter((el) => !el.closest(".sr, nav[aria-label='Fake data']"));
  window.__at = () => window.__els.map((el) => { const r = el.getBoundingClientRect(); return el.isConnected && (r.width || r.height) ? [Math.round(r.x + scrollX), Math.round(r.y + scrollY)] : null; });
  window.__mark = window.__at();
  return document.visibilityState;
})()`;
const MOVED = `(() => {
  const now = window.__at(), out = [];
  const name = (x) => x.id ? "#" + x.id : x.nodeName.toLowerCase() + (typeof x.className === "string" && x.className ? "." + x.className.split(" ")[0] : "");
  now.forEach((p, i) => { const q = window.__mark[i]; if (p && q && (p[0] !== q[0] || p[1] !== q[1])) out.push(name(window.__els[i]) + " " + q.join(",") + ">" + p.join(",")); });
  return out;
})()`;
// SAMPLE runs f, then gives the moved elements at each time in ms after it, so a second jump shows.
const SAMPLE = (f: string) => `(async () => {
  const t0 = performance.now(), out = [];
  ${f};
  for (const ms of [0, 50, 100, 200, 400, 700, 1000, 1400]) {
    await new Promise((r) => setTimeout(r, Math.max(0, ms - (performance.now() - t0))));
    out.push(${MOVED}.length ? ${MOVED} : []);
  }
  return out;
})()`;

async function shift() {
  let bad = 0;
  const report = (label: string, ok: boolean, detail: string) => {
    if (!ok) bad++;
    console.log(`${label}\t${ok ? "pass" : "FAIL"}\t${detail}`);
  };
  const same = (a: string[], b: string[]) => a.join("|") === b.join("|");
  for (const [w, h] of WINDOWS)
    for (const zoom of zooms(w)) {
      const at = `${w}x${h} ${zoom * 100}%`;
      if (arg && !at.includes(arg)) continue;
      for (const [a, b] of [[[800, 480], [480, 800]], [[296, 128], [128, 296]], [[400, 300], [1600, 1200]]] as [number, number][][]) {
        // a rotation of 180 degrees: the same canvas size, a new frame with the full refresh replay. Nothing moves.
        await open(w, h, zoom, "light", `frame=${a[0]}x${a[1]}`);
        if ((await js<string>(MARK)) !== "visible") throw new Error("the tab is hidden: bring it to the front");
        let s = await js<string[][]>(SAMPLE(`fake.frame(${a[0]}, ${a[1]}, "full")`));
        report(`${at}\trotate 0 to 180, ${a.join("x")}`, s.every((x) => !x.length), s.flat().slice(0, 3).join("; ") || "nothing moved");
        // a rotation of 90 degrees or a new size: the layout changes once, when the frame comes; nothing moves after it
        await js(MARK);
        s = await js<string[][]>(SAMPLE(`fake.frame(${b[0]}, ${b[1]}, "full")`));
        const i = s.findIndex((x) => x.length);
        const once = i < 0 || s.slice(i).every((x) => same(x, s[i]!));
        report(`${at}\t${a.join("x")} to ${b.join("x")}`, once, i < 0 ? "nothing moved" : `${s[i]!.length} boxes moved once, by ${[0, 50, 100, 200, 400, 700, 1000, 1400][i]} ms, then held`);
        // a resize while the replay runs: after the resize, the replay moves nothing
        await open(w, h, zoom, "light", `frame=${a[0]}x${a[1]}`);
        await js(`(fake.frame(${a[0]}, ${a[1]}, "full"), true)`);
        await sleep(150);
        await pt("set", "viewport", String(Math.round(w / zoom) - 37), String(Math.round(h / zoom) - 53), "--dpr", String(zoom), "--tab", tab);
        await js(`(dispatchEvent(new Event("resize")), true)`); // a CDP viewport change fires no resize event
        await sleep(50);
        await js(MARK);
        s = await js<string[][]>(SAMPLE(`0`));
        report(`${at}\tresize in replay, ${a.join("x")}`, s.every((x) => !x.length), s.flat().slice(0, 3).join("; ") || "nothing moved after the resize");
      }
    }
  console.log(bad ? `\n${bad} shift checks fail` : "\nall shift checks pass");
  return bad === 0;
}

// ---- pixels ----

// PIX shows the PNG at url as the sent frame, then compares the canvas, read back with getImageData, with the PNG
// decoded by the browser: ink or paper per pixel. It also gives the CSS scale of the canvas.
const PIX = (url: string, w: number, h: number) => `(async () => {
  const b = await (await fetch("${url}")).blob();
  const png = await new Promise((ok) => { const r = new FileReader(); r.onload = () => ok(r.result); r.readAsDataURL(b); });
  fake.set({ Frame: { PNG: png, W: ${w}, H: ${h}, At: Date.now(), Refresh: "", Secs: 0 } });
  const bm = await createImageBitmap(b), oc = new OffscreenCanvas(bm.width, bm.height), ox = oc.getContext("2d");
  ox.drawImage(bm, 0, 0);
  const want = ox.getImageData(0, 0, bm.width, bm.height).data;
  const c = document.querySelector("#frame");
  let diff = -1, ink = 0;
  for (let i = 0; i < 50; i++) {
    await new Promise((r) => setTimeout(r, 100));
    if (c.width !== bm.width || c.height !== bm.height) continue;
    const got = c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
    const lum = (d, p) => 0.2126 * d[p] + 0.7152 * d[p + 1] + 0.0722 * d[p + 2];
    diff = 0; ink = 0;
    for (let p = 0; p < got.length; p += 4) { const g = lum(got, p) < 128, x = lum(want, p) < 128; if (x) ink++; if (g !== x) diff++; }
    if (diff === 0) break;
  }
  return { size: c.width + "x" + c.height, png: bm.width + "x" + bm.height, diff, ink, scale: parseFloat(c.style.width) / c.width };
})()`;

async function pixels(dir: string) {
  const files: Record<string, string> = {};
  for (const [w, h] of SHAPES) files[`/board-${w}x${h}.png`] = resolve(dir, `board-${w}x${h}.png`);
  const srv = serve(files);
  let bad = 0;
  await open(3840, 2160, 1, "light", "frame=800x480");
  for (const [w, h] of PANELS)
    for (const rot of [0, 90, 180, 270]) {
      const [cw, ch] = rot % 180 ? [h, w] : [w, h];
      const r = await js<{ size: string; png: string; diff: number; ink: number; scale: number }>(PIX(`http://127.0.0.1:${srv.port}/board-${cw}x${ch}.png`, cw, ch));
      const whole = r.scale < 1 || Number.isInteger(r.scale);
      if (r.diff !== 0 || !whole) bad++;
      console.log(`${w}x${h} rotation ${rot}\tcanvas ${r.size}\tpng ${r.png}\tink ${r.ink}\tdiffering pixels ${r.diff}\tscale ${+r.scale.toFixed(3)}`);
    }
  srv.stop();
  console.log(bad ? `\n${bad} frames differ` : "\nevery frame equals its render PNG, pixel for pixel");
  return bad === 0;
}

// ---- golden screenshots ----

// The golden set: a few chosen cells, not the whole matrix. Each covers a layout rule.
// A screenshot is the window as the person sees it; "at" scrolls an element to the top first (a phone shows the rail first).
const GOLDEN: { name: string; win: [number, number]; zoom: number; theme: string; shape: [number, number]; at?: string }[] = [
  { name: "wide-800x480-1440x900-light", win: [1440, 900], zoom: 1, theme: "light", shape: [800, 480] }, // on top
  { name: "tall-480x800-1440x900-dark", win: [1440, 900], zoom: 1, theme: "dark", shape: [480, 800] }, // beside, 2 columns
  { name: "strip-128x296-960x640-light", win: [960, 640], zoom: 1, theme: "light", shape: [128, 296] }, // beside, rail on top
  { name: "strip-296x128-390x844-light", win: [390, 844], zoom: 1, theme: "light", shape: [296, 128], at: ".panel" }, // phone
  { name: "tall-300x400-390x844-dark-200", win: [390, 844], zoom: 2, theme: "dark", shape: [300, 400], at: ".panel" }, // phone at 200%
  { name: "tall-1200x1600-1080x1920-light", win: [1080, 1920], zoom: 1, theme: "light", shape: [1200, 1600] }, // portrait screen
  { name: "wide-1600x1200-3840x2160-dark", win: [3840, 2160], zoom: 1, theme: "dark", shape: [1600, 1200] }, // the cap
  { name: "wide-400x300-3440x1440-light-200", win: [3440, 1440], zoom: 2, theme: "light", shape: [400, 300] },
];
// FREEZE sets the texts that change with the clock, so a screenshot is the same on each run.
const FREEZE = `(() => { document.querySelector("#meta-when").textContent = "Since 12:00"; return true; })()`;
// DIFF compares two PNGs in the browser: the share of pixels where a channel differs by more than 24.
const DIFF = (a: string, b: string) => `(async () => {
  const load = async (u) => { const bm = await createImageBitmap(await (await fetch(u)).blob()); const c = new OffscreenCanvas(bm.width, bm.height), x = c.getContext("2d"); x.drawImage(bm, 0, 0); return x.getImageData(0, 0, bm.width, bm.height); };
  const [p, q] = await Promise.all([load("${a}"), load("${b}")]);
  if (p.width !== q.width || p.height !== q.height) return { size: false, share: 1 };
  let n = 0;
  for (let i = 0; i < p.data.length; i += 4) if (Math.abs(p.data[i] - q.data[i]) > 24 || Math.abs(p.data[i + 1] - q.data[i + 1]) > 24 || Math.abs(p.data[i + 2] - q.data[i + 2]) > 24) n++;
  return { size: true, share: n / (p.width * p.height) };
})()`;

async function golden(update: boolean) {
  const dir = resolve(import.meta.dir, "golden"), out = SHOTS;
  mkdirSync(update ? dir : out, { recursive: true });
  let bad = 0;
  const srv = serve(Object.fromEntries(GOLDEN.flatMap((g) => [[`/golden/${g.name}.png`, join(dir, g.name + ".png")], [`/new/${g.name}.png`, join(out, g.name + ".png")]])));
  for (const g of GOLDEN) {
    await open(g.win[0], g.win[1], g.zoom, g.theme, `frame=${g.shape[0]}x${g.shape[1]}`);
    await js(FREEZE);
    if (g.at) await js(`(document.querySelector("${g.at}").scrollIntoView(), true)`);
    await sleep(200);
    // at most 1280 px wide, so the files stay small
    const scale = Math.min(1, 1280 / g.win[0]);
    await pt("screenshot", "--tab", tab, "-o", join(update ? dir : out, g.name + ".png"), "--scale", String(scale));
    if (update) continue;
    const r = await js<{ size: boolean; share: number }>(DIFF(`http://127.0.0.1:${srv.port}/golden/${g.name}.png`, `http://127.0.0.1:${srv.port}/new/${g.name}.png`));
    const ok = r.size && r.share <= 0.001; // 0.1 %: font antialias noise, not a moved block
    if (!ok) bad++;
    console.log(`${g.name}\t${ok ? "pass" : "FAIL"}\t${r.size ? (r.share * 100).toFixed(3) + " % of pixels differ" : "size differs"}`);
  }
  srv.stop();
  console.log(update ? `wrote ${GOLDEN.length} goldens to ${dir}` : bad ? `\n${bad} screenshots differ; new ones are in ${out}` : "\nevery screenshot matches its golden");
  return bad === 0;
}

// ---- main ----

// One tab: the open one when there is one (PinchTab keeps the last tab), else a new one.
const tabs = (JSON.parse(await pt("tab")) as { tabs: { id: string }[] }).tabs;
tab = tabs[0]?.id ?? (await pt("nav", `${base}/?nobar`, "--new-tab", "--print-tab-id"));
await pt("tab", tab); // the tab in front: a hidden tab paints nothing
let ok = false;
try {
  ok = await (mode === "matrix" ? matrix() : mode === "shift" ? shift() : mode === "pixels" ? pixels(arg) : mode === "golden" ? golden(arg === "--update") : false);
} finally {
  await pt("close", tab).catch(() => pt("nav", `${base}/?nobar`, "--tab", tab)); // PinchTab keeps the last tab
}
process.exit(ok ? 0 : 1);

