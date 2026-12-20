// The window tests: one test for each task that a person does, plus the keyboard and the layout checks.
// Each test runs on the fake page (src/fake.ts); `window.fake` changes its file and its next answers.
import { afterAll, beforeAll, expect, test } from "bun:test";
import type { Browser, Page } from "playwright";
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

/** The part of config.json that the tests read. */
type File = { display: { refresh_gap_s: number }; board: { mask_secrets: boolean } };
/** The console handle of the fake page (src/fake.ts). */
type Fake = { fake: { file(): File; edit(f: (c: File) => void): void; afterNextRead(f: (c: File) => void): void; failNextSave(t: string): void; lost: boolean } };

/** fileGap gives refresh_gap_s from the file of the fake. */
const fileGap = (page: Page) => page.evaluate(() => (window as unknown as Fake).fake.file().display.refresh_gap_s);

/** markOf gives the tone and the text of the "Saved" mark of the group of the control `id`. */
const markOf = (page: Page, id: string) =>
  page.evaluate((id) => {
    const s = document.getElementById(id)!.closest(".group")!.querySelector<HTMLElement>(".saved")!;
    return { tone: s.dataset.tone, text: s.textContent };
  }, id);

/** setVolume moves the volume slider to `v`, as a drag does. */
const setVolume = (page: Page, v: number) =>
  page.locator("#vol").evaluate((el, v) => ((el as HTMLInputElement).value = String(v), el.dispatchEvent(new Event("input"))), v);

// The real app answers its first calls later than the fake: nothing may read the status before it comes, and the rail
// must not show a false state in that time. A window whose service does not answer says so.
test("start: the page loads, draws the frame, waits for a slow status and says when it cannot start", async () => {
  // Step 1: a normal start has no console error, no failed request, and a frame with dark pixels.
  const { ctx, page, problems } = await open(browser, site.url);
  await page.waitForLoadState("networkidle");
  await page.getByRole("heading", { name: "On the display" }).waitFor();
  await page.getByRole("img", { name: "The frame on the display" }).waitFor();
  await page.waitForFunction(() => {
    const c = document.querySelector<HTMLCanvasElement>("#frame")!;
    const d = c.getContext("2d")!.getImageData(0, 0, c.width, c.height).data;
    let dark = 0;
    for (let i = 0; i < d.length; i += 4) if (d[i]! < 128 && d[i + 3]! > 0) dark++;
    return dark > 100;
  });
  expect(problems).toEqual([]);
  await ctx.close();

  // Step 2: a slow first status shows Starting, then the state.
  const slow = await open(browser, site.url, "nobar&startms=800", undefined, false);
  await slow.page.getByRole("heading", { name: "On the display" }).waitFor();
  expect(await slow.page.locator("#st-conn").textContent()).toBe("Starting");
  expect(await slow.page.locator(".facts").evaluate((e) => getComputedStyle(e).visibility)).toBe("hidden");
  await slow.page.waitForTimeout(1200);
  expect(await slow.page.locator("#st-conn").textContent()).toBe("Connected");
  expect(slow.problems).toEqual([]);
  await slow.ctx.close();

  // Step 3: a service that does not answer gives the alert and leaves Starting.
  const dead = await open(browser, site.url, "nobar&nostart", undefined, false);
  await dead.page.getByRole("alert").filter({ hasText: "The window could not start: the service did not answer" }).waitFor();
  expect(await dead.page.locator("#st-conn").textContent()).toBe("Not connected");
  expect(await dead.page.evaluate(() => document.documentElement.dataset.link)).toBe("idle");
  expect(await dead.page.getByRole("button", { name: "Try again" }).isHidden()).toBe(true);
  await dead.ctx.close();
});

// The loop reads a press only between passes, so a press waits up to 100 s before the window calls it lost.
test("send now: the button is busy until the result, and a press that the loop never takes ends after 100 s", async () => {
  const { ctx, page } = await open(browser, site.url);
  const send = page.getByRole("button", { name: /^Send/ }); // the label changes while it runs: "Sending 1 s"
  await send.click();
  await eventually(async () => expect(await send.getAttribute("aria-disabled")).toBe("true"));
  await eventually(async () => expect(await send.getAttribute("aria-disabled")).toBeNull(), 10_000);
  await ctx.close();

  const lost = await open(browser, site.url, "nobar&data=worst");
  await lost.page.clock.install();
  const press = lost.page.getByRole("button", { name: /^Send/ });
  await press.click();
  await lost.page.clock.fastForward(99_000);
  expect(await press.getAttribute("aria-disabled")).toBe("true");
  await lost.page.clock.fastForward(2_000);
  await lost.page.getByRole("alert").filter({ hasText: "The display did not start the command. Try again." }).waitFor();
  expect(await press.getAttribute("aria-disabled")).toBeNull();
  await lost.ctx.close();
});

