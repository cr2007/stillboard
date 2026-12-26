// Small helpers that every part of the window uses.

/** $ gives the first element that matches selector `s`. The page markup always has it. */
export const $ = <T extends HTMLElement = HTMLElement>(s: string) => document.querySelector<T>(s)!;
/** $in gives the input that matches selector `s`. */
export const $in = (s: string) => $<HTMLInputElement>(s);
/** msg gives the text of a thrown value. */
export const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
/** failed gives the text of a failed save: it starts with "Not saved:" once. */
export const failed = (e: unknown) => (/not saved/i.test(msg(e)) ? msg(e) : `Not saved: ${msg(e)}`);
const live = $("#live");
let said: string[] = [];
/** say gives `text` to a screen reader, also when it is the same text as before. Texts of one turn are read as one. */
export function say(text: string) {
  live.textContent = "";
  if (said.push(text) === 1) setTimeout(() => ((live.textContent = said.join(". ")), (said = [])), 30);
}
/** still reports whether the person asks for reduced motion. */
export const still = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
/** LOOP_WAIT_MS is how long the window waits for the loop to take a command: it reads one only between passes,
 * and a pass can hold a send of up to about 48 s and a slow connect. */
export const LOOP_WAIT_MS = 100_000;
