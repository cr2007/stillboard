import { afterAll, beforeAll, expect, test } from "bun:test";
import type { Browser } from "playwright";
import { eventually, launch, open, startPage } from "./harness";

let browser: Browser;
let site: Awaited<ReturnType<typeof startPage>>;
beforeAll(async () => {
  site = await startPage();
  browser = await launch();
}, 120_000);
afterAll(async () => {
  await browser?.close();
  await site?.stop();
});

test("the page loads with no console error and no failed request", async () => {
  const { ctx, page, problems } = await open(browser, site.url);
  await page.waitForLoadState("networkidle");
  await page.getByRole("heading", { name: "On the display" }).waitFor();
  expect(problems).toEqual([]);
  await ctx.close();
});

// The real app answers its first calls later than the fake: nothing may read the status before it comes.
test("a slow first status gives no console error", async () => {
  const { ctx, page, problems } = await open(browser, site.url, "nobar&startms=800");
  await page.getByRole("heading", { name: "On the display" }).waitFor();
  await page.waitForTimeout(1200);
  expect(problems).toEqual([]);
  await ctx.close();
});

test("the board preview draws a frame", async () => {
  const { ctx, page } = await open(browser, site.url);
  await page.getByRole("img", { name: "The frame on the display" }).waitFor();
  // the frame has dark pixels: an empty canvas has none
  await page.waitForFunction(() => {
    const c = document.querySelector<HTMLCanvasElement>("#frame")!;
    const d = c.getContext("2d")!.getImageData(0, 0, c.width, c.height).data;
    let dark = 0;
    for (let i = 0; i < d.length; i += 4) if (d[i]! < 128 && d[i + 3]! > 0) dark++;
    return dark > 100;
  });
  await ctx.close();
});

test("the views list shows all views and a view turns on and off", async () => {
  const { ctx, page } = await open(browser, site.url);
  const list = page.getByRole("list").filter({ has: page.getByRole("checkbox", { name: "Agents" }) });
  expect(await list.getByRole("listitem").count()).toBe(5);
  const stocks = page.getByRole("checkbox", { name: "Stocks" });
  expect(await stocks.isChecked()).toBe(false);
  await stocks.check();
  const show = page.getByRole("button", { name: "Show Stocks now" });
  await show.waitFor();
  await stocks.uncheck();
  await show.waitFor({ state: "hidden" });
  await ctx.close();
});

test("a settings change saves through the fake backend", async () => {
  const { ctx, page } = await open(browser, site.url);
  const display = page.getByRole("region", { name: "Display" });
  // the radio input is transparent and lies over its label: force skips the pointer-intercept check
  await display.getByRole("radio", { name: "Held link" }).check({ force: true });
  await display.getByText("Saved").waitFor();
  await eventually(async () => expect(await page.locator("#st-mode").textContent()).toMatch(/held/i));
  // a value the backend refuses shows an error tone
  const gap = page.getByLabel("Refresh gap");
  await gap.fill("9999");
  await gap.blur();
  await display.locator('.saved[data-tone="error"]').waitFor();
  await ctx.close();
});

// The fake cannot keep a theme over a reload, and the dark colors follow the window theme (a media query), so the test checks the scheme the page asks for.
test("the theme setting changes the page color scheme", async () => {
  const { ctx, page } = await open(browser, site.url);
  const scheme = () => page.evaluate(() => document.documentElement.style.colorScheme);
  const theme = page.getByRole("group", { name: "Theme" });
  await theme.getByRole("radio", { name: "Light" }).check({ force: true });
  await eventually(async () => expect(await scheme()).toBe("light"));
  await theme.getByRole("radio", { name: "Dark" }).check({ force: true });
  await eventually(async () => expect(await scheme()).toBe("dark"));
  await theme.getByRole("radio", { name: "System" }).check({ force: true });
  await eventually(async () => expect(await scheme()).toBe("light dark"));
  await ctx.close();
});

test("keyboard focus is visible on controls", async () => {
  const { ctx, page } = await open(browser, site.url);
  const ids = new Set<string>();
  // WebKit on macOS moves Tab only between text fields; Option+Tab reaches every control, as in Safari.
  const tab = process.platform === "darwin" && process.env.E2E_BROWSER === "webkit" ? "Alt+Tab" : "Tab";
  for (let i = 0; i < 8; i++) {
    await page.keyboard.press(tab);
    const ring = await page.evaluate(() => {
      const el = document.activeElement!;
      // a switch or radio draws its ring on a parent or a sibling
      const near = [el, el.parentElement, el.nextElementSibling].filter(Boolean) as Element[];
      return near.some((e) => {
        const s = getComputedStyle(e);
        return s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0;
      });
    });
    expect(ring).toBe(true);
    ids.add(await page.evaluate(() => document.activeElement!.id || document.activeElement!.tagName));
  }
  expect(ids.size).toBeGreaterThan(3);
  await ctx.close();
});

test("the page fits a narrow window with no horizontal scroll", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar", { width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
  expect(await page.getByRole("button", { name: "Send now" }).isVisible()).toBe(true);
  await ctx.close();
});

test("Send now shows the busy state and then the result", async () => {
  const { ctx, page } = await open(browser, site.url);
  // the label changes while it runs: "Sending 1 s"
  const send = page.getByRole("button", { name: /^Send/ });
  await send.click();
  await eventually(async () => expect(await send.getAttribute("aria-disabled")).toBe("true"));
  await eventually(async () => expect(await send.getAttribute("aria-disabled")).toBeNull(), 10_000);
  await ctx.close();
});

test("Fetch now asks the backend and then rests", async () => {
  const { ctx, page } = await open(browser, site.url);
  const stocks = page.getByRole("region", { name: "Stocks" });
  const fetch = stocks.getByRole("button", { name: "Fetch now" });
  if (await fetch.isDisabled()) {
    await page.locator("#stock-key").fill("demo-key");
    await stocks.getByRole("button", { name: "Save key" }).click();
  }
  await eventually(async () => expect(await fetch.isEnabled()).toBe(true));
  await fetch.click();
  const resting = stocks.getByRole("button", { name: "Asked, wait a minute" });
  await resting.waitFor();
  expect(await resting.isDisabled()).toBe(true); // one press a minute: each press asks once per ticker
  await ctx.close();
});
