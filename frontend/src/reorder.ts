// Reorder by a grip: a pointer drag lifts the row and the others slide aside; the arrow keys move it one place;
// a click opens a move menu (WCAG 2.5.7: a way with no drag). The status line says each pick up, move and cancel.
import { $ } from "./dom";

const GRIP = '<svg class="ico" viewBox="0 0 16 16" aria-hidden="true"><path d="M5.5 3.5h1M9.5 3.5h1M5.5 8h1M9.5 8h1M5.5 12.5h1M9.5 12.5h1"/></svg>';
const still = () => matchMedia("(prefers-reduced-motion: reduce)").matches;

/** grip makes the move button of the row with key `key` and name `name`: a menu button (APG menu button pattern). */
export function grip(key: string, name: string): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.className = "grip";
  b.dataset.key = `${key}-move`;
  b.dataset.row = key;
  b.dataset.name = name;
  b.innerHTML = GRIP;
  b.setAttribute("aria-label", `Move ${name}`);
  b.setAttribute("aria-describedby", "grip-help");
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-expanded", "false");
  return b;
}

const pressed = new WeakSet<HTMLElement>(); // the lists with a press on a grip
const later = new WeakMap<HTMLElement, () => void>(); // a redraw of a list that waits for its press to end

/**
 * held says whether a press on a grip in `list` is on. Then it keeps `redraw` and runs it once when the press ends: a
 * redraw would take the row from under the pointer. With no press it forgets an older redraw, as the caller draws now.
 */
export function held(list: HTMLElement, redraw: () => void): boolean {
  if (!pressed.has(list)) return (later.delete(list), false);
  later.set(list, redraw);
  return true;
}

/** release ends the press on `list` and runs the redraw that waited for it. */
function release(list: HTMLElement) {
  pressed.delete(list);
  const redraw = later.get(list);
  later.delete(list);
  redraw?.();
}

/** say puts a line in the status line, for a screen reader. */
const say = (text: string) => ($("#live").textContent = text);

/** slide moves each row of `rs` from where it was (`from`, the tops before a DOM move) to where it is now. */
function slide(rs: HTMLElement[], from: Map<HTMLElement, number>, skip?: HTMLElement) {
  if (still()) return;
  for (const x of rs) {
    const dy = (from.get(x) ?? 0) - x.getBoundingClientRect().top;
    if (x === skip || !dy) continue;
    x.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: 160, easing: "cubic-bezier(0.23, 1, 0.32, 1)" });
  }
}

/** box gives the place of `x` at rest, less the translate of a slide that still runs: a quick next drag aims right. */
function box(x: HTMLElement) {
  const q = x.getBoundingClientRect(), t = getComputedStyle(x).transform;
  const dy = t === "none" ? 0 : new DOMMatrixReadOnly(t).m42;
  return { top: q.top - dy, bottom: q.bottom - dy, height: q.height };
}

/**
 * flash marks row `r` where it landed: an ink ring and a faint ink tint hold for a moment, then fade together, like an
 * e-paper ghost that settles. Colour only, so it stays with reduced motion.
 */
const flash = (r: HTMLElement) =>
  r.animate(
    [
      { outline: "2px solid var(--color-ink)", background: "color-mix(in oklch, var(--color-ink) 14%, transparent)" },
      { outline: "2px solid var(--color-ink)", background: "color-mix(in oklch, var(--color-ink) 14%, transparent)", offset: 0.4 },
      { outline: "2px solid transparent", background: "transparent" },
    ],
    { duration: 1400, easing: "ease-out" }, // it holds, then settles: a ghost that is read, not a blink
  );

/**
 * sortable lets the grips in `list` reorder its rows (the children that hold a grip). After a move it calls `done`
 * with the row keys in their new order. `rows` gives the rows; by default the children of `list`.
 */
