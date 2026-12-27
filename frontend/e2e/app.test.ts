// The window tests: one test for each task that a person does, plus the keyboard and the layout checks.
// Each test runs on the fake page (src/fake.ts); `window.fake` changes its file and its next answers.
import { afterAll, beforeAll, expect, test } from "bun:test";
import type { Browser, Page } from "playwright";
import { axe, eventually, launch, open, startPage } from "./harness";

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
type File = { display: { refresh_gap_s: number }; board: { mask_secrets: boolean }; alerts: { chirp: boolean; gap_min: number; volume: number }; app: { theme: string }; views: { name: string; tickers?: string[] }[] };
/** The console handle of the fake page (src/fake.ts). */
type Fake = { fake: { file(): File; edit(f: (c: File) => void, error?: string): void; afterNextRead(f: (c: File) => void): void; failNextSave(t: string): void; set(s: object): void; lost: boolean; refuses: string; previews: number; asked: number; full: string; holds: string; frame(w: number, h: number): Promise<void> } };

/** fileGap gives refresh_gap_s from the file of the fake. */
const fileGap = (page: Page) => page.evaluate(() => (window as unknown as Fake).fake.file().display.refresh_gap_s);
/** fileTickers gives the tickers of the stocks view from the file of the fake. */
const fileTickers = (page: Page) => page.evaluate(() => (window as unknown as Fake).fake.file().views.find((v) => v.name === "stocks")!.tickers);
/** fileVolume gives the volume from the file of the fake. */
const fileVolume = (page: Page) => page.evaluate(() => (window as unknown as Fake).fake.file().alerts.volume);

/** markOf gives the tone and the text of the live region that says the result of a change of the control `id`. */
const markOf = (page: Page, id: string) =>
  page.evaluate((id) => {
    const s = document.getElementById(id)!.closest(".group")!.querySelector<HTMLElement>(".saved")!;
    return { tone: s.dataset.tone, text: s.textContent };
  }, id);

/** pane selects the tab `name` and gives its tabpanel. A control in another pane is hidden: select its pane first. */
const pane = async (page: Page, name: string) => {
  await page.getByRole("tab", { name, exact: true }).click();
  return page.getByRole("tabpanel", { name, exact: true });
};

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
  // the outline: the wordmark is the one h1, a switch is a switch, and a unit is in the description of its field
  const tree = await page.locator("body").ariaSnapshot();
  for (const line of ["- banner:", '- heading "stillboard" [level=1]', "- main:", '- region "Settings":', '- switch "Hide secrets in commands"', '- heading "On the display" [level=2]'])
    expect(tree).toContain(line);
  // one setting has one name: the fact in the rail is the legend in the Display pane
  expect(await page.locator(".facts dt").nth(2).textContent()).toBe(await page.locator("#s-display legend").first().textContent());
  // the preview comes before the settings: the window opens to check the state and the last frame
  expect(tree.indexOf('- heading "On the display" [level=2]')).toBeLessThan(tree.indexOf('- region "Settings":'));
  expect(await page.getByRole("spinbutton", { name: "Pushed in the last", description: /days/ }).count()).toBe(1);
  await pane(page, "Display");
  expect(await page.getByRole("spinbutton", { name: "Full refresh after", description: /partial refreshes/ }).count()).toBe(1);
  expect(await axe(page)).toEqual([]);
  expect(problems).toEqual([]); // axe works under the page CSP
  await ctx.close();

  // Step 2: a slow first status shows Starting, then the state. In a narrow rail no fact moves when the values come (10de8ed).
  const slow = await open(browser, site.url, "nobar&startms=800", { width: 800, height: 800 }, false);
  await slow.page.getByRole("heading", { name: "On the display" }).waitFor();
  await slow.page.evaluate(() => document.fonts.ready.then(() => {}));
  const places = () => slow.page.locator(".facts > div").evaluateAll((ds) => ds.map((d) => [d.getBoundingClientRect().x, d.getBoundingClientRect().y]));
  const empty = await places();
  expect(await slow.page.locator("#st-conn").textContent()).toBe("Starting");
  expect(await slow.page.locator(".facts").evaluate((e) => getComputedStyle(e).visibility)).toBe("hidden");
  await slow.page.waitForTimeout(1200);
  expect(await slow.page.locator("#st-conn").textContent()).toBe("Connected");
  expect(await places()).toEqual(empty);
  expect(slow.problems).toEqual([]);
  await slow.ctx.close();

  // Step 3: a service that does not answer gives the alert and leaves Starting.
  const dead = await open(browser, site.url, "nobar&nostart", undefined, false);
  await dead.page.getByRole("alert").filter({ hasText: "The window could not start: the service did not answer" }).waitFor();
  expect(await dead.page.locator("#st-conn").textContent()).toBe("Not connected");
  expect(await dead.page.evaluate(() => document.documentElement.dataset.link)).toBe("idle");
  expect(await dead.page.getByRole("button", { name: "Try again" }).isHidden()).toBe(true);
  await dead.ctx.close();

  // Step 4: the first connect brings the display name into the rail and moves no fact.
  const idle = await open(browser, site.url, "nobar&data=empty", undefined, false);
  await idle.page.locator("#st-conn", { hasText: "Not connected" }).waitFor();
  await idle.page.evaluate(() => document.fonts.ready.then(() => {}));
  const tops = () => idle.page.locator(".facts > div").evaluateAll((ds) => ds.map((d) => d.getBoundingClientRect().y));
  const before = await tops();
  await idle.page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "connected", Name: "OD-desk" }));
  await idle.page.getByText("OD-desk").waitFor();
  expect(await tops()).toEqual(before);
  // nothing was sent: the head over the frame does not say "On the display"
  expect(await idle.page.getByRole("heading", { level: 2, name: "Preview, not sent" }).count()).toBe(1);
  await idle.ctx.close();

  // Step 5: the overlay switch shows a preview that is not sent, and off shows the sent frame again.
  const over = await open(browser, site.url);
  const sw = over.page.getByText('Preview the "needs you" overlay', { exact: true }); // the state name has its marks
  const pixels = () => over.page.locator("#frame").evaluate((c) => (c as HTMLCanvasElement).toDataURL());
  await over.page.waitForLoadState("networkidle");
  const sent = await pixels();
  await sw.click();
  await over.page.getByRole("img", { name: 'Preview of the "needs you" overlay' }).waitFor();
  await over.page.getByText("Preview only, not sent").waitFor();
  expect(await over.page.locator("#panel-head").textContent()).toBe("Preview, not sent");
  await eventually(async () => expect((await pixels()) === sent).toBe(false)); // the overlay is painted
  await sw.click();
  await over.page.getByRole("img", { name: "The frame on the display" }).waitFor();
  expect(await over.page.locator("#panel-head").textContent()).toBe("On the display");
  await over.ctx.close();

  // Step 6: the replay of a full refresh never flashes black and white (WCAG 2.3.1): each image put on the panel
  // canvas keeps some paper and some ink, and one is a half-tone.
  const flash = await open(browser, site.url);
  await flash.page.waitForLoadState("networkidle");
  await flash.page.evaluate(() => {
    const w = window as unknown as { shares: number[] };
    w.shares = [];
    const put = CanvasRenderingContext2D.prototype.putImageData;
    CanvasRenderingContext2D.prototype.putImageData = function (this: CanvasRenderingContext2D, img: ImageData, x: number, y: number) {
      let dark = 0;
      for (let i = 0; i < img.data.length; i += 4) if (img.data[i]! < 128) dark++;
      if (this.canvas.id === "frame") w.shares.push(dark / (img.data.length / 4));
      Reflect.apply(put, this, [img, x, y]); // call() takes only the 7-argument overload
    };
  });
  const shares = () => flash.page.evaluate(() => (window as unknown as { shares: number[] }).shares);
  await flash.page.evaluate(() => (window as unknown as { fake: { frame(w: number, h: number, r: string): Promise<void> } }).fake.frame(800, 480, "full"));
  await eventually(async () => expect((await shares()).length).toBe(4)); // three steps of the replay, then the frame
  const all = await shares();
  expect(all.filter((s) => s < 0.02 || s > 0.85)).toEqual([]);
  expect(Math.max(...all)).toBeGreaterThan(0.4);
  await flash.ctx.close();

  // Step 7: the bar of a connecting link runs for 5 s at most, then rests where reduced motion puts it (WCAG 2.2.2).
  const sweep = await open(browser, site.url, "nobar&data=small");
  const rest = () => sweep.page.evaluate(() => getComputedStyle(document.querySelector(".state")!, "::before").transform);
  const end = await sweep.page.evaluate(() => {
    const a = document.getAnimations().find((x) => (x as CSSAnimation).animationName === "sweep")!;
    const t = a.effect!.getComputedTiming().endTime;
    if (Number(t) <= 5000) a.finish();
    return t;
  });
  expect(end).toBeLessThanOrEqual(5000);
  const ran = await rest();
  await sweep.page.emulateMedia({ reducedMotion: "reduce" });
  expect(ran).toBe(await rest());
  await sweep.ctx.close();

  // Step 8: with no frame sent yet, the preview follows the statuses, the settings and the view. The same picture is
  // not painted again, so the panel is still while the loop tries.
  const blind = await open(browser, site.url, "nobar&data=empty");
  await blind.page.waitForLoadState("networkidle");
  const picture = () => blind.page.locator("#frame").evaluate((c) => (c as HTMLCanvasElement).toDataURL());
  const asked = () => blind.page.evaluate(() => (window as unknown as Fake).fake.previews);
  const board = await picture();
  await blind.page.evaluate(() => {
    const w = window as unknown as Fake & { paints: number }, put = CanvasRenderingContext2D.prototype.putImageData;
    w.fake.lost = true;
    w.paints = 0;
    CanvasRenderingContext2D.prototype.putImageData = function (this: CanvasRenderingContext2D, img: ImageData, x: number, y: number) {
      if (this.canvas.id === "frame") w.paints++;
      Reflect.apply(put, this, [img, x, y]);
    };
  });
  const start = await asked();
  // one minute of a lost display: 4 tries, each with a status at its start and at its end
  await blind.page.evaluate(() => {
    for (let i = 0; i < 4; i++) for (const Link of ["connecting", "not_found"]) (window as unknown as Fake).fake.set({ Link });
  });
  await blind.page.waitForTimeout(500);
  const minute = { asked: (await asked()) - start, paints: await blind.page.evaluate(() => (window as unknown as { paints: number }).paints) };
  await blind.page.getByText("Hide secrets in commands").click();
  await blind.page.locator(".tag").getByText("Saved", { exact: true }).waitFor();
  await blind.page.waitForTimeout(100); // the status of a save comes after its call returns
  const saved = (await asked()) - start - minute.asked;
  await blind.page.getByRole("checkbox", { name: "Stocks" }).check();
  await blind.page.getByRole("button", { name: "Show Stocks now" }).click();
  await blind.page.getByRole("button", { name: "Show Agents now" }).waitFor();
  await eventually(async () => expect(await blind.page.locator("#st-conn").textContent()).toBe("Not found"), 10_000);
  await blind.page.waitForTimeout(300);
  expect({ minute, saved, moved: (await picture()) !== board }).toEqual({ minute: { asked: 8, paints: 0 }, saved: 1, moved: true });
  expect(await blind.page.locator("#panel-head").textContent()).toBe("Preview, not sent");
  await blind.ctx.close();
});

