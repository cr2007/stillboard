// Reorder by a grip: a pointer drag moves the row, the arrow keys move it one place, and a click opens a move menu
// (WCAG 2.5.7: a way with no drag). The status line says each move.
import { $ } from "./dom";

const GRIP = '<svg class="ico" viewBox="0 0 16 16" aria-hidden="true"><path d="M5.5 3.5h1M9.5 3.5h1M5.5 8h1M9.5 8h1M5.5 12.5h1M9.5 12.5h1"/></svg>';

/** grip makes the move button of the row with key `key` and name `name`. */
export function grip(key: string, name: string): HTMLButtonElement {
  const b = document.createElement("button");
  b.type = "button";
  b.className = "grip";
  b.dataset.key = `${key}-move`;
  b.dataset.row = key;
  b.innerHTML = GRIP;
  b.setAttribute("aria-label", `Move ${name}`);
  b.setAttribute("aria-describedby", "grip-help");
  b.setAttribute("aria-expanded", "false");
  return b;
}

/**
 * sortable lets the grips in `list` reorder its rows (the children that hold a grip). After a move it calls `done`
 * with the row keys in their new order. `rows` gives the rows; by default the children of `list`.
 */
export function sortable(list: HTMLElement, done: (keys: string[], grip: HTMLButtonElement) => void, rows = () => [...list.children] as HTMLElement[]) {
  list.dataset.sortable = ""; // a list inside a list: each one moves only its own rows
  const mine = (t: EventTarget | null) => { const b = (t as HTMLElement).closest<HTMLButtonElement>(".grip"); return b?.closest("[data-sortable]") === list ? b : null; };
  let dragged = false; // a drag ends with a click on the grip; that click must not open the menu

  /** moveTo puts the row of grip `b` at place `to` (0 based), says it and saves. */
  const moveTo = (b: HTMLButtonElement, to: number) => {
    const all = rows(), r = rowOf(b), i = all.indexOf(r);
    to = Math.max(0, Math.min(all.length - 1, to));
    if (to === i) return;
    const at = all[to]!;
    at.parentElement!.insertBefore(r, to < i ? at : at.nextElementSibling);
    b.focus();
    say(b, to + 1, all.length);
    done(keys(), b);
  };
  const keys = () => rows().map((r) => r.querySelector<HTMLElement>(".grip")!.dataset.row!);
  const rowOf = (b: HTMLElement) => rows().find((r) => r.contains(b))!;

  // Step 1: the keys move a row one place; the focus stays on its grip
  list.addEventListener("keydown", (e) => {
    const b = mine(e.target), d = { ArrowUp: -1, ArrowDown: 1 }[e.key];
    if (!b || !d) return;
    e.preventDefault();
    moveTo(b, rows().indexOf(rowOf(b)) + d);
  });

  // Step 2: a click (a press with no drag, or Enter) opens the move menu of the row
  list.addEventListener("click", (e) => {
    const b = mine(e.target);
    if (!b || dragged) return void (dragged = false);
    menu(b, rowOf(b), rows().length, (to) => moveTo(b, to === "top" ? 0 : to === "bottom" ? rows().length - 1 : rows().indexOf(rowOf(b)) + to));
  });

  // Step 2: a drag from the grip; the window gets the moves, as a row that moves loses its pointer capture
  list.addEventListener("pointerdown", (e) => {
    const b = mine(e.target);
    if (!b || e.button !== 0) return;
    e.preventDefault(); // no text selection while the row moves
    b.focus();
    const r = rowOf(b), start = keys().join();
    dragged = false;
    const move = (m: PointerEvent) => {
      const over = rows().find((x) => { const q = x.getBoundingClientRect(); return x !== r && m.clientY >= q.top && m.clientY <= q.bottom; });
      if (!over) return;
      dragged = true;
      r.classList.add("is-dragging");
      const q = over.getBoundingClientRect();
      over.parentElement!.insertBefore(r, m.clientY < q.top + q.height / 2 ? over : over.nextElementSibling);
    };
    const up = () => {
      removeEventListener("pointermove", move);
      removeEventListener("pointerup", up);
      removeEventListener("pointercancel", up);
      r.classList.remove("is-dragging");
      if (keys().join() === start) return;
      say(b, rows().indexOf(r) + 1, rows().length);
      done(keys(), b as HTMLButtonElement);
    };
    addEventListener("pointermove", move);
    addEventListener("pointerup", up);
    addEventListener("pointercancel", up);
  });
}

/** say puts "X moved to place N of M" in the status line, for a screen reader. */
function say(b: HTMLElement, n: number, of: number) {
  $("#live").textContent = `${b.getAttribute("aria-label")!.replace(/^Move /, "")} moved to place ${n} of ${of}.`;
}

/** menu shows Move to top, up, down and to bottom as icons on the row; a pick calls `go`. Escape or a press elsewhere closes it. */
function menu(b: HTMLButtonElement, r: HTMLElement, n: number, go: (to: "top" | "bottom" | -1 | 1) => void) {
  // Step 1: one menu at a time
  document.querySelector(".move-menu")?.remove();
  const m = document.createElement("span");
  m.className = "move-menu";
  m.setAttribute("role", "group");
  m.setAttribute("aria-label", b.getAttribute("aria-label")!);
  const i = [...r.parentElement!.children].indexOf(r);
  const picks: [string, string, "top" | "bottom" | -1 | 1, boolean][] = [
    ["Move to top", "top", "top", i > 0], ["Move up", "up", -1, i > 0],
    ["Move down", "down", 1, i < n - 1], ["Move to bottom", "bottom", "bottom", i < n - 1],
  ];
  for (const [label, icon, to, can] of picks) {
    const x = document.createElement("button");
    x.type = "button";
    x.className = "icon-btn";
    x.setAttribute("aria-label", label);
    x.title = label;
    x.innerHTML = `<svg class="ico" aria-hidden="true"><use href="#i-${icon}"/></svg>`;
    x.disabled = !can;
    x.addEventListener("click", () => (close(), go(to)));
    m.append(x);
  }
  (b.closest(".group__head") ?? r).append(m); // the end of the row: its own line under the name
  b.setAttribute("aria-expanded", "true");
  m.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
  // Step 2: close on Escape (the focus goes back to the grip) or on a press outside
  const close = (back = false) => {
    m.remove();
    b.setAttribute("aria-expanded", "false");
    removeEventListener("pointerdown", outside, true);
    if (back) b.focus();
  };
  const outside = (e: Event) => { if (!m.contains(e.target as Node)) close(); };
  m.addEventListener("keydown", (e) => { if (e.key === "Escape") (e.stopPropagation(), close(true)); });
  addEventListener("pointerdown", outside, true);
}
