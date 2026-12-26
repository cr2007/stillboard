// The settings sheet: one bar on top finds a setting by its words and jumps to a group, and marks the group in view.
import { $, $in } from "./dom";

const groups = [...document.querySelectorAll<HTMLElement>(".settings > .group")];

/** words gives the text and the keywords (data-keys) of `el` and of all in it, in lower case. */
const words = (el: Element) =>
  `${el.textContent} ${[el, ...el.querySelectorAll("[data-keys]")].map((x) => (x as HTMLElement).dataset.keys ?? "").join(" ")}`.toLowerCase();

/** parts gives the options of a group, or of a sub part: its children less the head and the result tag (settings.ts). */
const parts = (el: Element) => [...el.children].filter((x) => !x.matches(".group__head, .sub__head, legend, .tag"));

/**
 * startSections starts the bar. A search hides the options that do not match ({@link words}), and each jump link
 * counts the matches of its group. The link of the group at the top of the sheet gets aria-current.
 */
export function startSections() {
  const box = $in("#find"), none = $("#find-none"), links = [...document.querySelectorAll<HTMLAnchorElement>(".jump > a")];
  box.addEventListener("input", () => {
    // Step 1: the words; a bare number names no setting ("rest 2 minutes")
    const q = box.value.toLowerCase().split(/\s+/).filter((w) => /\p{L}/u.test(w));
    const hit = (text: string) => q.every((w) => text.includes(w));
    const miss = (el: Element, off: boolean) => el.toggleAttribute("data-miss", !!q.length && off);
    // Step 2: mark each option; a sub part that matches by its head shows whole, else only its options that match
    let all = 0;
    groups.forEach((g, i) => {
      const head = words(g.querySelector(".group__head")!);
      let n = 0;
      for (const part of parts(g)) {
        const shows = !g.hidden && !(part as HTMLElement).hidden; // a view not in this build hides its settings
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
      links[i]!.dataset.n = q.length ? String(n) : "";
      all += n;
    });
    // Step 3: say only when nothing matches; a count on each key press is noise for a screen reader
    none.textContent = q.length && !all ? `No setting matches "${box.value.trim()}". Press Escape to see all.` : "";
  });
  box.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !box.value) return;
    e.stopPropagation();
    box.value = "";
    box.dispatchEvent(new Event("input"));
  });
  // Step 4: a focused field scrolls to below the bar (app.css), also when a large text size wraps the bar
  const bar = $("#jump");
  new ResizeObserver(() => document.documentElement.style.setProperty("--bar-h", `${bar.offsetHeight}px`)).observe(bar);
  // Step 5: the link of the first group whose body is in view below the bar is the current one
  const seen = new Map<Element, boolean>();
  const spy = new IntersectionObserver(
    (es) => {
      for (const e of es) seen.set(e.target, e.isIntersecting);
      const k = groups.findIndex((g) => seen.get(g));
      links.forEach((a, i) => (i === k ? a.setAttribute("aria-current", "location") : a.removeAttribute("aria-current")));
    },
    { rootMargin: "-25% 0px -60% 0px" }, // a band near the top of the sheet
  );
  for (const g of groups) spy.observe(g);
}
