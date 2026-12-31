// Shared setup of the UI tests: the fake page on 127.0.0.1 and one browser engine.
// The page is a production build (`vite build --mode fake`) behind `vite preview`. A dev server optimizes
// dependencies on the first load and can reload the page in the middle of a test. A build does not.
import { createServer } from "node:net";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { build, preview } from "vite";
import { chromium, webkit, type Browser, type Page } from "playwright";
import AxeBuilder from "@axe-core/playwright";

/** freePort gives a TCP port on 127.0.0.1 that is free now. */
const freePort = () =>
  new Promise<number>((ok, no) => {
    const s = createServer().listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => ok(p));
    }).on("error", no);
  });

/** startPage builds the fake page into a temp folder and serves it. `stop` closes the server and removes the folder. */
export async function startPage() {
  const dir = mkdtempSync(join(tmpdir(), "stillboard-e2e-"));
  await build({ mode: "fake", logLevel: "error", build: { outDir: dir, emptyOutDir: true } });
  const port = await freePort();
  const srv = await preview({ mode: "fake", logLevel: "error", build: { outDir: dir }, preview: { host: "127.0.0.1", port, strictPort: true } });
  return {
    url: `http://127.0.0.1:${port}/`,
    async stop() {
      await srv.close();
      rmSync(dir, { recursive: true, force: true });
    },
  };
}

/** launch starts the engine that E2E_BROWSER names: chromium (the default) or webkit. */
export const launch = (): Promise<Browser> => {
  const engine = process.env.E2E_BROWSER ?? "chromium";
  if (engine !== "chromium" && engine !== "webkit") throw new Error(`E2E_BROWSER must be chromium or webkit, got "${engine}"`);
  return (engine === "webkit" ? webkit : chromium).launch();
};

/**
 * open loads the page with `query` in a new context and, when `wait` is true, waits for the first frame.
 * `problems` collects the page errors.
 */
export async function open(browser: Browser, url: string, query = "nobar", size = { width: 1280, height: 800 }, wait = true) {
  const ctx = await browser.newContext({ viewport: size });
  const page: Page = await ctx.newPage();
  const problems: string[] = [];
  // a CSP report can come as a warning, which would hide a page the policy breaks
  page.on("console", (m) => (m.type() === "error" || /Content Security Policy/i.test(m.text())) && problems.push(`console: ${m.text()}`));
  page.on("pageerror", (e) => problems.push(`pageerror: ${e.message}`));
  page.on("requestfailed", (r) => problems.push(`request failed: ${r.url()}`));
  page.on("response", (r) => r.status() >= 400 && problems.push(`http ${r.status()}: ${r.url()}`));
  await page.goto(`${url}?${query}`);
  // the page sets data-shape before it decodes the picture, so wait for the first pixel too
  if (wait) await page.waitForFunction(() => {
    const c = document.querySelector<HTMLCanvasElement>("#frame")!;
    return !!document.documentElement.dataset.shape && c.getContext("2d")!.getImageData(0, 0, 1, 1).data[3] === 255;
  });
  return { ctx, page, problems };
}

/** TAB moves to the next control. WebKit on macOS moves Tab only between text fields and Option+Tab to all, as Safari. */
export const TAB = process.platform === "darwin" && process.env.E2E_BROWSER === "webkit" ? "Alt+Tab" : "Tab";

/** eventually runs `check` again until it passes or `ms` ends. playwright (the library) has no web-first expect. */
export async function eventually(check: () => unknown | Promise<unknown>, ms = 5000) {
  const end = Date.now() + ms;
  for (;;) {
    try {
      return await check();
    } catch (e) {
      if (Date.now() > end) throw e;
      await new Promise((r) => setTimeout(r, 50));
    }
  }
}

/**
 * axe gives the WCAG 2.2 A and AA faults that axe-core finds on the page, one line each. The fake data bar is not part
 * of the page. A text in the middle of a fade has no fixed contrast, so the scan waits until a good result (1.8 s) and
 * each fade end.
 */
export async function axe(page: Page) {
  const still = () =>
    !document.querySelector('.tag[data-on]:not([data-tone="error"])') && document.getAnimations().every((a) => a.playState !== "running");
  await page.waitForFunction(still, undefined, { polling: 100, timeout: 5000 });
  const r = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"]).exclude('nav[aria-label="Fake data"]').analyze();
  return r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`);
}