// The loop reads a press only between passes, so a press waits up to 100 s before the window calls it lost.
test("send now: the button is busy until the result, and a press that the loop never takes ends after 100 s", async () => {
  const { ctx, page } = await open(browser, site.url);
  const send = page.getByRole("button", { name: /^Send/ }); // the label changes while it runs: "Sending 1 s"
  // the hint is the description of the action buttons: at rest it says when a frame goes, and in a send why the others wait
  const says = (name: string, description: RegExp) => page.getByRole("button", { name, description }).count();
  const atRest = await says("Send now", /when the board changes/);
  await pane(page, "Alerts");
  await send.click();
  await eventually(async () => expect(await send.getAttribute("aria-disabled")).toBe("true"));
  expect({ atRest, full: await says("Full refresh", /wait until this ends/), chirp: await says("Test chirp", /wait until this ends/) }).toEqual({ atRest: 1, full: 1, chirp: 1 });
  // the seconds show, but they are not in the name: a screen reader would read the focused button again each second
  await eventually(async () => expect(await send.textContent()).toBe("Sending 1 s"));
  expect(await page.getByRole("button", { name: "Sending", exact: true }).count()).toBe(1);
  await eventually(async () => expect(await send.getAttribute("aria-disabled")).toBeNull(), 10_000);
  // each action button asks for its own service: the refresh kind and the time tell them apart
  const how = page.locator("#meta-how");
  await eventually(async () => expect(await how.textContent()).toBe("Partial refresh, 2.6 s"));
  await page.getByRole("button", { name: "Full refresh" }).click();
  await eventually(async () => expect(await how.textContent()).toBe("Full refresh, 3.4 s"), 10_000);
  expect(await page.getByRole("switch", { name: "Chirp when an AI agent needs you" }).count()).toBe(1);
  const chirp = page.locator("#chirp");
  await eventually(async () => expect(await chirp.getAttribute("aria-disabled")).toBeNull());
  expect(await chirp.getAttribute("aria-describedby")).toBeNull(); // nothing locks it: the hint is not about it
  await chirp.click();
  await eventually(async () => expect(await chirp.textContent()).toBe("Chirp sent"), 10_000);
  await eventually(async () => expect(await chirp.textContent()).toBe("Test chirp"));
  // a chirp that did not play gives an error box by its button, and a refusal leaves the link connected
  const box = page.locator("#chirp-err");
  expect(await box.isHidden()).toBe(true);
  // the answer comes seconds after the press: in a wide and a narrow window it moves nothing below the button
  const below = async () => {
    const tops: number[] = [];
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 800 });
      tops.push(await page.locator("#vol").evaluate((e) => e.getBoundingClientRect().top - document.querySelector("#chirp")!.getBoundingClientRect().top));
    }
    await page.setViewportSize({ width: 1280, height: 800 });
    return tops;
  };
  const rest = await below();
  await page.evaluate(() => ((window as unknown as Fake).fake.refuses = "This display has no buzzer."));
  await chirp.click();
  await box.getByText("This display has no buzzer.").waitFor();
  await eventually(async () => expect(await page.locator("#live").textContent()).toBe("The chirp did not play. This display has no buzzer."));
  const refusal = { link: await page.locator("#st-conn").textContent(), rail: await page.locator("#alert").isVisible(), label: await chirp.textContent(), why: await chirp.getAttribute("aria-describedby") };
  expect(refusal).toEqual({ link: "Connected", rail: false, label: "Test chirp", why: "chirp-why" });
  expect(await below()).toEqual(rest);
  for (const colorScheme of ["dark", "light"] as const) {
    await page.emulateMedia({ colorScheme });
    expect({ colorScheme, faults: await axe(page) }).toEqual({ colorScheme, faults: [] });
  }
  // the next press hides the box at once; a lost display shows there too
  await page.evaluate(() => Object.assign((window as unknown as Fake).fake, { refuses: "", lost: true }));
  await chirp.click();
  expect(await box.isHidden()).toBe(true);
  await box.getByText("The display does not answer.").waitFor();
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = false));
  await ctx.close();

  // an action that only the status reports, as from the tray, locks its button; a refused call frees it again
  const tray = await open(browser, site.url, "nobar&data=small");
  const full = tray.page.locator("#full"), again = tray.page.locator("#send");
  await eventually(async () => expect([await full.getAttribute("aria-disabled"), await full.textContent()]).toEqual(["true", "Refreshing"]));
  await tray.page.evaluate(() => (window as unknown as Fake).fake.set({ Busy: "", Link: "connected" }));
  await eventually(async () => expect(await full.getAttribute("aria-disabled")).toBeNull());
  await again.click();
  await tray.page.getByRole("alert").filter({ hasText: "too many actions wait; try again later" }).waitFor();
  expect(await tray.page.locator("#retry").isHidden()).toBe(true);
  expect([await again.isEnabled(), await again.getAttribute("aria-disabled")]).toEqual([true, null]);
  await tray.ctx.close();

  const lost = await open(browser, site.url, "nobar&data=worst");
  await lost.page.clock.install();
  const press = lost.page.getByRole("button", { name: /^Send/ });
  // after a failed send the loop tries again with no change of the board, so the hint does not name one
  expect(await lost.page.getByRole("button", { name: "Send now", description: "The next frame can wait. See the message below." }).count()).toBe(1);
  await press.click();
  await lost.page.clock.fastForward(99_000);
  expect(await press.getAttribute("aria-disabled")).toBe("true");
  await lost.page.clock.fastForward(2_000);
  await lost.page.getByRole("alert").filter({ hasText: "The display did not start the command. Try again." }).waitFor();
  expect(await press.getAttribute("aria-disabled")).toBeNull();
  expect(await axe(lost.page)).toEqual([]);
  await lost.ctx.close();

  // Copy path keeps its icon and its word after a press: only its label changes, as on Quit
  const copied = await open(browser, site.url);
  await copied.page.clock.install();
  await pane(copied.page, "App");
  const copy = copied.page.locator("#copy");
  await copy.click();
  await eventually(async () => expect(await copy.textContent()).not.toBe("Copy path"));
  await copied.page.clock.runFor(2600);
  expect([await copy.locator("svg").count(), await copy.textContent()]).toEqual([1, "Copy path"]);
  await copied.ctx.close();

  // Quit waits for the stop frame
  const quit = await open(browser, site.url, "nobar&data=slow");
  const q = quit.page.locator("#quit");
  await pane(quit.page, "App");
  // the help is under Quit and says what Quit does to the display
  expect(await quit.page.getByRole("button", { name: "Quit", description: /stillboard stopped/ }).count()).toBe(1);
  expect(await quit.page.getByRole("button", { name: "Quit", description: /if the display answers/ }).count()).toBe(1); // a sleeping or lost display gets no stop frame
  const qb = (await q.boundingBox())!;
  expect((await quit.page.locator("#quit-help").boundingBox())!.y).toBeGreaterThanOrEqual(qb.y + qb.height);
  await q.focus();
  await quit.page.keyboard.press("Enter");
  await quit.page.waitForTimeout(250); // a browser moves the focus off a disabled control at its next frames
  // the wait for the stop frame keeps the focus on Quit
  expect([await q.isDisabled(), await q.textContent(), await quit.page.evaluate(() => document.activeElement?.id)]).toEqual([true, "Quitting", "quit"]);
  expect(await quit.page.locator(".hint").textContent()).toBe("Sending the stop frame");
  await quit.ctx.close();
});

// A hand edit of the file shows in the open form, and a hand edit between the read and the save stays.
// The theme check reads the file: the real app, not the page, sets the window theme.
test("change a setting: it saves, refuses a bad value by its field, sets the theme and keeps hand edits", async () => {
  const { ctx, page } = await open(browser, site.url);
  const display = await pane(page, "Display");
  // the help says what each choice costs, and what 0 does
  expect(await display.getByRole("group", { name: "Connection", description: /stays awake/ }).count()).toBe(1);
  expect(await display.getByRole("group", { name: "Connection", description: /battery/ }).count()).toBe(1); // the cost of held
  // a long wait does not hold back an agent that needs the person (display/policy.go, Urgent)
  expect(await display.getByRole("spinbutton", { description: /When one more AI agent needs you, the update does not wait\. From 0 to 3600 seconds\./ }).count()).toBe(1);
  expect(await display.getByRole("spinbutton", { name: "Full refresh after", description: /0 sets no limit/ }).count()).toBe(1);
  // Step 1: a radio saves and the rail shows the new mode. The radio input lies over its label: force skips that check.
  const height = () => display.evaluate((e) => e.getBoundingClientRect().height);
  const unsaved = await height();
  await display.getByRole("radio", { name: "Held link" }).check({ force: true });
  await display.locator(".tag").getByText("Saved", { exact: true }).waitFor();
  expect(await height()).toBe(unsaved); // the first "Saved" of a group does not move it
  await eventually(async () => expect(await page.locator("#st-mode").textContent()).toMatch(/held/i));
  // Step 2: a value out of range shows its error by its field, in the unit shown, and keeps what was typed.
  const gap = page.getByLabel("Wait between updates", { exact: true });
  await gap.fill("9999");
  await gap.blur();
  await page.locator("#gap-s-err").getByText("Use a number from 0 to 3600 seconds.").waitFor();
  expect(await gap.inputValue()).toBe("9999");
  expect(await gap.getAttribute("aria-describedby")).toBe("gap-s-err gap-help"); // the error, and the range still
  await pane(page, "Stocks");
  // the refused value stays in a pane that is not shown: its tab says so
  expect(await page.locator("#t-display").getAttribute("data-error")).not.toBeNull();
  const at = page.locator("#fetch-at");
  await at.fill("");
  await at.blur();
  await page.locator("#fetch-at-err").getByText("Use a time as HH:MM").waitFor();
  expect(await at.getAttribute("aria-invalid")).toBe("true");
  expect(await at.getAttribute("aria-describedby")).toBe("fetch-at-err");
  expect(await axe(page)).toEqual([]);
  // Step 3: the theme saves; the real app sets the window theme from the file.
  const theme = (await pane(page, "App")).getByRole("group", { name: "Theme" });
  for (const name of ["Light", "Dark", "System"]) {
    await theme.getByRole("radio", { name }).check({ force: true });
    await eventually(async () => expect(await page.evaluate(() => (window as unknown as Fake).fake.file().app.theme)).toBe(name.toLowerCase()));
  }
  // Step 4: hand edits of the file. The form waits while the focus is in a control.
  await page.evaluate(() => (document.activeElement as HTMLElement).blur());
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.display.refresh_gap_s = 120)));
  await eventually(async () => expect(await page.locator("#gap-s").inputValue()).toBe("2")); // whole minutes show as minutes
  expect(await page.locator('input[name="gap-unit"]:checked').inputValue()).toBe("60");
  /** wrong gives what says that the wait holds a refused value: its error line, its state and the mark on the tab. */
  const wrong = (p: Page) => p.evaluate(() => [document.querySelector("#gap-s-err")!.textContent, document.querySelector("#gap-s")!.getAttribute("aria-invalid"), document.querySelector("#t-display")!.getAttribute("data-error")]);
