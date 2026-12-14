// Small helpers that every part of the window uses.

/** $ gives the first element that matches selector `s`. The page markup always has it. */
export const $ = <T extends HTMLElement = HTMLElement>(s: string) => document.querySelector<T>(s)!;
/** $in gives the input that matches selector `s`. */
export const $in = (s: string) => $<HTMLInputElement>(s);
/** msg gives the text of a thrown value. */
export const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
/** failed gives the text of a failed save: it starts with "Not saved:" once. */
export const failed = (e: unknown) => (/not saved/i.test(msg(e)) ? msg(e) : `Not saved: ${msg(e)}`);