export function sortable(list: HTMLElement, done: (keys: string[], grip: HTMLButtonElement) => void, rows = () => [...list.children] as HTMLElement[]) {
  list.dataset.sortable = ""; // a list inside a list: each one moves only its own rows
  // The save after a move draws the list again with new rows. Mark the new row of the one that landed, else its mark
  // dies with the old element before anyone sees it.
  let landed: { row: HTMLElement; key: string; at: number } | null = null;
  const land = (r: HTMLElement, b: HTMLButtonElement) => (flash(r), (landed = { row: r, key: b.dataset.row!, at: performance.now() }));
  new MutationObserver(() => {
    if (!landed || landed.row.isConnected || performance.now() - landed.at > 1400) return;
    const now = rows().find((x) => x.querySelector<HTMLElement>(".grip")?.dataset.row === landed!.key);
    if (now) (flash(now), (landed.row = now));
  }).observe(list, { childList: true });
  const mine = (t: EventTarget | null) => { const b = (t as HTMLElement).closest<HTMLButtonElement>(".grip"); return b?.closest("[data-sortable]") === list ? b : null; };
  const keys = () => rows().map((r) => r.querySelector<HTMLElement>(".grip")!.dataset.row!);
  const rowOf = (b: HTMLElement) => rows().find((r) => r.contains(b))!;
  const tops = () => new Map(rows().map((x) => [x, x.getBoundingClientRect().top]));
  const place = (b: HTMLElement) => `place ${rows().indexOf(rowOf(b)) + 1} of ${rows().length}`;
  let dragged = false; // a drag ends with a click on the grip; that click must not open the menu

  /** moveTo puts the row of grip `b` at place `to` (0 based), slides the rows, says it and saves. */
  const moveTo = (b: HTMLButtonElement, to: number) => {
    const all = rows(), r = rowOf(b), i = all.indexOf(r);
    to = Math.max(0, Math.min(all.length - 1, to));
    if (to === i) return;
    const before = tops(), at = all[to]!;
    at.parentElement!.insertBefore(r, to < i ? at : at.nextElementSibling);
    slide(rows(), before);
    land(r, b);
    b.focus();
    say(`${b.dataset.name} moved to ${place(b)}.`);
    done(keys(), b);
  };

  // Step 1: the arrow keys move a row one place; the focus stays on its grip
  list.addEventListener("keydown", (e) => {
    const b = mine(e.target), d = { ArrowUp: -1, ArrowDown: 1 }[e.key];
    if (!b || !d) return;
    e.preventDefault();
    moveTo(b, rows().indexOf(rowOf(b)) + d);
  });

  // Step 2: a click (a press with no drag, or Enter or Space) opens the move menu of the row
  list.addEventListener("click", (e) => {
    let b = mine(e.target);
    if (!b || dragged) return void (dragged = false);
    const key = b.dataset.key!;
    release(list); // a redraw that waited for this press runs first: the menu opens on the row as it is now
    b = list.querySelector<HTMLButtonElement>(`[data-key="${CSS.escape(key)}"]`);
    if (!b) return;
    if (b.getAttribute("aria-expanded") === "true") return void document.querySelector(".move-menu")?.dispatchEvent(new Event("close")); // a second press closes it
    const n = rows().length;
    menu(b, rows().indexOf(rowOf(b)), n, (to) => moveTo(b, to === "top" ? 0 : to === "bottom" ? n - 1 : rows().indexOf(rowOf(b)) + to));
  });

  // Step 3: a drag from the grip. The row follows the pointer; the others slide aside as it passes their middle.
  // The window gets the moves, as a row that moves in the DOM loses its pointer capture.
  list.addEventListener("pointerdown", (e) => {
    const b = mine(e.target);
    if (!b || e.button !== 0) return;
    e.preventDefault(); // no text selection while the row moves
    pressed.add(list); // from the press: the focus move can start a redraw before the pointer moves
    b.focus();
    const r = rowOf(b), start = rows(), y0 = e.clientY, top0 = box(r).top;
    dragged = false;
    const move = (m: PointerEvent) => {
      if (!dragged && Math.abs(m.clientY - y0) < 4) return; // a press, not a drag yet
      if (!dragged) (dragged = true, r.classList.add("is-lifted"), say(`${b.dataset.name} picked up, ${place(b)}.`));
      const over = rows().find((x) => { const q = box(x); return x !== r && m.clientY >= q.top && m.clientY <= q.bottom; });
      if (over) {
        const q = box(over), mid = q.top + q.height / 2, after = rows().indexOf(over) > rows().indexOf(r);
        if (after ? m.clientY > mid : m.clientY < mid) {
          const before = tops();
          over.parentElement!.insertBefore(r, after ? over.nextElementSibling : over);
          slide(rows(), before, r);
        }
      }
      // the row's own place without its transform, so it stays under the pointer
      r.style.transform = "";
      const dy = m.clientY - y0 - (box(r).top - top0);
      r.style.transform = `translateY(${dy}px)`;
    };
    const end = (cancel: boolean) => {
      removeEventListener("pointermove", move);
      removeEventListener("pointerup", up);
      removeEventListener("pointercancel", up);
      removeEventListener("keydown", esc, true);
      // the click of a press with no drag releases first; this release is for a press that gets no click
      if (!dragged) return void setTimeout(() => release(list));
      pressed.delete(list); // before done: its redraw draws now
      if (cancel) {
        const before = tops();
        for (const x of start) x.parentElement!.append(x); // the order of the start
        slide(rows(), before);
      }
      r.classList.remove("is-lifted");
      const last = r.getBoundingClientRect().top;
      r.style.transform = "";
      if (!still()) r.animate([{ transform: `translateY(${last - r.getBoundingClientRect().top}px)` }, { transform: "none" }], { duration: 160, easing: "cubic-bezier(0.23, 1, 0.32, 1)" });
      if (cancel || keys().join() === start.map((x) => x.querySelector<HTMLElement>(".grip")!.dataset.row).join()) {
        say(`${b.dataset.name}: move cancelled, ${place(b)}.`);
      } else {
        land(r, b);
        say(`${b.dataset.name} moved to ${place(b)}.`);
        done(keys(), b); // its redraw clears a redraw that waits
      }
      release(list);
    };
    const up = () => end(false);
    const esc = (k: KeyboardEvent) => { if (k.key === "Escape") (k.preventDefault(), k.stopPropagation(), end(true)); };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
    addEventListener("pointercancel", up);
    addEventListener("keydown", esc, true);
  });
}