expect(await wrong(page)).toEqual(["", null, null]); // the field holds a good value again
  await page.evaluate(() => (window as unknown as Fake).fake.afterNextRead((c) => (c.display.refresh_gap_s = 180)));
  await (await pane(page, "Views")).getByText("Hide secrets in commands").click();
  await eventually(async () => expect(await page.evaluate(() => (window as unknown as Fake).fake.file().board.mask_secrets)).toBe(false));
  expect(await fileGap(page)).toBe(180);
  await eventually(async () => expect(await page.locator("#gap-s").inputValue()).toBe("3")); // the save shows the edit that it wrote
  // a good save keeps the help of a field in its description: what a switch does
  expect(await page.getByRole("switch", { name: "Hide secrets in commands", description: /^When this is off, the board shows the tokens and keys/ }).count()).toBe(1);
  // Step 5: the unit picker shows the same wait in seconds or minutes; a value in minutes saves as seconds.
  await pane(page, "Display");
  const shownMin = Number(await gap.inputValue());
  await display.getByRole("radio", { name: "seconds" }).check({ force: true });
  expect(Number(await gap.inputValue())).toBe(shownMin * 60);
  await display.getByRole("radio", { name: "minutes" }).check({ force: true });
  await gap.fill("4");
  await gap.press("Tab");
  await eventually(async () => expect(await fileGap(page)).toBe(240));
  // a good save keeps the range in the description of the field
  expect(await page.getByRole("spinbutton", { name: "Wait between updates", description: /From 0 to 60 minutes/ }).count()).toBe(1);
  // the result shows by the changed control, on the screen
  const after = page.locator("#full-after");
  await after.fill("7");
  await after.blur();
  const saved = display.locator(".tag").getByText("Saved", { exact: true });
  await saved.waitFor();
  const [t, f] = [(await saved.boundingBox())!, (await after.boundingBox())!];
  expect(t.y >= 0 && t.y + t.height <= 800).toBe(true);
  expect(Math.max(f.y - (t.y + t.height), t.y - (f.y + f.height), 0)).toBeLessThanOrEqual(48);
  // Step 6: a hand edit shows while the focus is on a checkbox, and after it leaves a slider (5324b94).
  await pane(page, "Alerts");
  await page.locator("#chirp-on").focus();
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.alerts.gap_min = 10)));
  await eventually(async () => expect(await page.getByRole("radio", { name: "10 min" }).isChecked()).toBe(true));
  await page.locator("#vol").focus();
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.alerts.gap_min = 1)));
  await page.locator("#vol").blur();
  await eventually(async () => expect(await page.getByRole("radio", { name: "1 min" }).isChecked()).toBe(true));
  await ctx.close();

  // Step 7: the draw after a save keeps what the person has not saved: a volume not applied, a refused value, and
  // the text and unit of a field. The controls are in three panes; a hidden control keeps its value.
  const own = await open(browser, site.url);
  const wait = own.page.getByLabel("Wait between updates", { exact: true }), unit = own.page.locator('input[name="gap-unit"]:checked');
  const mask = own.page.getByRole("tabpanel", { name: "Views" }).getByText("Hide secrets in commands");
  const apply = own.page.getByRole("button", { name: "Apply and restart" });
  const full = own.page.locator("#full-after");
  /** handGap sets gap_min by hand between the read and the write of the next save. */
  const handGap = (min: number) => own.page.evaluate((m) => (window as unknown as Fake).fake.afterNextRead((c) => (c.alerts.gap_min = m)), min);
  /** drawn waits for the radio of that hand edit, also in a hidden pane: the draw after the save is done. */
  const drawn = (min: number) => eventually(async () => expect(await own.page.locator(`input[name="gap"][value="${min}"]`).isChecked()).toBe(true));
  await setVolume(own.page, 20);
  await pane(own.page, "Display");
  await full.fill("999");
  await full.blur();
  await handGap(10);
  await pane(own.page, "Views");
  await mask.click();
  await drawn(10);
  await pane(own.page, "Alerts");
  expect(await own.page.locator("#vol").inputValue()).toBe("20");
  expect(await apply.isVisible()).toBe(true);
  expect(await full.inputValue()).toBe("999");
  // with no volume of the person, a hand edit of the volume shows
  await own.page.locator("#vol-cancel").click();
  await own.page.evaluate(() => (window as unknown as Fake).fake.afterNextRead((c) => (c.alerts.volume = 40)));
  await pane(own.page, "Views");
  await mask.click();
  await eventually(async () => expect(await own.page.locator("#vol").inputValue()).toBe("40"));
  await pane(own.page, "Alerts");
  expect(await apply.isHidden()).toBe(true);
  // the field with the focus keeps its text and unit
  await pane(own.page, "Display");
  await wait.fill("2");
  await own.page.evaluate(() => {
    (window as unknown as Fake).fake.afterNextRead((c) => ((c.display.refresh_gap_s = 120), (c.alerts.gap_min = 1)));
    document.querySelector<HTMLInputElement>("#mask")!.click(); // a click with no focus change
  });
  await drawn(1);
  expect([await wait.inputValue(), await unit.inputValue()]).toEqual(["2", "1"]);
  // a save of a typed time keeps its unit
  await handGap(5);
  await wait.fill("120");
  await wait.press("Tab");
  await drawn(5);
  expect([await wait.inputValue(), await unit.inputValue()]).toEqual(["120", "1"]);
  // a hand edit that waited for the focus is older than the save after it: it draws nothing over the form (9c7aa76)
  await wait.focus();
  await own.page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.alerts.gap_min = 10)));
  await wait.fill("90");
  await wait.press("Tab");
  await eventually(async () => expect(await fileGap(own.page)).toBe(90));
  await setVolume(own.page, 25);
  await own.page.evaluate(() => (document.activeElement as HTMLElement).blur());
  await own.page.waitForTimeout(300);
  await pane(own.page, "Alerts");
  expect(await apply.isVisible()).toBe(true);
  await own.ctx.close();

  // Step 8: the error of a bad settings file shows at the start, and says that the file takes no change. It goes when
  // a hand edit corrects the file, with no save, also when a save finds the good file before its status comes.
  for (const how of ["edit", "save"]) {
    const bad = await open(browser, site.url, "nobar&data=slow");
    const views = bad.page.getByRole("tabpanel", { name: "Views" }), note = views.locator('.tag[data-on][data-tone="error"]');
    await note.getByText(/^The settings file has an error: .*\. The file takes no change until it is good\.$/).waitFor();
    expect(await bad.page.locator("#t-views").getAttribute("data-error")).not.toBeNull();
    if (how === "edit") await bad.page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.alerts.gap_min = 10)));
    else {
      await bad.page.evaluate(() => (window as unknown as Fake).fake.afterNextRead((c) => (c.alerts.gap_min = 10)));
      await views.getByText("Hide secrets in commands").click();
      await views.locator(".tag").getByText("Saved", { exact: true }).waitFor();
    }
    await eventually(async () => expect({ how, notes: await note.count(), tab: await bad.page.locator("#t-views").getAttribute("data-error") }).toEqual({ how, notes: 0, tab: null }));
    expect((await markOf(bad.page, "mask")).tone).toBe("");
    await bad.ctx.close();
  }
  // a hand edit that breaks the file while the window runs shows its error, a second one the new error, a good one none
  const broken = await open(browser, site.url);
  await pane(broken.page, "App");
  const note = broken.page.locator('#s-views .tag[data-on][data-tone="error"] > span');
  const tab = () => broken.page.locator("#t-views").getAttribute("data-error");
  for (const error of ["display.tick_min must be 5 to 60", "display.full_share must be 0 to 1"]) {
    await broken.page.evaluate((error) => (window as unknown as Fake).fake.edit(() => {}, error), error);
    const text = `The settings file has an error: ${error}. The file takes no change until it is good.`;
    await eventually(async () => expect({ text: await note.allTextContents(), marked: (await tab()) !== null, said: await broken.page.locator("#live").textContent() }).toEqual({ text: [text], marked: true, said: text }));
  }
  // a good file of a newer stillboard is not an error of the file
  await broken.page.evaluate(() => (window as unknown as Fake).fake.edit(() => {}, "config made by a newer stillboard; read only"));
  await eventually(async () => expect(await note.allTextContents()).toEqual(["A newer stillboard made the settings file. This version reads it but does not change it."]));
  await broken.page.evaluate(() => (window as unknown as Fake).fake.edit(() => {}));
  await eventually(async () => expect({ text: await note.count(), marked: (await tab()) !== null }).toEqual({ text: 0, marked: false }));
  await broken.ctx.close();
  // the error of a full queue goes with the next press of the same button, which the loop takes
  const queue = await open(browser, site.url);
  await queue.page.clock.install();
  await queue.page.evaluate(() => ((window as unknown as Fake).fake.edit((c) => c.views.forEach((v) => Object.assign(v, { on: true }, v.name === "stocks" && { tickers: ["NESN.SWX"] })))));
  await pane(queue.page, "Stocks");
  await queue.page.locator("#stock-key").fill("demo-key");
  await queue.page.getByRole("button", { name: "Save key" }).click();
  await queue.page.getByText("Key set").waitFor();
  await queue.page.clock.runFor(61_000); // a new key fetches by itself, and Fetch now then rests for a minute
  for (const [name, button, id] of [["Views", "Show Stocks now", "view-list"], ["Stocks", "Fetch now", "stocks-fetch"]] as const) {
    await pane(queue.page, name);
    const errors = queue.page.getByRole("tabpanel", { name }).locator('.tag[data-on][data-tone="error"]');
    await queue.page.evaluate(() => ((window as unknown as Fake).fake.full = "too many actions wait; try again later"));
    await queue.page.getByRole("button", { name: button }).click();
    await errors.waitFor();
    await queue.page.evaluate(() => ((window as unknown as Fake).fake.full = ""));
    expect(await queue.page.getByRole("button", { name: button }).count()).toBe(1); // a refused press asked nothing: it does not rest
    await queue.page.getByRole("button", { name: button }).click();
    await eventually(async () => expect({ button, errors: await errors.count(), tone: (await markOf(queue.page, id)).tone }).toEqual({ button, errors: 0, tone: "" }));
  }
  await queue.ctx.close();

  // Step 9: a redraw of the views keeps a refused value with its error: a saved view, a saved key, a new view on the display.
  const kept = await open(browser, site.url);
  const days = kept.page.getByLabel("Pushed in the last"), fetchAt = kept.page.locator("#fetch-at");
  await days.fill("999");
  await days.blur();
  await pane(kept.page, "Stocks");
  await fetchAt.fill("");
  await fetchAt.blur();
  /** refused checks that both fields hold what was refused. */
  const refused = async () => expect([await days.inputValue(), await fetchAt.inputValue()]).toEqual(["999", ""]);
  await pane(kept.page, "Views");
  await kept.page.getByRole("checkbox", { name: "Stocks" }).check();
  await kept.page.getByRole("button", { name: "Show Stocks now" }).waitFor();
  await refused();
  // the error is on the line of its field: it does not hide the Saved of another control in the pane
  await kept.page.locator("#s-views .tag").getByText("Saved", { exact: true }).waitFor();
  expect(await kept.page.getByRole("spinbutton", { name: "Pushed in the last", description: /^Use a whole number from 1 to 365\. days$/ }).getAttribute("aria-invalid")).toBe("true");
  await pane(kept.page, "Stocks");
  await kept.page.locator("#stock-key").fill("demo-key");
  await kept.page.getByRole("button", { name: "Save key" }).click();
  await kept.page.getByText("Key set").waitFor();
  await refused();
  await kept.page.evaluate(() => (window as unknown as Fake).fake.set({ View: "stocks" }));
  await pane(kept.page, "Views");
  await kept.page.getByRole("button", { name: "Show Agents now" }).waitFor();
  await refused();
  await kept.ctx.close();

  // Step 10: the unit of the wait is a choice of two in view. The arrow keys pick it; a change of unit saves nothing.
  const units = await open(browser, site.url);
  const wide = await pane(units.page, "Display");
  const tree = await wide.ariaSnapshot();
  for (const line of ['- radiogroup "Unit of the wait between updates":', '- radio "seconds" [checked]', '- radio "minutes"']) expect(tree).toContain(line);
  await wide.getByRole("radio", { name: "seconds" }).focus();
  await units.page.keyboard.press("ArrowRight");
  expect([await wide.getByRole("radio", { name: "minutes" }).isChecked(), await units.page.locator("#gap-s").inputValue()]).toEqual([true, "0.5"]);
  expect(await fileGap(units.page)).toBe(30);
  // a typed number saves in the old unit first: the new unit changes the number in the field, and that is said
  await units.page.keyboard.press("ArrowLeft");
  await eventually(async () => expect(await units.page.locator("#live").textContent()).toEndWith("The wait is 30 seconds"));
  await units.page.locator("#gap-s").fill("5");
  await units.page.keyboard.press("Tab");
  await units.page.keyboard.press("ArrowRight");
  await eventually(async () => expect([await units.page.locator("#live").textContent(), await fileGap(units.page)]).toEqual(["The wait is 0.08 minutes", 5]));
  // a new unit takes a refused value away, with its error
  await units.page.locator("#gap-s").fill("9999");
  await units.page.keyboard.press("Tab");
  expect(await wrong(units.page)).toEqual(["Use a number from 0 to 60 minutes.", "true", ""]);
  await units.page.keyboard.press("ArrowLeft");
  expect([await units.page.locator("#gap-s").inputValue(), ...(await wrong(units.page))]).toEqual(["5", "", null, null]);
  await units.ctx.close();
});

// A failed save puts the control back and shows the error as Go sends it, with "Not saved:" once in front. A later
// change is the one the person wants: it reaches the file and does not hide the error of another control. The
// field that the person types in keeps its text, and a good save of the control that failed shows Saved.
test("a failed save: the control goes back, the error stays, and the next change still saves", async () => {
  // Step 1: a read-only file refuses each save; a view row drawn again still shows its error.
  const ro = await open(browser, site.url, "nobar&data=mid");
  const roViews = ro.page.getByRole("tabpanel", { name: "Views" });
  const mask = roViews.getByRole("switch", { name: "Hide secrets in commands" });
  expect(await mask.isChecked()).toBe(true);
  await roViews.getByText("Hide secrets in commands").click();
  const failed = roViews.locator('.saved[data-tone="error"]');
  await eventually(async () => expect(await failed.textContent()).toMatch(/^Not saved: open \/home\/.*\/config-2718281828\.tmp: read-only file system$/));
  expect(await mask.isChecked()).toBe(true);
  expect(await axe(ro.page)).toEqual([]);
  // a failed save offers Retry by the control; on a file that still refuses, Retry fails again and keeps the focus
  const retry = roViews.getByRole("button", { name: "Retry" });
  const said = () => ro.page.evaluate(() => (window as unknown as { said: number }).said);
  await ro.page.evaluate(() => {
    const w = window as unknown as { said: number };
    w.said = 0;
    new MutationObserver(() => w.said++).observe(document.querySelector("#s-views .saved")!, { childList: true });
  });
  await retry.click();
  await eventually(async () => expect(await said()).toBeGreaterThanOrEqual(2)); // emptied, then said again
  expect(await failed.textContent()).toMatch(/^Not saved: /);
  expect([await retry.count(), await retry.evaluate((b) => b === document.activeElement)]).toEqual([1, true]);
  const before = await said();
  await ro.page.locator('[data-key="stocks-on"] ~ span').click();
  await eventually(async () => expect(await said()).toBeGreaterThanOrEqual(before + 2)); // its own error: the one before has the same text
  await roViews.locator('.saved[data-tone="error"]').getByText("Not saved:").waitFor();
  // Retry of a row that a draw put back saves the row as it is now: the error comes again, with no page error
  const tries = await said();
  await retry.click();
  await eventually(async () => expect(await said()).toBeGreaterThanOrEqual(tries + 2));
  expect(await failed.textContent()).toMatch(/^Not saved: /);
  // a good result of another control keeps the error and its Retry: the theme is still not saved
  const roApp = await pane(ro.page, "App"), lost = roApp.getByRole("button", { name: "Retry" });
  await roApp.getByRole("radio", { name: "Dark" }).click({ force: true });
  await lost.waitFor();
  await roApp.getByText("Start at login").click();
  await eventually(async () => expect(await ro.page.locator("#login").getAttribute("aria-disabled")).toBeNull());
  expect({ retries: await lost.count(), tone: (await markOf(ro.page, "login")).tone }).toEqual({ retries: 1, tone: "error" });
  expect(ro.problems).toEqual([]);
  await ro.ctx.close();
  // the login switch goes back, too
  const auto = await open(browser, site.url, "nobar&data=worst");
  await (await pane(auto.page, "App")).getByText("Start at login").click();
  await eventually(async () => expect((await markOf(auto.page, "login")).text).toMatch(/^Not saved: .*permission denied$/));
  expect(await auto.page.locator("#login").isChecked()).toBe(false);
  await auto.ctx.close();
  // a slow answer keeps the focus on the switch, and a second press while it waits changes nothing
  const late = await open(browser, site.url, "nobar&data=slow");
  await pane(late.page, "App");
  const login = late.page.locator("#login");
  await login.focus();
  await late.page.keyboard.press("Space");
  await late.page.waitForTimeout(250); // a browser moves the focus off a disabled control at its next frames
  await late.page.keyboard.press("Space");
  expect([await late.page.evaluate(() => document.activeElement?.id), await login.isChecked()]).toEqual(["login", true]);
  await eventually(async () => expect((await markOf(late.page, "login")).text).toBe("Saved"));
  await late.ctx.close();

  // Step 2: a failed change and a fast second change: the field and the file hold the second value.
  const { ctx, page } = await open(browser, site.url);
  const views = page.locator("#s-views"); // a hidden pane: the count reads it all the same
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
  await pane(page, "Display");
  await page.locator("#gap-s").fill("45"); // the focus stays in the field
  await page.evaluate(() => {
    (window as unknown as Fake).fake.failNextSave("write config.json: no space left on device");
    document.querySelector<HTMLInputElement>("#mask")!.click(); // a click with no focus change
  });
  await eventually(async () => expect((await markOf(page, "mask")).tone).toBe("error"));
  expect(await page.locator("#gap-s").inputValue()).toBe("45");
  await page.locator("#gap-s").blur();
  await eventually(async () => expect(await fileGap(page)).toBe(45));
  expect(await views.locator('.saved[data-tone="error"]').count()).toBe(1);
  // Step 4: a Retry that works gives the focus to its control, drawn again, not to the page. The error has its own
  // text: the mask error of Step 3 is still in this group, and a press before the new error retries the mask.
  const own = await pane(page, "Views");
  await page.evaluate(() => (window as unknown as Fake).fake.failNextSave("write config.json: disk quota exceeded"));
  await own.getByRole("checkbox", { name: "Stocks" }).click();
  const retryOwn = own.getByRole("button", { name: "Retry" });
  await eventually(async () => expect((await markOf(page, "view-list")).text).toContain("disk quota exceeded"));
  await retryOwn.focus();
  await page.keyboard.press("Enter");
  await own.locator(".tag").getByText("Saved", { exact: true }).waitFor();
  expect(await page.evaluate(() => document.activeElement?.getAttribute("data-key"))).toBe("stocks-on");
  await ctx.close();
  // Step 5: Retry shows the config as Go keeps it, and its result says what the first press would have said.
  const only = await open(browser, site.url);
  await only.page.evaluate(() => (window as unknown as Fake).fake.failNextSave("write config.json: disk quota exceeded"));
  const agents = only.page.getByRole("checkbox", { name: "Agents" });
  await agents.click();
  await only.page.getByRole("button", { name: "Retry" }).click();
  await eventually(async () => expect([(await markOf(only.page, "view-list")).text, await agents.isChecked()]).toEqual(["Saved. Agents is on: one view must be on.", true]));
  // Step 6: Retry saves the number in the unit in which the person typed it, also when the unit is another one now.
  const wait = await pane(only.page, "Display");
  await wait.getByRole("radio", { name: "minutes" }).click({ force: true });
  await only.page.locator("#gap-s").fill("2");
  await only.page.evaluate(() => (window as unknown as Fake).fake.failNextSave("write config.json: disk quota exceeded"));
  await only.page.keyboard.press("Tab");
  await wait.getByRole("button", { name: "Retry" }).waitFor();
  await wait.getByRole("radio", { name: "seconds" }).click({ force: true });
  await wait.getByRole("button", { name: "Retry" }).click();
  await wait.locator(".tag").getByText("Saved", { exact: true }).waitFor();
  expect(await fileGap(only.page)).toBe(120);
  await only.ctx.close();
});

