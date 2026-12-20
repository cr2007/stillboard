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

// The real app answers its first calls later than the fake: nothing may read the status before it comes,
// and the rail must not show a false state in that time.
test("a slow first status shows Starting and gives no console error", async () => {
  const { ctx, page, problems } = await open(browser, site.url, "nobar&startms=800", undefined, false);
  await page.getByRole("heading", { name: "On the display" }).waitFor();
  expect(await page.locator("#st-conn").textContent()).toBe("Starting");
  expect(await page.locator(".facts").evaluate((e) => getComputedStyle(e).visibility)).toBe("hidden");
  await page.waitForTimeout(1200);
  expect(await page.locator("#st-conn").textContent()).toBe("Connected");
  expect(problems).toEqual([]);
  await ctx.close();
});

test("a window that cannot start says so and leaves Starting", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&nostart", undefined, false);
  await page.getByRole("alert").filter({ hasText: "The window could not start: the service did not answer" }).waitFor();
  expect(await page.locator("#st-conn").textContent()).toBe("Not connected");
  expect(await page.evaluate(() => document.documentElement.dataset.link)).toBe("idle");
  expect(await page.getByRole("button", { name: "Try again" }).isHidden()).toBe(true);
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

// A failed save puts the control back and shows the error as Go sends it, with "Not saved:" once in front.
test("a failed save puts the control back and shows the whole error", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&data=mid");
  const display = page.getByRole("region", { name: "Display" });
  const mask = display.getByRole("checkbox", { name: "Hide secrets in commands" });
  expect(await mask.isChecked()).toBe(true);
  await display.getByText("Hide secrets in commands").click();
  const saved = display.locator('.saved[data-tone="error"]');
  await eventually(async () => expect(await saved.textContent()).toMatch(/^Not saved: open \/home\/.*\/config-2718281828\.tmp: read-only file system$/));
  expect(await mask.isChecked()).toBe(true);
  // a view row is drawn again after the failure, and still shows it
  await page.locator('[data-key="stocks-on"] + span').click();
  await page.getByRole("region", { name: "Views" }).locator('.saved[data-tone="error"]').getByText("Not saved:").waitFor();
  await ctx.close();
});

// A field with its own help line shows its error there, next to the field.
test("a bad fetch time shows its error by the field", async () => {
  const { ctx, page } = await open(browser, site.url);
  const at = page.locator("#fetch-at");
  await at.fill("");
  await at.blur();
  await page.locator("#fetch-at-err").getByText("Use a time as HH:MM").waitFor();
  expect(await at.getAttribute("aria-invalid")).toBe("true");
  expect(await at.getAttribute("aria-describedby")).toBe("fetch-at-err");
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

// In one column the Tab order must follow the page from top to bottom, and each control shows a focus ring.
test("Tab moves down the page with a visible focus ring", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar", { width: 390, height: 844 });
  // WebKit on macOS moves Tab only between text fields; Option+Tab reaches every control, as in Safari.
  const tab = process.platform === "darwin" && process.env.E2E_BROWSER === "webkit" ? "Alt+Tab" : "Tab";
  const seen: string[] = [];
  let top = -Infinity;
  for (let i = 0; i < 120; i++) {
    await page.keyboard.press(tab);
    const at = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement;
      const w = window as unknown as { seen?: WeakSet<Element> };
      w.seen ??= new WeakSet();
      if (el === document.body || w.seen.has(el)) return null; // the focus left the page or went round
      w.seen.add(el);
      // a switch or radio draws its ring on a parent or a sibling
      const near = [el, el.parentElement, el.nextElementSibling].filter(Boolean) as Element[];
      const ring = near.some((e) => {
        const s = getComputedStyle(e);
        return s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0;
      });
      const r = el.getBoundingClientRect();
      return { id: el.id || el.dataset.key || el.getAttribute("aria-label") || el.textContent!.trim(), ring, top: r.top + scrollY, h: r.height };
    });
    if (!at) break;
    expect({ id: at.id, ring: at.ring }).toEqual({ id: at.id, ring: true });
    // a control on the same row may sit a little higher than the one before it, never a row higher
    expect({ id: at.id, up: at.top + at.h / 2 < top }).toEqual({ id: at.id, up: false });
    top = Math.max(top, at.top);
    seen.push(at.id);
  }
  expect(seen.length).toBeGreaterThan(20);
  // the time field gets no :focus-visible in WebKit (3c58ade): CI runs this test on WebKit, so it must be reached
  expect(seen).toContain("fetch-at");
  await ctx.close();
});

