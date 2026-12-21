// The settings sections: tabs (layout "a"), jump links over one sheet ("b"), or cards the person moves and folds ("c").
import { $ } from "./dom";
import { grip, sortable } from "./reorder";

const asked = new URLSearchParams(location.search).get("layout");
const layout = asked === "b" || asked === "c" ? asked : "a";
const nav = $("#jump");
const groups = [...document.querySelectorAll<HTMLElement>(".settings > .group")];

/** title gives the visible name of group `g`. */
const title = (g: HTMLElement) => g.querySelector("h2")!.textContent!.trim();

/** startSections starts the section navigation of the chosen layout. The page markup is layout "a". */
export function startSections() {
  if (layout === "a") return tabs();
  // b and c: plain sections, each named by its heading
  document.documentElement.dataset.layout = layout;
  nav.removeAttribute("role");
  for (const g of groups) {
    g.removeAttribute("role");
    g.removeAttribute("tabindex");
    g.removeAttribute("data-off");
    g.setAttribute("aria-labelledby", g.querySelector("h2")!.id);
  }
  if (layout === "b") jumps();
  else cards();
}

/** tabs shows one group at a time. Arrow keys, Home and End move between the tabs, as the APG tabs pattern says. */
function tabs() {
  const btns = [...nav.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  /** pick shows the group of tab `k` and hides the rest. */
  const pick = (k: number) => {
    for (const [j, g] of groups.entries()) {
      g.toggleAttribute("data-off", j !== k); // not hidden: settings.ts sets hidden on a view group that is not built
      btns[j]!.setAttribute("aria-selected", String(j === k));
      btns[j]!.tabIndex = j === k ? 0 : -1;
    }
    history.replaceState(null, "", `${location.search}#${groups[k]!.id}`);
  };
  btns.forEach((b, k) => b.addEventListener("click", () => pick(k)));
  nav.addEventListener("keydown", (e) => {
    const i = btns.indexOf(document.activeElement as HTMLButtonElement), n = btns.length;
    const j = { ArrowRight: i + 1, ArrowLeft: i - 1 + n, Home: 0, End: n - 1 }[e.key];
    if (i < 0 || j === undefined) return;
    e.preventDefault();
    btns[j % n]!.focus();
    pick(j % n);
  });
  const k = groups.findIndex((g) => `#${g.id}` === location.hash);
  if (k > 0) pick(k);
}

/** jumps puts a link to each group above the sheet. The target group gets a mark through :target. */
function jumps() {
  nav.replaceChildren(
    ...groups.map((g) => {
      const a = document.createElement("a");
      a.href = `#${g.id}`;
      a.textContent = title(g);
      return a;
    }),
  );
}

// ---- cards ----

const KEY = "stillboard.cards"; // the order and the folded cards, in this window only
type Cards = { order: string[]; folded: string[] };

/** load gives the saved card state, or the page order with nothing folded. */
function load(): Cards {
  try {
    const c = JSON.parse(localStorage.getItem(KEY) ?? "") as Cards;
    if (Array.isArray(c.order) && Array.isArray(c.folded)) return c;
  } catch {}
  return { order: groups.map((g) => g.id), folded: [] };
}

/** cards lets the person move each group by its grip (drag, or the arrow keys) and fold it. */
function cards() {
  // Step 1: put the groups in the saved order; a group the save does not know goes last
  nav.remove();
  const box = groups[0]!.parentElement!, file = box.querySelector(".file");
  const st = load();
  const rank = (g: HTMLElement) => (st.order.includes(g.id) ? st.order.indexOf(g.id) : groups.length);
  for (const g of [...groups].sort((a, b) => rank(a) - rank(b))) box.insertBefore(g, file);
  // Step 2: a grip and a Fold button in each card head
  for (const g of groups) {
    const head = g.querySelector(".group__head")!;
    const fold = document.createElement("button");
    fold.type = "button";
    fold.className = "link card__fold";
    fold.setAttribute("aria-controls", g.id);
    fold.addEventListener("click", () => setFold(g, !g.classList.contains("is-folded")));
    head.prepend(grip(g.id, title(g)));
    head.append(fold);
    setFold(g, st.folded.includes(g.id), false);
  }
  sortable(box, save, cardsNow);

  /** setFold folds or opens card `g`; a folded card keeps only its head. */
  function setFold(g: HTMLElement, on: boolean, keep = true) {
    g.classList.toggle("is-folded", on);
    const b = g.querySelector<HTMLButtonElement>(".card__fold")!;
    b.textContent = on ? "Open" : "Fold";
    b.setAttribute("aria-expanded", String(!on));
    b.setAttribute("aria-label", `${on ? "Open" : "Fold"} ${title(g)}`);
    if (keep) save();
  }
  /** cardsNow gives the cards in their page order. */
  function cardsNow() {
    return [...box.querySelectorAll<HTMLElement>(":scope > .group")];
  }
  /** save keeps the order and the folded cards. */
  function save() {
    const all = cardsNow();
    localStorage.setItem(KEY, JSON.stringify({ order: all.map((g) => g.id), folded: all.filter((g) => g.classList.contains("is-folded")).map((g) => g.id) }));
  }
}