/**
 * menu opens the move menu of grip `b` (row `i` of `n`) under the grip: Move to top, up, down and to bottom.
 * Arrow keys, Home and End move in it; Escape or Tab closes it; a pick calls `go`.
 */
function menu(b: HTMLButtonElement, i: number, n: number, go: (to: "top" | "bottom" | -1 | 1) => void) {
  // Step 1: one menu at a time, under the grip
  document.querySelector(".move-menu")?.dispatchEvent(new Event("close"));
  const m = document.createElement("div");
  m.className = "move-menu";
  m.id = `${b.dataset.key}-menu`;
  m.setAttribute("role", "menu");
  m.setAttribute("aria-label", b.getAttribute("aria-label")!);
  const picks: [string, string, "top" | "bottom" | -1 | 1, boolean][] = [
    ["Move to top", "top", "top", i > 0], ["Move up", "up", -1, i > 0],
    ["Move down", "down", 1, i < n - 1], ["Move to bottom", "bottom", "bottom", i < n - 1],
  ];
  for (const [label, icon, to, can] of picks) {
    const x = document.createElement("button");
    x.type = "button";
    x.setAttribute("role", "menuitem");
    x.tabIndex = -1;
    x.innerHTML = `<svg class="ico" aria-hidden="true"><use href="#i-${icon}"/></svg><span></span>`;
    x.querySelector("span")!.textContent = label;
    if (!can) x.setAttribute("aria-disabled", "true"); // stays in the menu, so the keys find each item where they expect it
    x.addEventListener("click", () => can && (close(), go(to)));
    m.append(x);
  }
  b.after(m);
  b.setAttribute("aria-controls", m.id);
  b.setAttribute("aria-expanded", "true");
  const items = [...m.querySelectorAll<HTMLButtonElement>("[role=menuitem]")];
  (items.find((x) => !x.hasAttribute("aria-disabled")) ?? items[0])!.focus();
  // Step 2: keys in the menu; close on Escape (the focus goes back to the grip), Tab, or a press outside
  const close = (back = false) => {
    m.remove();
    b.setAttribute("aria-expanded", "false");
    b.removeAttribute("aria-controls");
    removeEventListener("pointerdown", outside, true);
    if (back) b.focus();
  };
  const outside = (e: Event) => { if (!m.contains(e.target as Node) && !b.contains(e.target as Node)) close(); };
  m.addEventListener("close", () => close());
  m.addEventListener("keydown", (e) => {
    const k = items.indexOf(document.activeElement as HTMLButtonElement), last = items.length - 1;
    const j = { ArrowDown: k + 1 > last ? 0 : k + 1, ArrowUp: k - 1 < 0 ? last : k - 1, Home: 0, End: last }[e.key];
    if (j !== undefined) return (e.preventDefault(), items[j]!.focus());
    if (e.key === "Escape") return (e.preventDefault(), e.stopPropagation(), close(true));
    if (e.key === "Tab") close(); // the focus moves on as Tab says
  });
  addEventListener("pointerdown", outside, true);
}