// Layout faults that came back before: a cut state label in a short window, settings in one column on a wide
// window, a horizontal scroll in a narrow window, and a ticker symbol or a unit text that wraps.
test("the layout holds in a short, a wide and a narrow window", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&data=worst", { width: 1280, height: 530 });
  const cut = await page.locator(".state").evaluate((e) => e.querySelector("#st-conn")!.getBoundingClientRect().bottom - e.getBoundingClientRect().bottom);
  expect(cut).toBeLessThanOrEqual(0);
  const cols = await page.locator(".settings__col").evaluateAll((c) => c.map((e) => e.getBoundingClientRect().left));
  expect(cols.length).toBe(2);
  expect(cols[1]! - cols[0]!).toBeGreaterThan(100);
  await page.setViewportSize({ width: 320, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
  expect(await page.getByRole("button", { name: /^Send/ }).isVisible()).toBe(true);
  const lines = await page.locator(".tickers__sym, .unit span").evaluateAll((els) =>
    els.map((e) => {
      const r = document.createRange();
      r.selectNodeContents(e);
      return { text: e.textContent, lines: new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size, cut: e.scrollWidth > e.clientWidth };
    }),
  );
  expect(lines.filter((l) => l.lines !== 1 || l.cut)).toEqual([]);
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

// The loop reads a press only between passes, so a press waits up to 100 s before the window calls it lost.
test("a press that the loop never takes ends after 100 s", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&data=worst");
  await page.clock.install();
  const send = page.getByRole("button", { name: /^Send/ });
  await send.click();
  await page.clock.fastForward(99_000);
  expect(await send.getAttribute("aria-disabled")).toBe("true");
  await page.clock.fastForward(2_000);
  await page.getByRole("alert").filter({ hasText: "The display did not start the command. Try again." }).waitFor();
  expect(await send.getAttribute("aria-disabled")).toBeNull();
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

// The pressed button of a row leaves the page at once. That once stopped every later save with no message.
test("a save works after a press on a control that leaves the page", async () => {
  const { ctx, page, problems } = await open(browser, site.url);
  const stocks = page.getByRole("region", { name: "Stocks" }), views = page.getByRole("region", { name: "Views" });
  const display = page.getByRole("region", { name: "Display" });
  const saved = () => page.evaluate(() => {
    let c!: { display: { refresh_gap_s: number } };
    (window as unknown as { fake: { edit(f: (x: typeof c) => void): void } }).fake.edit((x) => (c = x));
    return c.display.refresh_gap_s;
  });
  const gap = async (n: number) => {
    await display.getByLabel("Refresh gap").fill(String(n));
    await display.getByLabel("Refresh gap").press("Tab");
    await eventually(async () => expect(await saved()).toBe(n), 1500);
  };
  await stocks.getByRole("textbox", { name: "Add a ticker" }).fill("AAPL");
  await stocks.getByRole("button", { name: "Add" }).click();
  await stocks.getByRole("button", { name: "Remove AAPL" }).click();
  await stocks.getByText("Saved").waitFor();
  await gap(41);
  // two presses in the list before the first save ends
  await views.evaluate((el) => {
    const down = () => el.querySelector<HTMLButtonElement>('[data-key="agents-down"]')!;
    down().click();
    down().click();
  });
  await gap(42);
  expect(problems).toEqual([]);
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


/** The console handle of the fake page (src/fake.ts). */
type Fake = { fake: { file(): { display: { refresh_gap_s: number }; alerts: { volume: number } }; edit(f: (c: never) => void): void; afterNextRead(f: (c: never) => void): void; failNextSave(t: string): void; lost: boolean } };

// The second change is the last one the person made: it must reach the file, and the field must show it (A4).
test("a failed change and a fast second change: the field and the file hold the second value", async () => {
  const { ctx, page } = await open(browser, site.url);
  await page.evaluate(() => {
    const k = (window as unknown as Fake).fake, el = document.querySelector<HTMLInputElement>("#gap-s")!;
    k.failNextSave("write config.json: no space left on device");
    for (const v of ["40", "50"]) {
      el.value = v;
      el.dispatchEvent(new Event("change"));
    }
  });
  const display = page.getByRole("region", { name: "Display" });
  await display.getByText("Saved").waitFor();
  expect(await page.locator("#gap-s").inputValue()).toBe("50");
  expect(await page.evaluate(() => (window as unknown as Fake).fake.file().display.refresh_gap_s)).toBe(50);
  await ctx.close();
});

// A good save of another control must not hide the error of a failed save (A4).
test("a good save does not hide the error of another control", async () => {
  const { ctx, page } = await open(browser, site.url);
  const display = page.getByRole("region", { name: "Display" });
  await page.evaluate(() => (window as unknown as Fake).fake.failNextSave("write config.json: no space left on device"));
  await display.getByText("Hide secrets in commands").click();
  await display.locator('.saved[data-tone="error"]').getByText("Not saved:").waitFor();
  await page.locator("#gap-s").fill("45");
  await page.locator("#gap-s").blur();
  await eventually(async () => expect(await page.evaluate(() => (window as unknown as Fake).fake.file().display.refresh_gap_s)).toBe(45));
  expect(await display.locator('.saved[data-tone="error"]').count()).toBe(1);
  await ctx.close();
});

// A hand edit between the read and the save of a change stays in the file (A6).
test("a hand edit between the read and the save is kept", async () => {
  const { ctx, page } = await open(browser, site.url);
  await page.evaluate(() => (window as unknown as Fake).fake.afterNextRead((c: { display: { refresh_gap_s: number } }) => (c.display.refresh_gap_s = 120)));
  const display = page.getByRole("region", { name: "Display" });
  await display.getByText("Hide secrets in commands").click();
  await display.getByText("Saved").waitFor();
  const file = await page.evaluate(() => (window as unknown as Fake).fake.file() as unknown as { display: { refresh_gap_s: number }; board: { mask_secrets: boolean } });
  expect(file.display.refresh_gap_s).toBe(120);
  expect(file.board.mask_secrets).toBe(false);
  await ctx.close();
});

// A hand edit while the window is open shows in the form at the next status (A9).
test("a hand edit of the file shows in the open form", async () => {
  const { ctx, page } = await open(browser, site.url);
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c: { display: { refresh_gap_s: number } }) => (c.display.refresh_gap_s = 120)));
  await eventually(async () => expect(await page.locator("#gap-s").inputValue()).toBe("120"));
  await ctx.close();
});

// A volume that the display did not take is not saved: the error shows, and Apply works again (A8).
test("a volume that the display does not take shows the error and can be applied again", async () => {
  const { ctx, page } = await open(browser, site.url);
  const alerts = page.getByRole("region", { name: "Alerts" });
  const vol = page.locator("#vol"), apply = alerts.getByRole("button", { name: "Apply and restart" });
  const set = (v: number) => vol.evaluate((el, v) => ((el as HTMLInputElement).value = String(v), el.dispatchEvent(new Event("input"))), v);
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  await set(20);
  await apply.click();
  await alerts.locator('.saved[data-tone="error"]').getByText("display not found").waitFor();
  expect(await apply.isVisible()).toBe(true);
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = false));
  await apply.click();
  await alerts.getByText("Saved, display restarts").waitFor();
  expect(await apply.isHidden()).toBe(true);
  await ctx.close();
});

/** markOf gives the tone and the text of the "Saved" mark of the group of the control `id`. */
const markOf = (page: import("playwright").Page, id: string) =>
  page.evaluate((id) => {
    const s = document.getElementById(id)!.closest(".group")!.querySelector<HTMLElement>(".saved")!;
    return { tone: s.dataset.tone, text: s.textContent };
  }, id);

// A good save of the control that failed replaces its error: the mark keeps only the error of another control.
test("a good save after a failed save of the same control shows Saved", async () => {
  const { ctx, page } = await open(browser, site.url);
  await page.evaluate(() => (window as unknown as Fake).fake.failNextSave("write config.json: no space left on device"));
  await page.locator("#gap-s").fill("40");
  await page.locator("#gap-s").blur();
  await eventually(async () => expect(await markOf(page, "gap-s")).toEqual({ tone: "error", text: "Not saved: write config.json: no space left on device" }));
  await page.locator("#gap-s").fill("41");
  await page.locator("#gap-s").blur();
  await eventually(async () => expect(await markOf(page, "gap-s")).toEqual({ tone: "", text: "Saved" }));
  await ctx.close();
});

// A failed save of one control puts the controls back, but not the field that the person types in now.
test("a failed save does not undo the typing in another field", async () => {
  const { ctx, page } = await open(browser, site.url);
  await page.locator("#gap-s").fill("45"); // the focus stays in the field
  await page.evaluate(() => {
    (window as unknown as Fake).fake.failNextSave("write config.json: no space left on device");
    document.querySelector<HTMLInputElement>("#mask")!.click(); // a click with no focus change
  });
  await eventually(async () => expect((await markOf(page, "mask")).tone).toBe("error"));
  expect(await page.locator("#gap-s").inputValue()).toBe("45");
  await page.locator("#gap-s").blur();
  await eventually(async () => expect(await page.evaluate(() => (window as unknown as Fake).fake.file().display.refresh_gap_s)).toBe(45));
  await ctx.close();
});