// The pressed button of a row leaves the page at once. That once stopped every later save with no message.
test("edit a list: views turn on and off, tickers add, refuse, move and remove, and saves go on", async () => {
  const { ctx, page, problems } = await open(browser, site.url);
  // Step 1: the views list has all views; a view that is on can be shown now.
  const list = page.getByRole("list").filter({ has: page.getByRole("checkbox", { name: "Agents" }) });
  expect(await list.getByRole("listitem").count()).toBe(5);
  // the box of the current view says so, for a person who moves with Tab
  expect(await page.getByRole("checkbox", { name: "Agents", description: "Current view" }).count()).toBe(1);
  // the list says what a tick and the order do; a row is box, icon and name, then its state or Show, then its grip
  const rowTree = await page.locator("#view-list").ariaSnapshot();
  expect(rowTree.split("\n")[0]).toBe('- list "The white buttons on the display, and Next view and Previous view in the tray menu, go through the views that are on, in this order.":');
  const [tick, state, move] = ['checkbox "Agents"', "Current view", 'button "Move Agents"'].map((x) => rowTree.indexOf(x));
  expect(0 <= tick! && tick! < state! && state! < move!).toBe(true);
  const name = (await page.locator('[data-key="agents-on"] ~ span').boundingBox())!, grab = (await page.getByRole("button", { name: "Move Agents" }).boundingBox())!;
  expect(grab.x).toBeGreaterThanOrEqual(name.x + name.width);
  expect(await page.locator(".views__note[data-on]").evaluate((e) => getComputedStyle(e).backgroundColor)).not.toBe("rgba(0, 0, 0, 0)");
  // a locked item of the move menu shows the focus too (WCAG 2.4.7)
  await page.getByRole("button", { name: "Move Agents" }).focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("ArrowUp");
  expect(await page.evaluate(() => {
    const e = document.activeElement!, s = getComputedStyle(e);
    return [e.textContent, e.getAttribute("aria-disabled"), s.outlineStyle, s.outlineWidth];
  })).toEqual(["Move up", "true", "solid", "2px"]);
  await page.keyboard.press("Escape");
  const on = page.getByRole("checkbox", { name: "Stocks" });
  expect(await on.isChecked()).toBe(false);
  // one view must be on: Go turns Agents on again, and the result says so
  await page.getByRole("checkbox", { name: "Agents" }).click();
  await eventually(async () => expect([(await markOf(page, "view-list")).text, await page.getByRole("checkbox", { name: "Agents" }).isChecked()]).toEqual(["Saved. Agents is on: one view must be on.", true]));
  await on.check();
  const show = page.getByRole("button", { name: "Show Stocks now" });
  await show.waitFor();
  // a press shows at once that it was heard, as the display takes seconds; the focus stays on the button
  const heights = () => list.getByRole("listitem").evaluateAll((ls) => ls.map((l) => l.getBoundingClientRect().height));
  const rest = await heights();
  await show.focus();
  // read in the turn of the press: the loop names the new view a moment later, and the row is drawn again
  expect(await show.evaluate((b) => ((b as HTMLButtonElement).click(), [b.textContent, b.getAttribute("aria-disabled"), b.getAttribute("aria-label")]))).toEqual(["Showing", "true", "Showing Stocks"]);
  await eventually(async () => expect(await page.getByRole("checkbox", { name: "Stocks", description: "Current view" }).count()).toBe(1));
  // Show hides in the row of the current view: the focus goes to the box of that row, not to the page
  expect(await page.evaluate(() => document.activeElement?.getAttribute("data-key"))).toBe("stocks-on");
  expect(await heights()).toEqual(rest); // the note takes the place of Show: no row below it moves
  await page.getByRole("button", { name: "Show Agents now" }).click();
  await eventually(async () => expect(await show.isVisible()).toBe(true), 5000);
  await on.uncheck();
  await show.waitFor({ state: "hidden" });
  // a lost display: Show makes the view current at the press, but the display keeps its old frame. The list does not
  // say what the display shows.
  const gone = await open(browser, site.url, "nobar&link=not_found");
  await gone.page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  await gone.page.getByRole("checkbox", { name: "Stocks" }).check();
  await gone.page.getByRole("button", { name: "Show Stocks now" }).click();
  await gone.page.getByRole("button", { name: "Show Agents now" }).waitFor(); // the loop took the press
  await eventually(async () => expect(await gone.page.locator("#st-conn").textContent()).toBe("Not found"), 10_000); // and the send failed
  expect(await gone.page.locator("#panel-head").textContent()).toBe("Last sent frame");
  expect(await gone.page.locator("#view-list").textContent()).not.toMatch(/on the display/i);
  expect(await gone.page.getByRole("checkbox", { name: "Stocks", description: "Current view" }).count()).toBe(1);
  await gone.ctx.close();
  // a press that gives no new view is free again after the wait of the action buttons: the loop never takes it, or a
  // Next view from the tray goes back before the frame is sent
  const never = await open(browser, site.url, "nobar&data=worst");
  await never.page.clock.install();
  const stuck = never.page.locator('[data-key="stocks-show"]');
  await stuck.click();
  await never.page.clock.fastForward(99_000);
  expect(await stuck.getAttribute("aria-label")).toBe("Showing Stocks");
  await never.page.clock.fastForward(2_000);
  expect(await stuck.evaluate((b) => [b.textContent, b.getAttribute("aria-disabled"), b.getAttribute("aria-label")])).toEqual(["Show", null, "Show Stocks now"]);
  await never.ctx.close();
  // the mashup quadrants are a 2 x 2 board; a pick that swaps two says where the other view went
  await page.setViewportSize({ width: 1440, height: 900 });
  const corner = (name: string) => page.getByRole("combobox", { name });
  const tl = (await corner("Top left").boundingBox())!, tr = (await corner("Top right").boundingBox())!, bl = (await corner("Bottom left").boundingBox())!;
  expect([Math.round(tr.y - tl.y), Math.round(bl.x - tl.x), bl.y > tl.y + tl.height]).toEqual([0, 0, true]);
  await corner("Top left").selectOption("stocks");
  await eventually(async () => expect((await markOf(page, "view-list")).text).toBe("Saved. Agents moved to Bottom right."));
  expect(await corner("Bottom right").inputValue()).toBe("agents");
  await page.setViewportSize({ width: 1280, height: 800 });

  // Step 2: tickers.
  const stocks = await pane(page, "Stocks");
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
  // the grip is a menu button: its menu moves the row, and the focus comes back to the grip
  const grip = stocks.getByRole("button", { name: "Move MSFT", exact: true });
  await grip.click();
  expect(await grip.getAttribute("aria-expanded")).toBe("true");
  const menu = page.getByRole("menu", { name: "Move MSFT" });
  expect(await menu.getByRole("menuitem").allTextContents()).toEqual(["Move to top", "Move up", "Move down", "Move to bottom"]);
  expect(await menu.getByRole("menuitem", { name: "Move down" }).getAttribute("aria-disabled")).toBe("true");
  expect(await axe(page)).toEqual([]);
  await page.keyboard.press("Escape");
  expect(await menu.count()).toBe(0);
  expect(await page.evaluate(() => document.activeElement?.getAttribute("aria-label"))).toBe("Move MSFT");
  await page.locator("#tickers li", { hasText: "MSFT" }).evaluate((li) => li.setAttribute("data-old", "")); // the row before the redraw
  await grip.click();
  await menu.getByRole("menuitem", { name: "Move up" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT", "AAPL"]));
  expect(await page.locator("#live").textContent()).toBe("MSFT moved to place 1 of 2.");
  // the list draws new rows at once; the ring of the landed row is on the new row (ba014d1). A row that a later
  // redraw takes away reads as "", so read again.
  const redrawn = page.locator("#tickers li:not([data-old])", { hasText: "MSFT" });
  await eventually(async () => expect(await redrawn.evaluate((li) => getComputedStyle(li).outlineStyle)).toBe("solid"), 1000);
  await stocks.locator(".tag").getByText("Saved", { exact: true }).waitFor();
  // a drag lifts the row and moves it; Escape in a drag puts it back
  const drag = async (name: string, dy: number, cancel = false) => {
    // aim at the row where it rests, as a person does: a slide of the drop before can still run
    await page.waitForFunction(() => [...document.querySelectorAll("#tickers li")].every((x) => !x.getAnimations().length));
    const b = (await stocks.getByRole("button", { name: `Move ${name}`, exact: true }).boundingBox())!;
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    await page.mouse.down();
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2 + dy, { steps: 8 });
    expect(await page.locator(".is-lifted").count()).toBe(1);
    if (cancel) await page.keyboard.press("Escape");
    await page.mouse.up();
  };
  await drag("AAPL", -48, true); // a row is 40 px: the pointer passes the middle of the next row
  expect(await rows()).toEqual(["MSFT", "AAPL"]);
  expect(await page.locator("#live").textContent()).toBe("AAPL: move cancelled, place 2 of 2.");
  await drag("AAPL", -48);
  await eventually(async () => expect(await rows()).toEqual(["AAPL", "MSFT"]));
  await eventually(async () => expect(await fileTickers(page)).toEqual(["AAPL", "MSFT"]));
  await drag("AAPL", 48);
  await eventually(async () => expect(await rows()).toEqual(["MSFT", "AAPL"]));
  // a reorder keeps a ticker that a hand edit adds between the read and the write of its save
  await page.evaluate(() => (window as unknown as Fake).fake.afterNextRead((c) => c.views.find((v) => v.name === "stocks")!.tickers!.push("SAP.DEX")));
  await stocks.getByRole("button", { name: "Move AAPL", exact: true }).focus();
  await page.keyboard.press("ArrowUp");
  await eventually(async () => expect(await fileTickers(page)).toEqual(["AAPL", "MSFT", "SAP.DEX"]));
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c) => (c.views.find((v) => v.name === "stocks")!.tickers = ["MSFT", "AAPL"])));
  await eventually(async () => expect(await rows()).toEqual(["MSFT", "AAPL"]));
  // a removed row gives the focus to the next Remove, else the one before
  await stocks.getByRole("button", { name: "Remove AAPL" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT"]));
  await eventually(async () => expect(await page.evaluate(() => document.activeElement?.getAttribute("aria-label"))).toBe("Remove MSFT"));

  // Step 3: after a press on a control that leaves the page, the next saves still go out.
  const gap = async (n: number) => {
    await pane(page, "Display");
    await page.getByRole("radio", { name: "seconds" }).check({ force: true });
    await page.getByLabel("Wait between updates", { exact: true }).fill(String(n));
    await page.getByLabel("Wait between updates", { exact: true }).press("Tab");
    await eventually(async () => expect(await fileGap(page)).toBe(n), 1500);
  };
  await field.fill("AAPL");
  await stocks.getByRole("button", { name: "Add" }).click();
  await stocks.getByRole("button", { name: "Remove AAPL" }).click();
  await eventually(async () => expect(await rows()).toEqual(["MSFT"]));
  await gap(41);
  await page.locator("#s-views").evaluate((el) => { // two moves before the first save ends
    const grip = () => el.querySelector<HTMLButtonElement>('[data-key="agents-move"]')!;
    grip().dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
    grip().dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
  });
  await gap(42);
  // Step 4: a status that draws the views again waits for a drag to end, so the row stays under the pointer
  const views = await pane(page, "Views");
  const order = () => page.evaluate(() => (window as unknown as Fake).fake.file().views.map((v) => v.name).join());
  const before = await order();
  const mashup = views.getByRole("button", { name: "Move Mashup 2 x 2", exact: true });
  await mashup.scrollIntoViewIfNeeded();
  const g = (await mashup.boundingBox())!;
  await page.mouse.move(g.x + g.width / 2, g.y + g.height / 2);
  await page.mouse.down();
  await page.mouse.move(g.x + g.width / 2, g.y - 30, { steps: 6 });
  await page.evaluate(() => (window as unknown as Fake).fake.set({ View: "stocks" }));
  await page.waitForTimeout(200);
  expect(await page.locator("#view-list .is-lifted").count()).toBe(1);
  await page.mouse.move(g.x + g.width / 2, g.y - 200, { steps: 6 });
  await page.mouse.up();
  await eventually(async () => expect(await order()).not.toBe(before));
  // Step 5: a status that waited for a field is taken at the press on a grip. The list draws when the press ends,
  // not under the pointer before the first move.
  await pane(page, "Stocks");
  const msft = stocks.getByRole("button", { name: "Move MSFT", exact: true });
  /** pressWith presses the MSFT grip while a hand edit that adds ticker `added` waits for the focus. */
  const pressWith = async (added: string) => {
    await field.focus();
    await page.evaluate((s) => (window as unknown as Fake).fake.edit((c) => c.views.find((v) => v.name === "stocks")!.tickers!.push(s)), added);
    await msft.scrollIntoViewIfNeeded();
    await page.waitForFunction(() => [...document.querySelectorAll("#tickers li")].every((x) => !x.getAnimations().length));
    const at = (await msft.boundingBox())!;
    await page.mouse.move(at.x + at.width / 2, at.y + at.height / 2);
    await page.mouse.down();
    await page.waitForTimeout(200);
    expect(await rows()).not.toContain(added);
    return at;
  };
  await pressWith("SAP.DEX");
  await page.mouse.up();
  await eventually(async () => expect(await rows()).toEqual(["MSFT", "SAP.DEX"]));
  // a click still opens the menu, on the row as it is now
  expect(await page.getByRole("menu", { name: "Move MSFT" }).count()).toBe(1);
  await page.getByRole("menu", { name: "Move MSFT" }).getByRole("menuitem", { name: "Move down" }).click();
  await eventually(async () => expect(await fileTickers(page)).toEqual(["SAP.DEX", "MSFT"])); // the save ends before the next press
  // a press that ends off the grip gets no click: the list draws all the same
  const at = await pressWith("IBM");
  await page.mouse.move(at.x + 200, at.y + at.height / 2);
  await page.mouse.up();
  await eventually(async () => expect(await rows()).toEqual(["SAP.DEX", "MSFT", "IBM"]));
  expect(await page.getByRole("menu").count()).toBe(0);
  expect(problems).toEqual([]);
  await ctx.close();
});

