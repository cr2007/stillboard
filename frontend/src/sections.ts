// The settings sheet: a find bar over five panes, and a tab shows one pane. A search shows the matches of all panes.
import { $, $in } from "./dom";

const groups = [...document.querySelectorAll<HTMLElement>(".settings > .group")];
const tabs = [...document.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
const sheet = $(".settings");
/** paneOf gives the pane of tab `t`. */
const paneOf = (t: Element) => document.getElementById(t.getAttribute("aria-controls")!)!;
/** tabOf gives the tab of pane `g`. */
const tabOf = (g: Element) => document.getElementById(g.getAttribute("aria-labelledby")!)!;

/** words gives the text and the keywords (data-keys) of `el` and of all in it, in lower case. */
const words = (el: Element) =>
  `${el.textContent} ${[el, ...el.querySelectorAll("[data-keys]")].map((x) => (x as HTMLElement).dataset.keys ?? "").join(" ")}`.toLowerCase();

/** parts gives the options of a group, or of a sub part: its children less the head and the result tag (settings.ts). */
const parts = (el: Element) => [...el.children].filter((x) => !x.matches(".group__head, .sub__head, legend, .tag"));

/**
 * select shows the pane of tab `t` and hides the others (APG tabs), and keeps the pane in the URL hash, so a reload
 * opens it again. While a search runs, the panes stay as the search shows them.
 */
export function select(t: HTMLButtonElement) {
  for (const x of tabs) {
    const on = x === t;
    x.setAttribute("aria-selected", String(on));
    x.tabIndex = on ? 0 : -1;
    if (!sheet.hasAttribute("data-find")) paneOf(x).hidden = !on;
  }
  history.replaceState(null, "", `#${t.id.slice(2)}`);
}

/**
 * markTabs marks the tab of each pane that holds an error: a failed save or a refused value. The error text is the
 * description of the tab, so an error in a hidden pane still shows and is read.
 */
function markTabs() {
  for (const t of tabs) {
    const g = paneOf(t), e = g.querySelector<HTMLElement>('.tag[data-tone="error"][data-on], .ticker-err:not(:empty)');
    const text = e?.matches(".tag") ? g.querySelector<HTMLElement>(".saved") : e;
    t.toggleAttribute("data-error", !!e);
    if (text?.id) t.setAttribute("aria-describedby", text.id);
    else t.removeAttribute("aria-describedby");
  }
}

/** keepTab selects the first tab that shows when the selected tab hides: a view that this build does not have. */
export function keepTab() {
  if (tabs.find((t) => t.getAttribute("aria-selected") === "true")?.hidden) select(tabs.find((t) => !t.hidden)!);
}

/**
 * startSections starts the tabs and the find bar. A search hides the tabs and shows each pane with a match, with only
 * its options that match ({@link words}). An empty box shows the selected pane again.
 */
export function startSections() {
  // Step 1: a press selects a tab; the arrow keys (they wrap), Home and End move and select at once
  const box = $in("#find"), none = $("#find-none");
  for (const t of tabs) t.addEventListener("click", () => select(t));
  $(".tabs").addEventListener("keydown", (e) => {
    const on = tabs.filter((t) => !t.hidden), i = on.indexOf(e.target as HTMLButtonElement);
    const to = ({ ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: on.length - 1 } as Record<string, number>)[e.key];
    if (i < 0 || to === undefined) return;
    e.preventDefault();
    const t = on[(to + on.length) % on.length]!;
    select(t);
    t.focus();
  });
  // Step 2: the pane that the hash names, else the first; a tab shows the errors of its pane. The tab attributes are
  // not in the filter, so a mark cannot call the observer again.
  select(tabs.find((t) => t.id === `t-${location.hash.slice(1)}`) ?? tabs[0]!);
  new MutationObserver(markTabs).observe(sheet, { subtree: true, childList: true, attributes: true, attributeFilter: ["data-on", "data-tone"] });
  box.addEventListener("input", () => {
    // Step 3: the words; a bare number names no setting ("rest 2 minutes")
    const q = box.value.toLowerCase().split(/\s+/).filter((w) => /\p{L}/u.test(w));
    const hit = (text: string) => q.every((w) => text.includes(w));
    const miss = (el: Element, off: boolean) => el.toggleAttribute("data-miss", !!q.length && off);
    sheet.toggleAttribute("data-find", !!q.length);
    // Step 4: mark each option; a sub part that matches by its head shows whole, else only its options that match
    let all = 0;
    for (const g of groups) {
      const head = words(g.querySelector(".group__head")!), absent = tabOf(g).hidden; // a view not in this build
      let n = 0;
      for (const part of parts(g)) {
        const shows = !absent && !(part as HTMLElement).hidden;
        const byOption = part.matches(".sub") && !hit(`${head} ${words(part.querySelector(".sub__head, legend") ?? part)} ${(part as HTMLElement).dataset.keys ?? ""}`);
        if (byOption) {
          let found = 0;
          for (const x of parts(part)) {
            const match = hit(`${head} ${words(x)}`);
            miss(x, !match);
            found += Number(match);
          }
          miss(part, !found);
          n += shows ? found : 0;
        } else {
          for (const x of part.querySelectorAll("[data-miss]")) x.removeAttribute("data-miss");
          const match = hit(`${head} ${words(part)}`);
          miss(part, !match);
          n += Number(match && shows);
        }
      }
      miss(g, !n);
      all += n;
    }
    // Step 5: a search shows each pane with a match; an empty box gives the tabs and the selected pane again
    if (q.length) for (const g of groups) g.hidden = false;
    else select(tabs.find((t) => t.getAttribute("aria-selected") === "true")!);
    // Step 6: say only when nothing matches; a count on each key press is noise for a screen reader
    none.textContent = q.length && !all ? `No setting matches "${box.value.trim()}". Press Escape to see all.` : "";
  });
  // Step 7: in a search, the pane where the person acts becomes the selected one, so Escape keeps it in view
  sheet.addEventListener("focusin", (e) => {
    const g = (e.target as Element).closest(".group");
    if (g && sheet.hasAttribute("data-find")) select(tabOf(g) as HTMLButtonElement);
  });
  box.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !box.value) return;
    e.stopPropagation();
    box.value = "";
    box.dispatchEvent(new Event("input"));
  });
}