// A hand edit of the file shows in the open form (A9), and a hand edit between the read and the save stays (A6).
// The fake cannot keep a theme over a reload, so the theme check reads the scheme that the page asks for.
test("change a setting: it saves, refuses a bad value by its field, sets the theme and keeps hand edits", async () => {
  const { ctx, page } = await open(browser, site.url);
  const display = page.getByRole("region", { name: "Display" });
  // Step 1: a radio saves and the rail shows the new mode. The radio input lies over its label: force skips that check.
  await display.getByRole("radio", { name: "Held link" }).check({ force: true });
  await display.getByText("Saved", { exact: true }).waitFor();
  await eventually(async () => expect(await page.locator("#st-mode").textContent()).toMatch(/held/i));
  // Step 2: a value that the backend refuses shows an error tone; a field with a help line shows its error there.
  const gap = page.getByLabel("Refresh gap");
  await gap.fill("9999");
  await gap.blur();
  await display.locator('.saved[data-tone="error"]').waitFor();
  const at = page.locator("#fetch-at");
  await at.fill("");
  await at.blur();
  await page.locator("#fetch-at-err").getByText("Use a time as HH:MM").waitFor();
  expect(await at.getAttribute("aria-invalid")).toBe("true");
  expect(await at.getAttribute("aria-describedby")).toBe("fetch-at-err");
  // Step 3: the theme sets the color scheme of the page.
  const scheme = () => page.evaluate(() => document.documentElement.style.colorScheme);
  const theme = page.getByRole("group", { name: "Theme" });
  for (const [name, want] of [["Light", "light"], ["Dark", "dark"], ["System", "light dark"]]) {
    await theme.getByRole("radio", { name }).check({ force: true });
    await eventually(async () => expect(await scheme()).toBe(want!));
  }
  // Step 4: hand edits of the file. The form waits while the focus is in a control.
  await page.evaluate(() => (document.activeElement as HTMLElement).blur());
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.display.refresh_gap_s = 120)));
  await eventually(async () => expect(await page.locator("#gap-s").inputValue()).toBe("120"));
  await page.evaluate(() => (window as unknown as Fake).fake.afterNextRead((c) => (c.display.refresh_gap_s = 130)));
  await display.getByText("Hide secrets in commands").click();
  await eventually(async () => expect(await page.evaluate(() => (window as unknown as Fake).fake.file().board.mask_secrets)).toBe(false));
  expect(await fileGap(page)).toBe(130);
  await ctx.close();

  // Step 5: the error of a bad settings file shows at the start and goes after a good save.
  const bad = await open(browser, site.url, "nobar&data=slow");
  const note = bad.page.getByText("The settings file has an error");
  await note.waitFor();
  await bad.page.getByRole("region", { name: "Display" }).getByText("Hide secrets in commands").click();
  await bad.page.getByRole("region", { name: "Display" }).getByText("Saved", { exact: true }).waitFor();
  await eventually(async () => expect(await note.count()).toBe(0));
  await bad.ctx.close();
});

// A failed save puts the control back and shows the error as Go sends it, with "Not saved:" once in front. A later
// change is the one the person wants (A4): it reaches the file and does not hide the error of another control. The
// field that the person types in keeps its text, and a good save of the control that failed shows Saved.
test("a failed save: the control goes back, the error stays, and the next change still saves", async () => {
  // Step 1: a read-only file refuses each save; a view row drawn again still shows its error.
  const ro = await open(browser, site.url, "nobar&data=mid");
  const roDisplay = ro.page.getByRole("region", { name: "Display" });
  const mask = roDisplay.getByRole("checkbox", { name: "Hide secrets in commands" });
  expect(await mask.isChecked()).toBe(true);
  await roDisplay.getByText("Hide secrets in commands").click();
  const failed = roDisplay.locator('.saved[data-tone="error"]');
  await eventually(async () => expect(await failed.textContent()).toMatch(/^Not saved: open \/home\/.*\/config-2718281828\.tmp: read-only file system$/));
  expect(await mask.isChecked()).toBe(true);
  await ro.page.locator('[data-key="stocks-on"] + span').click();
  await ro.page.getByRole("region", { name: "Views" }).locator('.saved[data-tone="error"]').getByText("Not saved:").waitFor();
  await ro.ctx.close();

  // Step 2: a failed change and a fast second change: the field and the file hold the second value.
  const { ctx, page } = await open(browser, site.url);
  const display = page.getByRole("region", { name: "Display" });
  await page.evaluate(() => {
    const el = document.querySelector<HTMLInputElement>("#gap-s")!;
    (window as unknown as Fake).fake.failNextSave("write config.json: no space left on device");
    for (const v of ["40", "50"]) {
      el.value = v;
      el.dispatchEvent(new Event("change"));
    }
  });
  await eventually(async () => expect(await markOf(page, "gap-s")).toEqual({ tone: "", text: "Saved" }));
  expect(await page.locator("#gap-s").inputValue()).toBe("50");
  expect(await fileGap(page)).toBe(50);
  // Step 3: a failed save of another control does not undo the typing in a field, and a good save does not hide it.
  await page.locator("#gap-s").fill("45"); // the focus stays in the field
  await page.evaluate(() => {
    (window as unknown as Fake).fake.failNextSave("write config.json: no space left on device");
    document.querySelector<HTMLInputElement>("#mask")!.click(); // a click with no focus change
  });
  await eventually(async () => expect((await markOf(page, "mask")).tone).toBe("error"));
  expect(await page.locator("#gap-s").inputValue()).toBe("45");
  await page.locator("#gap-s").blur();
  await eventually(async () => expect(await fileGap(page)).toBe(45));
  expect(await display.locator('.saved[data-tone="error"]').count()).toBe(1);
  await ctx.close();
});