// The page never shows the key: only whether one is set. Fetch now needs a key, then rests for a minute.
test("the stock key saves unseen, and Fetch now asks and then rests", async () => {
  const { ctx, page } = await open(browser, site.url);
  const stocks = await pane(page, "Stocks");
  const fetch = stocks.getByRole("button", { name: "Fetch now" });
  const key = page.locator("#stock-key");
  // WCAG 1.4.3: the example in the ticker field, its darkest pixel, has 4.5:1 or more on the most common pixel. The
  // shot stays 2 px inside the field: its edge can hold a row of the ink border.
  const field = (await page.locator("#ticker-new").boundingBox())!;
  const example = await page.evaluate(async (s) => {
    const i = new Image();
    await new Promise((ok) => ((i.onload = ok), (i.src = `data:image/png;base64,${s}`)));
    const x = Object.assign(document.createElement("canvas"), { width: i.width, height: i.height }).getContext("2d")!;
    x.drawImage(i, 0, 0);
    const d = x.getImageData(0, 0, i.width, i.height).data, seen = new Map<number, number>();
    const f = (c: number) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
    let dark = 1, ground = 0, most = 0;
    for (let k = 0; k < d.length; k += 4) {
      const l = 0.2126 * f(d[k]!) + 0.7152 * f(d[k + 1]!) + 0.0722 * f(d[k + 2]!), n = (seen.get(l) ?? 0) + 1;
      seen.set(l, n);
      dark = Math.min(dark, l);
      if (n > most) [most, ground] = [n, l];
    }
    return Math.round(((ground + 0.05) / (dark + 0.05)) * 10) / 10;
  }, (await page.screenshot({ clip: { x: field.x + 2, y: field.y + 2, width: field.width - 4, height: field.height - 4 } })).toString("base64"));
  expect(example).toBeGreaterThanOrEqual(4.5);
  expect(await fetch.isDisabled()).toBe(true);
  // a locked Fetch now says why
  const why = stocks.getByRole("button", { name: "Fetch now", description: /Add a stock key to fetch/ });
  expect(await why.count()).toBe(1);
  // the ticker field and the key field each name the source, so neither help needs the other one
  const help = (id: string) => page.locator(id).evaluate((e) => e.getAttribute("aria-describedby")!.split(" ").map((x) => document.getElementById(x)?.textContent).join(" "));
  expect(await help("#stock-key")).toMatch(/A key from Alpha Vantage/);
  expect([await help("#ticker-new"), await help("#stocks-fetch")]).toEqual([expect.stringMatching(/as Alpha Vantage writes it/), expect.stringMatching(/A free key allows 25/)]);
  expect(await stocks.getByRole("button", { name: "Fetch now", description: /The daily fetch skips a US ticker until a new close, at 16:30 New York time/ }).count()).toBe(1); // a press asks for each ticker
  await stocks.getByRole("button", { name: "Save key" }).click();
  await stocks.locator(".tag").getByText("Type the key first.").waitFor();
  // nothing was refused or lost: the text goes by itself, marks no tab and hides no later Saved
  await page.waitForTimeout(2000);
  expect(await page.locator("#t-stocks").getAttribute("data-error")).toBeNull();
  await page.locator("#fetch-at").fill("07:00");
  await page.locator("#fetch-at").blur();
  await stocks.locator(".tag").getByText("Saved", { exact: true }).waitFor();
  await key.fill("demo-key");
  await stocks.getByRole("button", { name: "Save key" }).click();
  await stocks.getByText("Key set").waitFor();
  expect(await key.inputValue()).toBe("");
  expect(await page.content()).not.toContain("demo-key");
  // a key alone fetches nothing: Go asks only for the tickers of a view that is on
  const asked = () => page.evaluate(() => (window as unknown as Fake).fake.asked);
  const locked = async (description: RegExp) => {
    await eventually(async () => expect(await stocks.getByRole("button", { name: "Fetch now", description }).count()).toBe(1));
    expect(await fetch.isDisabled()).toBe(true);
  };
  await locked(/Add a ticker to fetch/);
  await page.locator("#ticker-new").fill("NESN.SWX");
  await page.keyboard.press("Enter");
  await locked(/Turn on Stocks in the Views tab to fetch/);
  await (await pane(page, "Views")).getByRole("checkbox", { name: "Stocks" }).check();
  await pane(page, "Stocks");
  await eventually(async () => expect(await fetch.isEnabled()).toBe(true));
  expect(await why.count()).toBe(0);
  expect(await asked()).toBe(0);
  const time = () => page.locator("#fetch-at").evaluate((e) => e.getBoundingClientRect().width);
  const wide = await time();
  await fetch.focus();
  await page.keyboard.press("Enter");
  const resting = stocks.getByRole("button", { name: "Asked, wait 1 min" });
  await resting.waitFor();
  await page.waitForTimeout(250); // a browser moves the focus off a disabled control at its next frames
  expect(await page.evaluate(() => document.activeElement?.id)).toBe("stocks-fetch"); // the rest keeps the focus
  expect(await time()).toBe(wide); // the longer label does not resize the field beside it
  expect(await resting.isDisabled()).toBe(true); // one press a minute: each press asks once per ticker
  expect(await asked()).toBe(1);
  // a hand edit that turns Stocks off locks Fetch now, and the focus stays on it
  await page.evaluate(() => (window as unknown as Fake).fake.edit((c) => c.views.forEach((v) => Object.assign(v, { on: v.name === "agents" }))));
  await page.getByRole("button", { description: /Turn on Stocks in the Views tab to fetch/ }).waitFor();
  await page.waitForTimeout(250);
  expect(await page.evaluate(() => document.activeElement?.id)).toBe("stocks-fetch");
  // Remove key asks once: Cancel has the focus and Escape cancels; Remove removes it
  await stocks.getByRole("button", { name: "Remove key" }).click();
  await stocks.getByText("Remove the key?").waitFor();
  expect(await page.evaluate(() => document.activeElement?.textContent)).toBe("Cancel");
  // the question names the group of its answers; a new view on the display draws the list and asks no second question
  await page.evaluate(() => (window as unknown as Fake).fake.set({ View: "stocks" }));
  expect({
    named: await stocks.getByRole("group", { name: "Remove the key?" }).count(),
    asks: await page.locator(".ask").count(),
    removeKey: await stocks.getByRole("button", { name: "Remove key" }).count(),
  }).toEqual({ named: 1, asks: 1, removeKey: 0 });
  expect(await axe(page)).toEqual([]);
  await page.keyboard.press("Escape");
  expect(await stocks.getByText("Remove the key?").count()).toBe(0);
  await stocks.getByText("Key set").waitFor();
  await stocks.getByRole("button", { name: "Remove key" }).click();
  await stocks.getByRole("button", { name: "Remove", exact: true }).focus();
  await page.keyboard.press("Enter");
  await stocks.getByText("No key").waitFor();
  expect(await page.evaluate(() => document.activeElement?.id)).toBe("stock-key"); // the question goes: the key field has the focus
  expect(await stocks.getByRole("button", { name: "Remove key" }).isHidden()).toBe(true);
  await ctx.close();
  // a slow answer keeps the focus on Save key while it waits
  const slow = await open(browser, site.url, "nobar&data=slow");
  await slow.page.clock.install();
  // the mashup shows Stocks, so Go fetches for it with Stocks off
  await slow.page.evaluate(() => (window as unknown as Fake).fake.edit((c) => c.views.forEach((v) => Object.assign(v, v.name === "mashup" && { on: true }, v.name === "stocks" && { tickers: ["NESN.SWX"] }))));
  await pane(slow.page, "Stocks");
  await slow.page.locator("#stock-key").fill("demo-key");
  await slow.page.locator("#key-save").focus();
  await slow.page.keyboard.press("Enter");
  await slow.page.waitForTimeout(250); // a browser moves the focus off a disabled control at its next frames
  expect(await slow.page.evaluate(() => document.activeElement?.id)).toBe("key-save");
  await slow.page.getByText("Key set").waitFor();
  // a new key fetches by itself: Fetch now rests a whole minute from the last key, so no press asks each ticker again
  const again = async () => ({ asked: await slow.page.evaluate(() => (window as unknown as Fake).fake.asked), label: await slow.page.locator("#stocks-fetch").textContent() });
  await eventually(async () => expect(await again()).toEqual({ asked: 1, label: "Asked, wait 1 min" }));
  await slow.page.clock.runFor(40_000);
  await slow.page.locator("#stock-key").fill("demo-key-2");
  await slow.page.keyboard.press("Tab");
  await slow.page.keyboard.press("Enter");
  await eventually(async () => expect((await again()).asked).toBe(2));
  await slow.page.clock.runFor(40_000);
  expect((await again()).label).toBe("Asked, wait 1 min");
  await slow.page.clock.runFor(21_000);
  expect(await again()).toEqual({ asked: 2, label: "Fetch now" });
  await slow.ctx.close();
});

