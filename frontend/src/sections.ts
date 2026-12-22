// The settings sections: tabs (layout "a"), jump links over one sheet ("b"), cards the person moves and folds ("c"),
// or one sheet under one bar that finds a setting and jumps to a group ("d").
import { $ } from "./dom";
import { grip, sortable } from "./reorder";

const asked = new URLSearchParams(location.search).get("layout");
const layout = asked === "b" || asked === "c" || asked === "d" ? asked : "a";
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
  if (layout === "c") return cards();
  jumps(layout === "d");
  if (layout === "d") find();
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

/** jumps puts a link to each group above the sheet, with the group icon when `icons`. The target group gets a mark through :target. */
function jumps(icons = false) {
  nav.replaceChildren(
    ...groups.map((g) => {
      const a = document.createElement("a");
      a.href = `#${g.id}`;
      if (icons) a.append(g.querySelector("h2 .ico")!.cloneNode(true));
      a.append(title(g));
      return a;
    }),
  );
}

/**
 * find puts a search field on the bar. Each word must be in the text or the keywords (data-keys) of an option;
 * the other options and the groups with no match hide, and each jump link counts the matches of its group.
 */
function find() {
  // Step 1: the field, first on the bar, and a line for no match
  const row = document.createElement("div");
  row.className = "find";
  row.setAttribute("role", "search");
  row.innerHTML = `<label class="sr" for="find">Find a setting</label><svg class="ico" aria-hidden="true"><use href="#i-search"/></svg><input id="find" type="search" autocomplete="off" spellcheck="false" placeholder="Find a setting: volume, dark, secrets" aria-describedby="find-none">`;
  nav.prepend(row);
  const box = row.querySelector("input")!, links = [...nav.querySelectorAll("a")];
  const none = document.createElement("p");
  none.id = "find-none";
  none.className = "field__help find__none";
  none.setAttribute("role", "status");
  groups.at(-1)!.after(none);
  // Step 2: the options of a group are its parts; a part of a group can hold sub parts with their own head
  const words = (el: Element) => `${el.textContent} ${[el, ...el.querySelectorAll("[data-keys]")].map((x) => (x as HTMLElement).dataset.keys ?? "").join(" ")}`.toLowerCase();
  const parts = (el: Element) => [...el.children].filter((x) => !x.matches(".group__head, .sub__head, legend"));
  box.addEventListener("input", () => {
    const q = box.value.toLowerCase().split(/\s+/).filter((w) => /\p{L}/u.test(w)); // "rest 2 minutes": a bare number names no setting
    const hit = (text: string) => q.every((w) => text.includes(w));
    let all = 0;
    groups.forEach((g, i) => {
      const head = words(g.querySelector(".group__head")!);
      let n = 0;
      for (const part of parts(g)) {
        const own = hit(`${head} ${words(part)}`);
        if (part.matches(".sub") && !hit(`${head} ${words(part.querySelector(".sub__head, legend") ?? part)} ${(part as HTMLElement).dataset.keys ?? ""}`)) {
          let m = 0; // a sub part shows only its options that match
          for (const x of parts(part)) m += Number(!x.toggleAttribute("data-miss", !!q.length && !hit(`${head} ${words(x)}`)));
          part.toggleAttribute("data-miss", !!q.length && !m);
          n += m;
        } else {
          for (const x of part.querySelectorAll("[data-miss]")) x.removeAttribute("data-miss");
          part.toggleAttribute("data-miss", !!q.length && !own);
          n += Number(own && !(part as HTMLElement).hidden);
        }
      }
      g.toggleAttribute("data-miss", !!q.length && !n);
      links[i]!.dataset.n = q.length ? String(n) : "";
      all += n;
    });
    none.textContent = q.length && !all ? `No setting matches "${box.value.trim()}". Press Escape to see all.` : "";
  });
  box.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !box.value) return;
    e.stopPropagation();
    box.value = "";
    box.dispatchEvent(new Event("input"));
  });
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
