// The preview canvas: a 1-bit frame drawn in e-paper colours, with the refresh of the real panel.
type Bits = { w: number; h: number; on: Uint8Array };

const reduce = matchMedia("(prefers-reduced-motion: reduce)");
// A 4 x 4 ordered (Bayer) dither: the rank of each pixel in a half-tone.
const BAYER = [0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5];
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** rgb reads the CSS colour token `name` as RGB through a canvas, so the colours stay in :root. */
function rgb(name: string): number[] {
  const c = document.createElement("canvas").getContext("2d")!;
  c.fillStyle = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  c.fillRect(0, 0, 1, 1);
  return [...c.getImageData(0, 0, 1, 1).data.slice(0, 3)];
}

/** Panel draws 1-bit frames on the preview canvas in e-paper colours and replays the panel refresh. */
export class Panel {
  private ctx: CanvasRenderingContext2D;
  private paper = rgb("--epaper-paper");
  private ink = rgb("--epaper-ink");
  private grain = new Int8Array(0);
  private shown?: Bits;
  private run = 0; // a new show stops the replay of the one before

  constructor(private canvas: HTMLCanvasElement) {
    this.ctx = canvas.getContext("2d")!;
  }

  /** show draws the frame at `src`. A `refresh` of "full" or "partial" replays the panel effect. */
  async show(src: string, refresh: string) {
    const run = ++this.run;
    const next = await bits(src);
    if (run !== this.run) return;
    const old = this.shown;
    this.shown = next;
    if (!old || reduce.matches || old.w !== next.w || old.h !== next.h || (refresh !== "full" && refresh !== "partial")) {
      this.paint(next);
      return;
    }
    // Each step is one panel phase. A newer show ends this one. A full refresh lays a half-tone of ink on the old
    // frame, changes the frame under it, then lifts it through a quarter-tone, slower than a partial. The real panel
    // flashes black and white here; a screen copy of that flash can trigger a seizure (WCAG 2.3.1).
    const steps: [() => void, number][] =
      refresh === "full"
        ? [[() => this.paint(old, null, 0, 8), 240], [() => this.paint(next, null, 0, 8), 240], [() => this.paint(next, null, 0, 4), 240]]
        : [[() => this.paint(next, old, 0.45), 260], [() => this.paint(next, old, 0.18), 260]];
    for (const [step, ms] of steps) {
      step();
      await wait(ms);
      if (run !== this.run) return;
    }
    this.paint(next);
  }

  /** size sets the canvas to the size of `b` and makes the paper grain for that size. */
  private size(b: Bits) {
    if (this.canvas.width !== b.w || this.canvas.height !== b.h) {
      this.canvas.width = b.w;
      this.canvas.height = b.h;
    }
    if (this.grain.length !== b.w * b.h) {
      // Fixed paper grain: a small change of light per pixel, the same on every draw.
      this.grain = new Int8Array(b.w * b.h);
      for (let i = 0, s = 7; i < this.grain.length; i++) {
        s = (Math.imul(s, 1103515245) + 12345) >>> 0;
        this.grain[i] = ((s >>> 16) % 7) - 3;
      }
    }
  }

  /**
   * paint draws `b`. `ghost` leaves the ink of another frame at the level `mix`.
   * With `veil` above 0, a pixel whose Bayer rank is under `veil` shows ink: a half-tone of the panel clearing.
   */
  private paint(b: Bits, ghost: Bits | null = null, mix = 0, veil = 0) {
    this.size(b);
    const img = this.ctx.createImageData(b.w, b.h), d = img.data;
    for (let i = 0; i < b.on.length; i++) {
      const on = b.on[i] === 1 || BAYER[((i / b.w) & 3) * 4 + (i % b.w & 3)]! < veil;
      const c = on ? this.ink : this.paper;
      const m = ghost && !on && ghost.on[i] ? mix : 0;
      const g = on ? 0 : this.grain[i]!;
      for (let k = 0; k < 3; k++) d[i * 4 + k] = c[k]! + (this.ink[k]! - c[k]!) * m + g;
      d[i * 4 + 3] = 255;
    }
    this.ctx.putImageData(img, 0, 0);
  }
}

/** bits decodes a 1-bit PNG to one byte per pixel: 1 is ink. */
async function bits(src: string): Promise<Bits> {
  const im = new Image();
  im.src = src;
  await im.decode();
  const w = im.naturalWidth, h = im.naturalHeight;
  const c = document.createElement("canvas");
  c.width = w;
  c.height = h;
  const x = c.getContext("2d", { willReadFrequently: true })!;
  x.drawImage(im, 0, 0);
  const d = x.getImageData(0, 0, w, h).data, on = new Uint8Array(w * h);
  for (let i = 0; i < on.length; i++) on[i] = d[i * 4]! < 128 ? 1 : 0;
  return { w, h, on };
}