// The address is personal data: the page asks Go for it only after a press of the eye button.
test("the eye button shows and hides the display address", async () => {
  const { ctx, page } = await open(browser, site.url);
  const addr = "C4:4F:33:1A:2B:3C";
  expect(await page.content()).not.toContain(addr);
  const show = page.getByRole("button", { name: "Show the address", pressed: false });
  await show.click();
  await page.getByText(addr).waitFor();
  // a toggle button keeps its name; only its pressed state changes
  const hide = page.getByRole("button", { name: "Show the address", pressed: true });
  expect(await hide.count()).toBe(1);
  expect(await axe(page)).toEqual([]);
  await hide.click();
  await show.waitFor();
  expect(await page.content()).not.toContain(addr);
  // another display, and a hide of the window to the tray, hide the address
  const hidden = async () => (await show.waitFor(), expect(await page.content()).not.toContain(addr));
  await show.click();
  await page.getByText(addr).waitFor();
  await page.evaluate(() => (window as unknown as Fake).fake.set({ Name: "other" }));
  await hidden();
  await show.click();
  await page.getByText(addr).waitFor();
  await page.evaluate(() => {
    Object.defineProperty(document, "hidden", { value: true, configurable: true });
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await hidden();
  await ctx.close();
});

// A volume change restarts the display, so it waits for Apply. A volume that the display did not take is not saved:
// the error shows, and Apply works again.
test("apply a volume: Cancel undoes it, Apply saves it, and a lost display lets it apply again", async () => {
  const { ctx, page } = await open(browser, site.url);
  const alerts = await pane(page, "Alerts");
  const apply = alerts.getByRole("button", { name: "Apply and restart" });
  // Step 1: Cancel puts the saved value back.
  expect(await apply.isHidden()).toBe(true);
  await setVolume(page, 20);
  await eventually(async () => expect(await page.locator("#live").textContent()).toEndWith("with volume 20.")); // a drag says it, too
  expect(await page.locator("#vol-out").textContent()).toBe("20");
  // a keyboard press on a button that hides leaves the focus in the pane (WCAG 2.4.3)
  const focused = () => page.evaluate(() => document.activeElement?.id || document.activeElement?.tagName);
  await page.locator("#vol-cancel").focus();
  await page.keyboard.press("Enter");
  expect(await page.locator("#vol").inputValue()).toBe("10");
  await eventually(async () => expect(await focused()).toBe("vol"));
  expect(await apply.isHidden()).toBe(true);
  // the first step says once what Apply does and that nothing is applied; the next steps say only the slider value
  await page.evaluate(() => {
    const live = document.querySelector("#live")!, w = window as unknown as { heard: string[] };
    w.heard = [];
    new MutationObserver(() => live.textContent && w.heard.push(live.textContent)).observe(live, { childList: true });
  });
  for (let i = 0; i < 3; i++) {
    await page.keyboard.press("ArrowRight");
    await page.waitForTimeout(100); // the status line gets its text after 30 ms
  }
  expect(await page.evaluate(() => (window as unknown as { heard: string[] }).heard)).toEqual(["Not applied yet. Apply restarts the display with volume 11."]);
  expect(await page.locator("#vol-cost").evaluate((e) => [e.textContent, e.getAttribute("role")])).toEqual(["Not applied yet. Apply restarts the display with volume 13.", null]);
  // Step 2: a display that is not found refuses it; the next Apply saves it. Cancel waits with Apply: the display can
  // still take the volume.
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  await setVolume(page, 20);
  await apply.click();
  await page.locator("#vol-cancel").click({ force: true });
  expect([await page.locator("#vol").inputValue(), await page.locator("#vol-cancel").getAttribute("aria-disabled")]).toEqual(["20", "true"]);
  await alerts.locator('.saved[data-tone="error"]').getByText("The display does not answer.").waitFor();
  expect(await apply.isVisible()).toBe(true);
  expect(await page.locator("#t-alerts").getAttribute("data-error")).not.toBeNull();
  // the file holds the volume that the display has, so the next status keeps Apply and the new value shown
  await eventually(async () => expect(await fileVolume(page)).toBe(10));
  await page.evaluate(() => (window as unknown as Fake).fake.set({}));
  await page.waitForTimeout(300);
  expect(await apply.isVisible()).toBe(true);
  expect(await page.locator("#vol").inputValue()).toBe("20");
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = false));
  await apply.focus();
  await page.keyboard.press("Enter");
  await alerts.locator(".tag").getByText("Saved, display restarts").waitFor();
  expect(await apply.isHidden()).toBe(true);
  await eventually(async () => expect(await focused()).toBe("vol")); // Apply hides with its row
  expect(await page.locator("#t-alerts").getAttribute("data-error")).toBeNull(); // a good Apply clears the mark
  // Step 3: with the chirp off, the cost shows before the press, and Turn on and apply turns the chirp on.
  await alerts.getByText("Chirp when an AI agent needs you").click();
  await eventually(async () => expect(await page.evaluate(() => (window as unknown as Fake).fake.file().alerts.chirp)).toBe(false));
  await setVolume(page, 30);
  await alerts.getByText('Not applied yet. The chirp is off. "Turn on and apply" turns it on at 30 and restarts the display.').waitFor();
  expect(await alerts.getByRole("button", { name: "Apply only" }).isVisible()).toBe(true);
  expect(await axe(page)).toEqual([]);
  // a display that refuses Turn on and apply: the file gets back the volume of before the press, not the refused one
  const was = await fileVolume(page);
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  await alerts.getByRole("button", { name: "Turn on and apply" }).click();
  await alerts.locator('.saved[data-tone="error"]').getByText("The display does not answer.").waitFor();
  await eventually(async () => expect(await fileVolume(page)).toBe(was));
  expect(await alerts.getByRole("button", { name: "Apply and restart" }).isEnabled()).toBe(true); // after the restore
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = false));
  await alerts.getByRole("button", { name: "Apply and restart" }).click();
  await alerts.locator(".tag").getByText("Saved, display restarts").waitFor();
  const a = await page.evaluate(() => (window as unknown as Fake).fake.file().alerts);
  expect({ chirp: a.chirp, volume: a.volume }).toEqual({ chirp: true, volume: 30 });
  await ctx.close();

  // Step 4: a send in progress can hold the press: Apply waits 100 s for the display, as the action buttons do.
  // The jump fires only the due timers: the fake display answers 2 s after it, so after the end of the wait.
  const lost = await open(browser, site.url);
  await lost.page.clock.install();
  await setVolume(lost.page, 33);
  await pane(lost.page, "Alerts");
  await lost.page.locator("#vol-ok").focus();
  await lost.page.keyboard.press("Enter");
  // the running Apply keeps the focus: it is aria-disabled, not disabled
  expect(await lost.page.evaluate(() => [document.activeElement?.id, document.activeElement?.getAttribute("aria-disabled")])).toEqual(["vol-ok", "true"]);
  await lost.page.clock.fastForward(99_000);
  expect((await markOf(lost.page, "vol")).tone).not.toBe("error");
  await pane(lost.page, "Views"); // the result comes while another pane shows: the status line of the page says it
  await lost.page.clock.fastForward(2_000);
  await eventually(async () => expect((await markOf(lost.page, "vol")).text).toContain("the display did not answer"));
  await eventually(async () => expect(await lost.page.locator("#live").textContent()).toContain("the display did not answer"));
  // the tab of the hidden pane shows the error and reads it
  expect(await lost.page.locator("#t-alerts").getAttribute("data-error")).not.toBeNull();
  await eventually(async () => expect(await lost.page.getByRole("tab", { name: "Alerts", description: /did not answer/ }).count()).toBe(1));
  await lost.ctx.close();

  // Step 5: Cancel after a failed Apply takes the error and its Retry away, also from the tab.
  const back = await open(browser, site.url);
  const pane5 = await pane(back.page, "Alerts");
  await back.page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  await setVolume(back.page, 20);
  await pane5.getByRole("button", { name: "Apply and restart" }).click();
  await pane5.getByRole("button", { name: "Retry" }).waitFor();
  await pane5.getByRole("button", { name: "Cancel" }).click();
  await eventually(async () => expect((await markOf(back.page, "vol")).text).toBe("Cancelled"));
  expect(await pane5.getByRole("button", { name: "Retry" }).count()).toBe(0);
  expect(await back.page.locator("#t-alerts").getAttribute("data-error")).toBeNull();
  await back.ctx.close();

  // Step 6: the display comes back with the volume, and another pane shows: the status line says both.
  const both = await open(browser, site.url, "nobar&link=not_found");
  const pane6 = await pane(both.page, "Alerts");
  await setVolume(both.page, 20);
  await pane6.getByRole("button", { name: "Apply and restart" }).click();
  await pane(both.page, "Views");
  await eventually(async () => expect(await both.page.locator("#live").textContent()).toBe("Display connected. Saved, display restarts"), 10_000);
  await both.ctx.close();
});

// Find a setting: the bar filters the options of all panes by their words and keywords, and shows each pane with a
// match under its head. The tabs (APG tabs) show one pane, keep it in the URL hash, and move with the arrow keys.
test("find a setting: the bar filters by words and keywords, and the tabs show one pane", async () => {
  const { ctx, page, problems } = await open(browser, site.url);
  const find = page.getByRole("searchbox", { name: "Find a setting" });
  const shown = () => page.locator(".settings > .group:not([data-miss]):not([hidden])").evaluateAll((g) => g.map((x) => x.querySelector("h2")!.textContent));
  /** options counts the options of pane `id` that a search shows. */
  const options = (id: string) => page.locator(`#s-${id} > :not(.group__head, .tag, [data-miss], [hidden])`).count();
  const tabs = page.getByRole("tablist", { name: "Setting groups" });
  // Step 1: a keyword finds an option whose label does not have the word.
  await find.fill("mute");
  expect(await shown()).toEqual(["Alerts"]);
  expect(await options("alerts")).toBe(2);
  expect(await options("views")).toBe(0);
  expect(await page.getByLabel("Volume").isVisible()).toBe(true);
  expect(await page.getByRole("button", { name: "Test chirp" }).isVisible()).toBe(true); // in the row that matched: the whole row shows
  expect(await axe(page)).toEqual([]);
  // Step 2: a bare number names no setting; the words find the wait.
  await find.fill("rest 2 minutes");
  expect(await page.getByLabel("Wait between updates", { exact: true }).isVisible()).toBe(true);
  // the rail and the pane give one setting one name: "mode" finds Connection
  await find.fill("mode");
  expect(await page.getByRole("group", { name: "Connection" }).isVisible()).toBe(true);
  await find.fill("sleep");
  expect(await page.getByRole("group", { name: "Connection" }).isVisible()).toBe(true);
  // the rail button and the field give the full refresh one name; the old word "frame" still finds it
  await find.fill("frame");
  expect(await page.getByRole("spinbutton", { name: "Full refresh after" }).isVisible()).toBe(true);
  // Step 3: no match says so in a status line; Escape shows the selected pane again.
  await find.fill("zzz");
  await page.getByText('No setting matches "zzz". Press Escape to see all.').waitFor();
  await find.press("Escape");
  expect(await find.inputValue()).toBe("");
  expect(await shown()).toEqual(["Views"]);
  expect(await page.locator("#find-none").textContent()).toBe("");
  // Step 4: a search hides the tabs and shows each pane with a match, with its head; Escape gives one pane again.
  await find.fill("key");
  expect([await tabs.isHidden(), await shown()]).toEqual([true, ["Views", "Stocks"]]);
  expect([await page.locator("#g-views").isVisible(), await page.locator("#g-stocks").isVisible()]).toEqual([true, true]);
  await find.press("Escape");
  expect([await tabs.isVisible(), await shown()]).toEqual([true, ["Views"]]);
  // Step 5: the outline: one tab row of five, Views selected, and one pane.
  const tree = await page.locator(".settings").ariaSnapshot();
  for (const line of ['- tablist "Setting groups":', '- tab "Views" [selected]', '- tab "Alerts"', '- tab "Display"', '- tab "Stocks"', '- tab "App"', '- tabpanel "Views":'])
    expect(tree).toContain(line);
  expect(tree.match(/- tabpanel /g)!.length).toBe(1);
  // Step 6: the keys move and select at once (they wrap), the hash keeps the pane, and Tab goes into the pane.
  const selected = () => page.evaluate(() => [document.querySelector('[role="tab"][aria-selected="true"]')!.textContent, document.activeElement!.textContent, location.hash]);
  await page.getByRole("tab", { name: "Views" }).focus();
  await page.keyboard.press("ArrowRight");
  expect(await selected()).toEqual(["Alerts", "Alerts", "#alerts"]);
  expect(await page.getByRole("tabpanel", { name: "Alerts" }).isVisible()).toBe(true);
  await page.keyboard.press("End");
  expect(await selected()).toEqual(["App", "App", "#app"]);
  await page.keyboard.press("Home");
  expect(await selected()).toEqual(["Views", "Views", "#views"]);
  await page.keyboard.press("ArrowLeft");
  expect(await selected()).toEqual(["App", "App", "#app"]);
  await page.keyboard.press("Tab");
  expect(await page.evaluate(() => document.activeElement!.id)).toBe("login");
  // a press selects its tab; the pane shows under the tab row
  await page.getByRole("tab", { name: "Display" }).click();
  expect(await page.getByRole("tab", { name: "Display" }).getAttribute("aria-selected")).toBe("true");
  const row = (await tabs.boundingBox())!, body = (await page.getByRole("tabpanel", { name: "Display" }).boundingBox())!;
  expect(body.y).toBeGreaterThanOrEqual(row.y + row.height);
  // a control used in a search selects its pane: Escape then keeps that pane, not the one from before the search
  await find.fill("volume");
  await page.locator("#vol").focus();
  await find.focus();
  await find.press("Escape");
  expect(await page.evaluate(() => [document.querySelector('[role="tab"][aria-selected="true"]')!.textContent, location.hash])).toEqual(["Alerts", "#alerts"]);
  expect(await page.getByRole("tabpanel", { name: "Alerts" }).isVisible()).toBe(true);
  expect(problems).toEqual([]);
  await ctx.close();
  // Step 7: a load with a hash opens that pane.
  const hashed = await open(browser, site.url, "nobar#display");
  expect(await hashed.page.getByRole("tabpanel", { name: "Display" }).isVisible()).toBe(true);
  expect(await hashed.page.getByRole("tab", { name: "Display" }).getAttribute("aria-selected")).toBe("true");
  await hashed.ctx.close();
  // Step 8: a build without the data views hides their tab, and a search counts only the settings that show.
  const lean = await open(browser, site.url, "data=small");
  expect(await lean.page.getByRole("tab", { name: "Stocks" }).count()).toBe(0);
  await lean.page.getByRole("searchbox", { name: "Find a setting" }).fill("last"); // only in an option of the hidden Repositories part
  await lean.page.getByText('No setting matches "last". Press Escape to see all.').waitFor();
  expect(await lean.page.locator("#s-views > :not(.group__head, .tag, [data-miss], [hidden])").count()).toBe(0);
  expect(lean.problems).toEqual([]);
  await lean.ctx.close();
});

