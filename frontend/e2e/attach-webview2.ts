// CI check of the installed app on Windows. It attaches to the WebView2 of the running app over CDP.
//   bun e2e/attach-webview2.ts http://127.0.0.1:9222 OUT.png
// The app starts with WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9222.
// It exits 0 when the app root rendered and the console has no error after 5 s, and 1 with a one-line reason if not.
// CI has no display device, so the app shows its no-display state. That state is a pass.
import { chromium, type Page } from "playwright";

const [endpoint, out] = process.argv.slice(2);
const fail = (why: string): never => {
  console.log(`FAIL: ${why}`);
  process.exit(1);
};
if (!endpoint || !out) fail("usage: attach-webview2.ts CDP_URL OUT.png");

const browser = await chromium.connectOverCDP(endpoint!).catch((e: Error) => fail(`cannot connect to ${endpoint}: ${e.message.split("\n")[0]}`));
// the app page is the one that has the app root (a WebView2 can also list other pages)
const errors: string[] = [];
const seen = new Set<Page>();
/** watch collects the console errors and page errors of `p`, once per page. */
const watch = (p: Page) => {
  if (seen.has(p)) return;
  seen.add(p);
  // the location and the stack say where an error comes from
  p.on("console", (m) => {
    if (m.type() !== "error") return;
    const at = m.location();
    errors.push(`${m.text()} (at ${at.url.split("/").pop()}:${at.lineNumber}:${at.columnNumber})`);
  });
  p.on("pageerror", (e) => errors.push(`${e.message} ${e.stack?.split("\n")[1]?.trim() ?? ""}`));
};
// a slow runner can still show about:blank here, before the app page loads: wait up to 20 s for it
let app: Page | undefined;
let pages: Page[] = [];
for (let i = 0; i < 40 && !app; i++) {
  pages = browser.contexts().flatMap((c) => c.pages());
  pages.forEach(watch);
  for (const p of pages) if (await p.locator("main.stage").count().catch(() => 0)) app = p;
  if (!app) await new Promise((r) => setTimeout(r, 500));
}
if (!pages.length) fail("the browser has no page");
if (!app) fail(`no page has the app root after 20 s (pages: ${pages.map((p) => p.url()).join(", ")})`);
const page = app!;
await page.locator("main.stage").waitFor({ timeout: 10_000 }).catch(() => fail("the app root did not show"));
// an empty window has no frame element and no heading
if (!(await page.getByRole("heading", { name: "On the display" }).isVisible())) fail("the app heading is not visible: the window is empty");
await page.waitForTimeout(5000);
await page.screenshot({ path: out });
await browser.close(); // detaches from the app; it does not close the app window
if (errors.length) fail(`console error: ${errors[0]!.slice(0, 200).replace(/\s+/g, " ")}`);
console.log("OK: the app root rendered and the console has no error");