// The pressed button of a row leaves the page at once. That once stopped every later save with no message.
test("edit a list: views turn on and off, tickers add, refuse, move and remove, and saves go on", async () => {
  const { ctx, page, problems } = await open(browser, site.url);
  // Step 1: the views list has all views; a view that is on can be shown now.
  const list = page.getByRole("list").filter({ has: page.getByRole("checkbox", { name: "Agents" }) });
  expect(await list.getByRole("listitem").count()).toBe(5);
  const on = page.getByRole("checkbox", { name: "Stocks" });
  expect(await on.isChecked()).toBe(false);
  await on.check();
  const show = page.getByRole("button", { name: "Show Stocks now" });
  await show.waitFor();
  await on.uncheck();
  await show.waitFor({ state: "hidden" });

  // Step 2: tickers.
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
  await stocks.getByText("Saved", { exact: true }).waitFor();
  // a removed row gives the focus to the next Remove, else the one before
  await stocks.getByRole("button", { name: "Remove AAPL" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT"]));
  await eventually(async () => expect(await page.evaluate(() => document.activeElement?.getAttribute("aria-label"))).toBe("Remove MSFT"));

  // Step 3: after a press on a control that leaves the page, the next saves still go out.
  const gap = async (n: number) => {
    await page.getByLabel("Refresh gap").fill(String(n));
    await page.getByLabel("Refresh gap").press("Tab");
    await eventually(async () => expect(await fileGap(page)).toBe(n), 1500);
  };
  await field.fill("AAPL");
  await stocks.getByRole("button", { name: "Add" }).click();
  await stocks.getByRole("button", { name: "Remove AAPL" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT"]));
  await gap(41);
  await page.getByRole("region", { name: "Views" }).evaluate((el) => { // two presses before the first save ends
    const down = () => el.querySelector<HTMLButtonElement>('[data-key="agents-down"]')!;
    down().click();
    down().click();
  });
  await gap(42);
  expect(problems).toEqual([]);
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

// A volume change restarts the display, so it waits for Apply. A volume that the display did not take is not saved:
// the error shows, and Apply works again (A8).
test("apply a volume: Cancel undoes it, Apply saves it, and a lost display lets it apply again", async () => {
  const { ctx, page } = await open(browser, site.url);
  const alerts = page.getByRole("region", { name: "Alerts" });
  const apply = alerts.getByRole("button", { name: "Apply and restart" });
  // Step 1: Cancel puts the saved value back.
  expect(await apply.isHidden()).toBe(true);
  await setVolume(page, 20);
  expect(await page.locator("#vol-out").textContent()).toBe("20");
  await alerts.getByRole("button", { name: "Cancel" }).click();
  expect(await page.locator("#vol").inputValue()).toBe("10");
  expect(await apply.isHidden()).toBe(true);
  // Step 2: a display that is not found refuses it; the next Apply saves it.
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  await setVolume(page, 20);
  await apply.click();
  await alerts.locator('.saved[data-tone="error"]').getByText("display not found").waitFor();
  expect(await apply.isVisible()).toBe(true);
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = false));
  await apply.click();
  await alerts.getByText("Saved, display restarts").waitFor();
  expect(await apply.isHidden()).toBe(true);
  await ctx.close();
});

// The Try again button hides when the send starts: the focus must go to a shown control, not to BODY.
test("the alert: a display that is not found locks Send now, and a keyboard Try again keeps the focus", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&link=not_found");
  const alert = page.getByRole("alert").filter({ hasText: "Display not found" });
  await alert.waitFor();
  const retry = alert.getByRole("button", { name: "Try again" });
  expect(await retry.isVisible()).toBe(true);
  expect(await page.getByRole("button", { name: "Send now" }).isDisabled()).toBe(true);
  expect(await page.getByRole("button", { name: "Full refresh" }).isDisabled()).toBe(true);
  expect(await page.getByRole("button", { name: "Test chirp" }).isEnabled()).toBe(true);
  await retry.focus();
  await page.keyboard.press("Enter");
  await eventually(async () => expect(await retry.isHidden()).toBe(true));
  expect(await page.evaluate(() => document.activeElement?.tagName)).not.toBe("BODY");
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