// The Try again button hides when the send starts: the focus must go to a shown control, not to BODY.
test("the alert: a display that is not found locks Send now, and a keyboard Try again keeps the focus", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&link=not_found");
  // Step 1: the alert shows the plain message; Details shows the error text, and Less hides it again.
  await page.getByRole("alert").filter({ hasText: "The display does not answer." }).waitFor();
  const alert = page.locator("#alert"); // the box: the message, which is the live alert, and its buttons
  // at 1280 px the alert sits in the narrow rail: the message shows whole, with its remedy
  const text = page.locator("#alert-text");
  expect(await text.evaluate((e) => [e.scrollHeight <= e.clientHeight, e.textContent!.includes("charged")])).toEqual([true, true]);
  // the head over the frame says only what the window knows
  expect(await page.locator("#panel-head").textContent()).toBe("Last sent frame");
  expect(await page.getByRole("img", { name: "The last sent frame" }).count()).toBe(1); // the image says it too
  await page.setViewportSize({ width: 900, height: 800 }); // the alert spans the page
  const raw = alert.getByText("ble: display not found: no advert for 3 min");
  expect(await raw.count()).toBe(0);
  // the height of the message line of the alert text: the error text below it must not wrap it again
  const messageHeight = () => page.locator("#alert-text").evaluate((el) => {
    const r = document.createRange();
    r.setStart(el.firstChild!, 0);
    r.setEnd(el.firstChild!, el.textContent!.split("\n")[0]!.length);
    return r.getBoundingClientRect().height;
  });
  const shut = await messageHeight();
  const details = alert.getByRole("button", { name: "Details" });
  await details.focus();
  await page.keyboard.press("Enter");
  await raw.waitFor();
  expect(await messageHeight()).toBeCloseTo(shut, 0); // within half a pixel: a wrap adds a whole line
  const less = alert.getByRole("button", { name: "Less" });
  expect(await less.getAttribute("aria-expanded")).toBe("true");
  await page.keyboard.press("Enter");
  await eventually(async () => expect(await raw.count()).toBe(0));
  expect(await details.getAttribute("aria-expanded")).toBe("false");
  // Step 2: the actions that need the display are locked, and the hint, their description, says why.
  await page.setViewportSize({ width: 1280, height: 800 });
  const retry = alert.getByRole("button", { name: "Try again" });
  expect(await retry.isVisible()).toBe(true);
  expect(await page.getByRole("button", { name: "Send now" }).isDisabled()).toBe(true);
  // a locked action has one look: a dashed rule edge, muted text and no fill
  const locked = await page.locator("#send, #full").evaluateAll((bs) => bs.map((b) => {
    const s = getComputedStyle(b);
    return `${s.borderTopColor} ${s.borderTopStyle} ${s.color} ${s.backgroundColor}`;
  }));
  expect([locked[0] === locked[1], locked[0]!.includes("dashed"), locked[0]!.endsWith("rgba(0, 0, 0, 0)")]).toEqual([true, true, true]);
  expect(await page.getByRole("button", { name: "Full refresh" }).isDisabled()).toBe(true);
  expect(await page.getByRole("button", { name: "Full refresh", description: "Send now and Full refresh wait for the display." }).count()).toBe(1);
  expect(await page.locator("#chirp").isEnabled()).toBe(true); // in the Alerts pane, which is hidden
  // Step 3: a try of the loop says nothing: a screen reader reads an alert whole when anything in it changes, or when
  // it shows again. Details stays open, only Try again hides, and the state is no live region.
  await details.click();
  await page.evaluate(() => {
    const w = window as unknown as { heard: string[] };
    w.heard = [];
    new MutationObserver((rs) => {
      for (const r of rs) {
        const el = r.target.nodeType === Node.TEXT_NODE ? r.target.parentElement! : (r.target as HTMLElement);
        const same = r.type === "attributes" && (r.oldValue !== null) === el.hidden; // hidden was set to what it was
        if (el.id === "live" && el.textContent) w.heard.push(`live: ${el.textContent}`);
        const live = !!el.closest('[role="alert"]') || (r.type === "attributes" && !!el.querySelector('[role="alert"]'));
        if (live && !same) w.heard.push(`${r.type} ${el.id}`);
      }
    }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ["hidden"], attributeOldValue: true });
  });
  const heard = () => page.evaluate(() => (window as unknown as { heard: string[] }).heard);
  await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "connecting" }));
  await eventually(async () => expect(await retry.isHidden()).toBe(true));
  // the try does not know yet what the display shows: the head and the image stay those of a lost display
  expect([await page.locator("#panel-head").textContent(), await page.locator("#frame").getAttribute("aria-label")]).toEqual(["Last sent frame", "The last sent frame"]);
  await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "not_found" }));
  await retry.waitFor();
  expect(await heard()).toEqual([]);
  expect(await less.getAttribute("aria-expanded")).toBe("true");
  expect(await page.locator("#st-conn").getAttribute("aria-live")).toBeNull();
  expect(await axe(page)).toEqual([]);
  // a new message is said once, so the count above can see one
  await page.evaluate(() => (window as unknown as Fake).fake.set({ Error: "The Bluetooth link broke." }));
  await page.getByRole("alert").filter({ hasText: "The Bluetooth link broke." }).waitFor();
  expect(await heard()).toEqual(["childList alert-text"]);
  // Step 4: the answer to a press is said once: by the alert when its message is new, else by the status line.
  const message = "The display does not answer. Make sure that it is on, charged and near this computer. stillboard tries again by itself.";
  /** answer presses `b` with the keyboard on a display that stays lost, and gives what is said until the try ends. */
  const answer = async (b: ReturnType<Page["locator"]>) => {
    await page.evaluate(() => (((window as unknown as { heard: string[] }).heard = []), ((window as unknown as Fake).fake.lost = true)));
    await b.focus();
    await page.keyboard.press("Enter");
    for (const state of ["Connecting", "Not found"]) await eventually(async () => expect(await page.locator("#st-conn").textContent()).toBe(state), 10_000);
    await page.waitForTimeout(150); // the status line gets its text after 30 ms
    return heard();
  };
  const fresh = await answer(retry);
  await page.getByRole("checkbox", { name: "Stocks" }).check();
  const showStocks = page.getByRole("button", { name: "Show Stocks now" });
  await showStocks.waitFor();
  const said = { fresh, retry: await answer(retry), show: await answer(showStocks), chirp: (await pane(page, "Alerts"), await answer(page.locator("#chirp"))) };
  expect(said).toEqual({ fresh: ["childList alert-text"], retry: [`live: ${message}`], show: [`live: ${message}`], chirp: [`live: ${message}`] });
  await page.evaluate(() => (((window as unknown as { heard: string[] }).heard = []), (window as unknown as Fake).fake.set({ Link: "connecting" })));
  await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "not_found" })); // the next try of the loop
  await page.waitForTimeout(150);
  expect(await heard()).toEqual([]);
  // a view with no data: the loop sends the new message with Busy, and then again without it
  await page.evaluate(() => {
    const { fake } = window as unknown as Fake;
    for (const Busy of ["full", ""]) fake.set({ Busy, Error: "The stocks view has no data yet. Try again after its first fetch." });
  });
  await page.waitForTimeout(150);
  expect(await heard()).toEqual(["childList alert-text"]);
  // Step 5: Try again keeps the focus on the page: on Details while the box shows, then on Send now, which sends again.
  // The display that comes back is said once, with the send.
  /** focus gives the id of the focus now and after 200 ms: a browser moves the focus off a hidden control late. */
  const focus = async () => {
    const id = () => page.evaluate(() => document.activeElement!.id || document.activeElement!.tagName);
    const now = await id();
    await page.waitForTimeout(200);
    return `${now} ${await id()}`;
  };
  await answer(retry);
  expect(await focus()).toBe("details details"); // the try failed: the box still shows
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = false));
  await retry.focus();
  await page.keyboard.press("Enter");
  await eventually(async () => expect(await retry.isHidden()).toBe(true));
  expect(await page.evaluate(() => document.activeElement?.tagName)).not.toBe("BODY");
  await eventually(async () => expect(await page.locator("#live").textContent()).toBe("Sent. Display connected"), 10_000);
  const back = await focus();
  expect(await page.locator("#panel-head").textContent()).toBe("On the display");
  expect(await page.getByRole("img", { name: "The frame on the display" }).count()).toBe(1);
  // Step 6: a try of the loop locks Send now, and the focus stays on it: also when Try again hides and no Details
  // can take the focus (WCAG 2.4.3).
  /** kept focuses `el` on a failed link, lets the loop start a try, and gives the id and aria-disabled of the focus. */
  const kept = async (el: string) => {
    await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "failed", Error: "write failed", Detail: "" }));
    await page.locator(el).focus();
    await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "connecting" }));
    await page.waitForTimeout(250); // a browser moves the focus off a disabled control at its next frames
    return page.evaluate(() => `${document.activeElement?.id} ${document.activeElement?.getAttribute("aria-disabled")}`);
  };
  expect([await kept("#send"), await kept("#retry")]).toEqual(["send true", "send true"]);
  // Step 7: on a failed link the loop takes the error away before its try, so the box hides at the press.
  /** leaves focuses `el` on a failed link, does `act`, waits until `gone` hides, and gives the {@link focus}. */
  const leaves = async (el: string, gone: string, act: () => Promise<unknown>) => {
    await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "failed", Error: "The display link failed.", Detail: "write failed" }));
    await page.locator(el).focus();
    await act();
    await eventually(async () => expect(await page.locator(gone).isHidden()).toBe(true));
    return focus();
  };
  const press = () => page.keyboard.press("Enter"), sent = () => eventually(async () => expect(await page.locator("#send").textContent()).toBe("Send now"), 10_000);
  const good = await leaves("#retry", "#alert", press);
  await sent();
  await page.evaluate(() => ((window as unknown as Fake).fake.lost = true));
  const bad = await leaves("#retry", "#alert", press);
  await sent();
  const after = await focus();
  // the loop gets the display back by itself, or finds that the panel sleeps: that message has no Details
  const alone = await leaves("#details", "#alert", () => page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "connected", Error: "", Detail: "" })));
  const asleep = await leaves("#details", "#details", () => page.evaluate(() => (window as unknown as Fake).fake.set({ Error: "Waits for the panel to wake.", Detail: "" })));
  expect({ back, good, bad, after, alone, asleep }).toEqual({ back: "send send", good: "send send", bad: "send send", after: "send send", alone: "send send", asleep: "retry retry" });
  // Step 8: a send that had to wait goes out later by itself, and that is said once. No other frame of the loop is said.
  /** frame lets the loop send a frame by itself, and gives what the status line says. */
  const frame = async () => {
    await page.evaluate(() => (((window as unknown as { heard: string[] }).heard = []), (window as unknown as Fake).fake.frame(800, 480)));
    await page.waitForTimeout(150);
    expect(await alert.isHidden()).toBe(true);
    return (await heard()).filter((x) => x.startsWith("live"));
  };
  const sleeps = page.getByRole("alert").filter({ hasText: "Waits for the panel to wake." });
  await page.evaluate(() => Object.assign((window as unknown as Fake).fake, { lost: false, holds: "Waits for the panel to wake." }));
  const tried = await frame(); // the display comes back after the Try again that failed in Step 7
  await page.evaluate(() => (window as unknown as Fake).fake.set({ Link: "not_found", Error: "The display does not answer." }));
  const comes = await frame(); // and with no press
  /** waiting presses `b` while the panel sleeps. */
  const waiting = async (b: string) => {
    await page.locator(b).focus();
    await page.keyboard.press("Enter");
    await eventually(async () => expect(await page.locator(b).getAttribute("aria-disabled")).toBeNull()); // a press locks it at once
    await sleeps.waitFor();
    await page.waitForTimeout(150); // the status line gets its text after 30 ms
  };
  await waiting("#send");
  const wakes = await frame(), next = await frame();
  await waiting("#chirp"); // a chirp sends no frame
  const chirped = await frame();
  await waiting("#send");
  await waiting("#chirp"); // and it does not end the wait of the send before it
  const both = await frame();
  await page.evaluate(() => {
    for (const Busy of ["full", ""]) (window as unknown as Fake).fake.set({ Busy, Error: "The stocks view has no data yet. Try again after its first fetch." });
  });
  const fetched = await frame();
  expect({ tried, comes, wakes, next, chirped, both, fetched }).toEqual({ tried: ["live: Sent. Display connected"], comes: ["live: Display connected"], wakes: ["live: Sent"], next: [], chirped: [], both: ["live: Sent"], fetched: ["live: Sent"] });
  await ctx.close();
}, 90_000);

/** stop reads the control that has the focus, once: its name, whether a focus ring shows, whether the point at its
 * centre shows it (on the screen, not under another part), its top and its size. Null when the focus left the page or went round. */
