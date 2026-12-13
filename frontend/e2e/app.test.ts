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

// The page never shows the key: only whether one is set. Fetch now needs a key, then rests for a minute.
test("the stock key saves unseen, and Fetch now asks and then rests", async () => {
  const { ctx, page } = await open(browser, site.url);
  const stocks = page.getByRole("region", { name: "Stocks" });
  const fetch = stocks.getByRole("button", { name: "Fetch now" });
  const key = page.locator("#stock-key");
  expect(await fetch.isDisabled()).toBe(true);
  await stocks.getByRole("button", { name: "Save key" }).click();
  await stocks.getByText("Type the key first.").waitFor();
  await key.fill("demo-key");
  await stocks.getByRole("button", { name: "Save key" }).click();
  await stocks.getByText("Key set").waitFor();
  expect(await key.inputValue()).toBe("");
  expect(await page.content()).not.toContain("demo-key");
  await eventually(async () => expect(await fetch.isEnabled()).toBe(true));
  await fetch.click();
  const resting = stocks.getByRole("button", { name: "Asked, wait 1 min" });
  await resting.waitFor();
  expect(await resting.isDisabled()).toBe(true); // one press a minute: each press asks once per ticker
  await stocks.getByRole("button", { name: "Remove key" }).click();
  await stocks.getByText("No key").waitFor();
  expect(await stocks.getByRole("button", { name: "Remove key" }).isHidden()).toBe(true);
  await ctx.close();
});

// The address is personal data: the page asks Go for it only after a press of the eye button.
test("the eye button shows and hides the display address", async () => {
  const { ctx, page } = await open(browser, site.url);
  const addr = "C4:4F:33:1A:2B:3C";
  expect(await page.content()).not.toContain(addr);
  await page.getByRole("button", { name: "Show the address" }).click();
  await page.getByText(addr).waitFor();
  const hide = page.getByRole("button", { name: "Hide the address" });
  expect(await hide.getAttribute("aria-pressed")).toBe("true");
  await hide.click();
  await page.getByRole("button", { name: "Show the address" }).waitFor();
  expect(await page.content()).not.toContain(addr);
  await ctx.close();
});

test("a ticker adds, refuses a bad or repeated symbol, moves and removes", async () => {
  const { ctx, page } = await open(browser, site.url);
  const stocks = page.getByRole("region", { name: "Stocks" });
  const field = stocks.getByRole("textbox", { name: "Add a ticker" });
  const rows = () => page.locator("#tickers li").evaluateAll((li) => li.map((l) => (l as HTMLElement).dataset.sym));
  const add = async (s: string) => (await field.fill(s), await field.press("Enter"));
  await add("aapl");
  await add("msft");
  await eventually(async () => expect(await rows()).toEqual(["AAPL", "MSFT"]));
  await add("aapl");
  await stocks.getByText("AAPL is in the list already.").waitFor();
  expect(await field.getAttribute("aria-invalid")).toBe("true");
  await add("bad sym");
  await stocks.getByText('"BAD SYM" is not a symbol.', { exact: false }).waitFor();
  await field.fill("");
  await stocks.getByRole("button", { name: "Move MSFT up" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT", "AAPL"]));
  await stocks.getByText("Saved").waitFor();
  // a removed row gives the focus to the next Remove, else the one before
  await stocks.getByRole("button", { name: "Remove AAPL" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT"]));
  await eventually(async () => expect(await page.evaluate(() => document.activeElement?.getAttribute("aria-label"))).toBe("Remove MSFT"));
  await ctx.close();
});

test("a display that is not found shows the alert and locks Send now", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&link=not_found");
  const alert = page.getByRole("alert").filter({ hasText: "Display not found" });
  await alert.waitFor();
  expect(await alert.getByRole("button", { name: "Try again" }).isVisible()).toBe(true);
  expect(await page.getByRole("button", { name: "Send now" }).isDisabled()).toBe(true);
  expect(await page.getByRole("button", { name: "Full refresh" }).isDisabled()).toBe(true);
  expect(await page.getByRole("button", { name: "Test chirp" }).isEnabled()).toBe(true);
  await ctx.close();
});

// A volume change restarts the display, so it waits for Apply; Cancel puts the saved value back.
test("a volume change waits for Apply and Cancel undoes it", async () => {
  const { ctx, page } = await open(browser, site.url);
  const alerts = page.getByRole("region", { name: "Alerts" });
  const vol = page.locator("#vol"), apply = alerts.getByRole("button", { name: "Apply and restart" });
  const set = (v: number) => vol.evaluate((el, v) => ((el as HTMLInputElement).value = String(v), el.dispatchEvent(new Event("input"))), v);
  expect(await apply.isHidden()).toBe(true);
  await set(20);
  expect(await page.locator("#vol-out").textContent()).toBe("20");
  await alerts.getByRole("button", { name: "Cancel" }).click();
  expect(await vol.inputValue()).toBe("10");
  expect(await apply.isHidden()).toBe(true);
  await set(20);
  await apply.click();
  await alerts.getByText("Saved, display restarts").waitFor();
  expect(await apply.isHidden()).toBe(true);
  await ctx.close();
});

// The Try again button hides when the send starts: the focus must go to a shown control, not to BODY.
test("a keyboard Try again keeps the focus on a control", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&link=not_found");
  const retry = page.getByRole("button", { name: "Try again" });
  await retry.waitFor();
  await retry.focus();
  await page.keyboard.press("Enter");
  await eventually(async () => expect(await retry.isHidden()).toBe(true));
  expect(await page.evaluate(() => document.activeElement?.tagName)).not.toBe("BODY");
  await ctx.close();
});

// A file error shows at the start; the first good save makes it old, so it goes.
test("the settings file error goes after a good save", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&data=slow");
  const note = page.getByText("The settings file has an error");
  await note.waitFor();
  await page.getByRole("region", { name: "Display" }).getByText("Hide secrets in commands").click();
  await page.getByRole("region", { name: "Display" }).getByText("Saved").waitFor();
  await eventually(async () => expect(await note.count()).toBe(0));
  await ctx.close();
});