const stop = (page: Page) =>
  page.evaluate(async () => {
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))); // WebKit scrolls to the focus a frame later
    const el = document.activeElement as HTMLElement;
    const w = window as unknown as { seen?: WeakSet<Element> };
    w.seen ??= new WeakSet();
    if (el === document.body || w.seen.has(el)) return null;
    w.seen.add(el);
    // a switch or radio draws its ring on a parent or a sibling
    const rings = [el, el.parentElement, el.nextElementSibling].filter((e): e is Element => {
      const s = e && getComputedStyle(e);
      return !!s && s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0;
    });
    const r = el.getBoundingClientRect(), hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    const shown = !!hit && [el, ...rings].some((e) => e.contains(hit)); // WCAG 2.4.11
    return { id: el.id || el.dataset.key || el.getAttribute("aria-label") || el.textContent!.trim(), ring: rings.length > 0, shown, top: r.top + scrollY, h: r.height, w: r.width };
  });

// Tab and Shift+Tab reach each control with a focus ring, shown on the screen: in one column, in a wide window, and at
// a 200% text size. The walk goes down the page and then down each other pane from its tab. In one column the Tab
// order follows the page.
test("Tab moves down each pane and Shift+Tab back up, each control in view with a focus ring", async () => {
  // WebKit on macOS moves Tab only between text fields; Option+Tab reaches every control, as in Safari.
  const alt = process.platform === "darwin" && process.env.E2E_BROWSER === "webkit" ? "Alt+" : "";
  for (const [width, height, font] of [[390, 844, ""], [1440, 900, ""], [390, 844, "32px"]] as const) {
    const { ctx, page } = await open(browser, site.url, "nobar", { width, height });
    if (font) await page.evaluate((f) => (document.documentElement.style.fontSize = f), font); // the page CSP refuses an added style tag
    const seen: string[] = [];
    // Step 1: down the page, with the Views pane; then down each other pane from its tab
    for (const name of ["Views", "Alerts", "Display", "Stocks", "App"]) {
      const where = `${width} px${font && `, ${font} text`}, ${name}`;
      if (name !== "Views") await page.getByRole("tab", { name, exact: true }).click();
      let top = await page.evaluate(() => {
        (window as unknown as { seen?: WeakSet<Element> }).seen = new WeakSet();
        const el = document.activeElement!;
        return el === document.body ? -Infinity : el.getBoundingClientRect().top + scrollY;
      });
      for (let i = 0; i < 120; i++) {
        await page.keyboard.press(`${alt}Tab`);
        const at = await stop(page);
        if (!at) break;
        expect({ where, id: at.id, ring: at.ring, shown: at.shown }).toEqual({ where, id: at.id, ring: true, shown: true });
        // the eye and each grip keep the 32 px floor of a control
        if (at.id === "eye" || at.id.endsWith("-move")) expect({ where, id: at.id, small: at.w < 32 || at.h < 32 }).toEqual({ where, id: at.id, small: false });
        // in one column a control on the same row may sit a little higher than the one before it, never a row higher
        if (width < 500) expect({ where, id: at.id, up: at.top + at.h / 2 < top }).toEqual({ where, id: at.id, up: false });
        top = Math.max(top, at.top);
        seen.push(at.id);
      }
    }
    expect(seen.length).toBeGreaterThan(20);
    expect(seen.indexOf("ov")).toBeLessThan(seen.indexOf("find")); // the preview comes before the settings
    // the time field gets no :focus-visible in WebKit (3c58ade): CI runs this test on WebKit, so it must be reached
    expect(seen).toContain("fetch-at");
    for (const id of ["eye", "agents-move"]) expect(seen).toContain(id);
    // Step 2: back up the page from the end of the App pane
    await page.evaluate(() => ((window as unknown as { seen?: WeakSet<Element> }).seen = new WeakSet()));
    let back = 0;
    for (let i = 0; i < 120; i++) {
      await page.keyboard.press(`Shift+${alt}Tab`);
      const at = await stop(page);
      if (!at) break;
      const where = `${width} px${font && `, ${font} text`}, back`;
      expect({ where, id: at.id, ring: at.ring, shown: at.shown }).toEqual({ where, id: at.id, ring: true, shown: true });
      back++;
    }
    expect(back).toBeGreaterThan(8); // the App pane, its tab, the find bar, the preview and the rail
    await ctx.close();
  }
}, 180_000);

// Layout faults that came back before: a cut state label in a short window, settings under the preview on a wide
// window, a horizontal scroll in a narrow window, and a ticker symbol or a unit text that wraps.
test("the layout holds in a short, a wide and a narrow window", async () => {
  const { ctx, page } = await open(browser, site.url, "nobar&data=worst", { width: 1280, height: 530 });
  const cut = await page.locator(".state").evaluate((e) => e.querySelector("#st-conn")!.getBoundingClientRect().bottom - e.getBoundingClientRect().bottom);
  expect(cut).toBeLessThanOrEqual(0);
  const panel = (await page.locator(".panel").boundingBox())!, side = (await page.locator(".side").boundingBox())!;
  expect(side.x + side.width <= panel.x || side.x >= panel.x + panel.width).toBe(true); // the settings beside the preview, not under it
  // a wide window: rail, preview, settings, in the markup order; the actions sit under the facts, the alert under them
  await page.setViewportSize({ width: 1440, height: 900 });
  const box = async (s: string) => (await page.locator(s).boundingBox())!;
  const wide = await box(".panel"), facts = await box(".facts"), full = await box("#full");
  expect(wide.x + wide.width).toBeLessThanOrEqual((await box(".side")).x);
  expect((await box("#send")).y).toBeLessThanOrEqual(facts.y + facts.height + 48);
  expect((await box("#alert")).y).toBeGreaterThanOrEqual(full.y + full.height);
  await page.setViewportSize({ width: 1280, height: 530 });
  // heads and labels are the body face in sentence case; only the wordmark and the state show the pixel face of the panel
  const faces = await page.locator("h2, h3, legend, label, .file > span").evaluateAll((els) =>
    els.map((e) => `${e.textContent!.trim().slice(0, 20)}: ${getComputedStyle(e).fontFamily} ${getComputedStyle(e).textTransform}`));
  expect(faces.filter((f) => /Silkscreen|uppercase/.test(f))).toEqual([]);
  // a select draws its own chevron, so the system scheme gives it no native fill; axe passes in both schemes
  expect(await page.locator("#mashup select").evaluateAll((s) => s.map((x) => getComputedStyle(x).appearance))).toEqual(Array(4).fill("none"));
  // one look for each kind of control: the primary action is key green, a tab is text with a bar, a choice is a
  // thumb in a track, and a button is raised by a 1-bit shadow
  await pane(page, "Alerts");
  for (const colorScheme of ["dark", "light"] as const) {
    await page.emulateMedia({ colorScheme });
    expect({ colorScheme, faults: await axe(page) }).toEqual({ colorScheme, faults: [] });
    const kinds = await page.evaluate(() => {
      const cs = (s: string) => getComputedStyle(document.querySelector(s)!);
      return { send: cs("#send").backgroundColor, tab: cs('[role="tab"][aria-selected="true"]').backgroundColor, cell: cs(".cells input:checked + span").boxShadow, button: cs("#chirp").boxShadow !== "none" };
    });
    expect({ colorScheme, ...kinds }).toEqual({ colorScheme, send: "rgb(47, 125, 58)", tab: "rgba(0, 0, 0, 0)", cell: "none", button: true });
    // WCAG 1.4.11: at volume 1 the thumb is the one mark of the value. The pixels that differ from the shot at 50
    // hold it; the one with the most contrast has 3:1 or more against the paper (the corner of the shot).
    const shot = async (v: number) => (await setVolume(page, v), (await page.locator("#vol").screenshot()).toString("base64"));
    const low = await shot(1), high = await shot(50);
    const thumb = await page.evaluate(async ([a, b]) => {
      const load = (s: string) => new Promise<ImageData>((ok) => {
        const i = new Image();
        i.onload = () => {
          const x = Object.assign(document.createElement("canvas"), { width: i.width, height: i.height }).getContext("2d")!;
          x.drawImage(i, 0, 0);
          ok(x.getImageData(0, 0, i.width, i.height));
        };
        i.src = `data:image/png;base64,${s}`;
      });
      const [p, q] = await Promise.all([load(a!), load(b!)]);
      const f = (c: number) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
      const lum = (k: number) => 0.2126 * f(p.data[k]!) + 0.7152 * f(p.data[k + 1]!) + 0.0722 * f(p.data[k + 2]!);
      const paper = lum(0);
      let best = 1;
      for (let k = 0; k < p.data.length; k += 4) {
        if ([0, 1, 2].every((i) => p.data[k + i] === q.data[k + i])) continue;
        best = Math.max(best, (Math.max(lum(k), paper) + 0.05) / (Math.min(lum(k), paper) + 0.05));
      }
      return Math.round(best * 10) / 10;
    }, [low, high]);
    expect({ colorScheme, thumb: thumb >= 3 }).toEqual({ colorScheme, thumb: true });
    await setVolume(page, 50);
  }
  // the slider says its own value: the number beside "Volume" is not in its name
  expect(await page.getByRole("slider", { name: "Volume", exact: true }).count()).toBe(1);
  // a contrast theme (forced colors) keeps the selected cell and the thumb of a switch apart from their ground.
  // Only Chromium emulates it.
  if ((process.env.E2E_BROWSER ?? "chromium") === "chromium") {
    await pane(page, "Alerts");
    await page.emulateMedia({ forcedColors: "active" });
    const looks = await page.evaluate(() => {
      const bg = (e: Element, p?: string) => getComputedStyle(e, p).backgroundColor;
      const cell = (on: boolean) => document.querySelector(`input[name="gap"]${on ? ":checked" : ":not(:checked)"} + span`)!;
      const thumb = (id: string) => { const t = document.querySelector(`#${id} + .switch__track`)!; return bg(t, "::after") !== bg(t); };
      const tab = (on: boolean) => document.querySelector(`[role="tab"][aria-selected="${on}"]`)!;
      return { cell: bg(cell(true)) !== bg(cell(false)), on: thumb("chirp-on"), off: thumb("mask"), tab: bg(tab(true)) !== bg(tab(false)) };
    });
    expect(looks).toEqual({ cell: true, on: true, off: true, tab: true });
    // each item of the move menu, locked or not, looks different with the focus
    await pane(page, "Views");
    await page.locator("#view-list .grip").first().focus();
    await page.keyboard.press("Enter"); // the first row: the focus goes to Move down, and Move up is locked
    const item = async (name: string) => (await page.getByRole("menuitem", { name }).screenshot()).toString("base64");
    const [downOn, upOff] = [await item("Move down"), await item("Move up")];
    await page.keyboard.press("ArrowUp");
    expect({ down: downOn !== (await item("Move down")), up: upOff !== (await item("Move up")) }).toEqual({ down: true, up: true });
    await page.keyboard.press("Escape");
    await page.emulateMedia({ forcedColors: "none" });
  }
  // a low battery has its mark, and an old reading its age
  expect(await page.locator("#st-batt").textContent()).toBe("4% Low 3.31 V, 7 h ago");
  await page.setViewportSize({ width: 320, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0);
  // a narrow window does not draw the wordmark, but it stays the h1 of the page
  expect(await page.getByRole("heading", { level: 1, name: "stillboard" }).count()).toBe(1);
  // the five tabs keep one row in a 320 px window
  expect(new Set(await page.locator('[role="tab"]').evaluateAll((ts) => ts.map((t) => Math.round(t.getBoundingClientRect().top)))).size).toBe(1);
  // WCAG 1.4.10: in a 320 px window Fetch now goes under the time field, so the field shows its whole value
  await pane(page, "Stocks");
  const [time, fetch] = [(await page.locator("#fetch-at").boundingBox())!, (await page.locator("#stocks-fetch").boundingBox())!];
  expect(fetch.y).toBeGreaterThanOrEqual(time.y + time.height);
  expect(await page.getByRole("button", { name: /^Send/ }).isVisible()).toBe(true);
  for (const name of ["Views", "Display", "Stocks"]) {
    const lines = await (await pane(page, name)).locator(".tickers__sym, .unit span").evaluateAll((els) =>
      els.map((e) => {
        const r = document.createRange();
        r.selectNodeContents(e);
        return { text: e.textContent, lines: new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size, cut: e.scrollWidth > e.clientWidth };
      }),
    );
    expect(lines.filter((l) => l.lines !== 1 || l.cut)).toEqual([]);
  }
  // the question "Remove the key?" keeps both of its answers in the window, here and at a 200% text size
  const answers = async () => {
    const stocks = await pane(page, "Stocks");
    await stocks.getByRole("button", { name: "Remove key" }).click();
    const right = await stocks.locator(".ask button").evaluateAll((bs) => bs.map((b) => Math.round(b.getBoundingClientRect().right - innerWidth)));
    await page.keyboard.press("Escape");
    return right.map((over) => Math.max(0, over)); // the px outside the window: Remove, Cancel
  };
  const at320 = await answers();
  // the battery detail takes no style from the view options
  expect(await page.locator("#st-batt .sub").evaluate((e) => getComputedStyle(e).borderLeftWidth)).toBe("0px");
  // no tab and no mashup list is cut, also at a 200% text size
  const cutLinks = () => page.locator('[role="tab"]').evaluateAll((as) => as.filter((a) => a.scrollWidth > a.clientWidth).map((a) => a.textContent));
  await page.setViewportSize({ width: 1440, height: 900 });
  expect(await cutLinks()).toEqual([]);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => (document.documentElement.style.fontSize = "32px")); // the page CSP refuses an added style tag
  expect(await cutLinks()).toEqual([]);
  expect({ at320, big: await answers() }).toEqual({ at320: [0, 0], big: [0, 0] });
  await pane(page, "Views");
  expect((await page.locator("#mashup select").first().boundingBox())!.width).toBeGreaterThan(250);
  await ctx.close();
});
