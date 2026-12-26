// Development only: worst-case data for `bun run fake`, picked with ?data= (see fake.ts).
// Every value is real for stillboard: a Go limit, a BLE limit or a real error shape. Names and addresses are invented.
import type { Config, Status } from "./mygo";

export type Scene = {
  label: string;
  status: Partial<Status>;
  frame: [number, number] | null; // the sent frame size; null is an empty Frame (before the first send)
  frameAgeH?: number; // the age of the sent frame
  preview?: [number, number]; // the size Preview paints at
  config?: Config;
  path?: string;
  address?: string;
  fail?: { save?: string; login?: string; volume?: string; send?: string };
  slowMs?: number; // SaveConfig, Quit, SetOpenAtLogin and SetStockKey answer after this time
  configError?: string; // what ConfigError gives
  hang?: boolean; // the loop never takes Send now, Full refresh or Test chirp
  built?: string[]; // what BuiltViews gives; all views when not set
  keySet?: boolean; // a stock key is set
};

const H = 3_600_000;
const longPath =
  "/home/aleksandra.wisniewska-kowalczyk/Dokumenty robocze/Projekty klienta 2026/Синхронизация настроек/設定ファイル/stillboard/config.json";

export const scenes: Record<string, Scene> = {
  demo: { label: "Demo", status: {}, frame: [800, 480] },

  // One dataset, many failures.
  worst: {
    label: "Worst case",
    status: {
      Link: "failed",
      Error: "The display link failed. stillboard tries again by itself.",
      // a real reply dump from go-opendisplay upload.go:102, after scrub
      Detail:
        "waiting for refresh: unexpected reply 00 72 ff 01 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00",
      Name: "OD-Kitchen-Hallway-Display-02", // 29 bytes: the longest name in a legacy BLE advert
      Mode: "held",
      BatteryMV: 3310,
      BatteryPct: 4,
      BatteryAt: Date.now() - 7 * H,
      View: "mashup",
    },
    frame: [1600, 1200],
    frameAgeH: 26,
    preview: [1600, 1200],
    config: {
      // every view on, in a new order, with the longest values that config.Parse takes; agents off
      views: [
        { name: "stocks", on: true, tickers: ["RELIANCE.BSE", "TATAMOTORS.BSE", "005930.KS", "BRK-B", "SHOP.TRT", "IDFCFIRSTBANKLTD.BSE"], fetch_at: "23:59" },
        { name: "mashup", on: true, show: ["stocks", "repos", "contributions", "agents"] },
        { name: "repos", on: true, private: true, active_days: 365 },
        { name: "contributions", on: true },
        { name: "agents", on: false },
      ],
      version: 1,
      alerts: { chirp: true, gap_min: 10, volume: 50 },
      display: { mode: "held", refresh_gap_s: 3600, full_after: 100, full_share: 1, tick_min: 5, sleep_gate: true },
      board: { mask_secrets: false },
      app: { theme: "dark" },
    },
    path: longPath,
    address: "9F8E7D6C-5B4A-4C3D-8E2F-1A0B9C8D7E6F", // macOS names a device by a UUID
    fail: {
      login: "open /home/aleksandra.wisniewska-kowalczyk/.config/autostart/stillboard.desktop: permission denied",
      volume: "too many actions wait; try again later",
    },
    hang: true,
    keySet: true,
  },

  // six tickers, the most config.Parse takes: the list editor is full
  tickers: {
    label: "Six tickers",
    status: { View: "stocks" },
    frame: [800, 480],
    config: {
      views: [
        { name: "stocks", on: true, tickers: ["AAPL", "MSFT", "RELIANCE.BSE", "BRK-B", "005930.KS", "NESN.SWX"], fetch_at: "06:00" },
        { name: "agents", on: true },
        { name: "repos", on: true },
        { name: "contributions", on: true },
        { name: "mashup", on: false, show: ["agents", "contributions", "repos", "stocks"] },
      ],
      version: 1,
      alerts: { chirp: true, gap_min: 5, volume: 10 },
      display: { mode: "per_update", refresh_gap_s: 0, full_after: 20, full_share: 0.25, tick_min: 5, sleep_gate: true },
      board: { mask_secrets: true },
      app: { theme: "system" },
    },
  },
  slow: {
    label: "Slow save",
    status: {},
    frame: [800, 480],
    slowMs: 1500,
    configError: "display.refresh_gap_s must be 0 to 3600",
  },

  empty: {
    label: "Empty",
    status: { Link: "idle", Name: "", Error: "", BatteryMV: 0, BatteryPct: -1, BatteryAt: 0, Mode: "per_update" },
    frame: null,
  },

  small: {
    label: "296 x 128",
    status: { Link: "connecting", Busy: "full", Name: "東京オフィス表示板", BatteryMV: 2950, BatteryPct: -1, BatteryAt: Date.now() - 2 * H },
    frame: [296, 128],
    preview: [296, 128],
    config: {
      views: [{ name: "agents", on: true }],
      version: 1,
      alerts: { chirp: false, gap_min: 1, volume: 1 },
      display: { mode: "per_update", refresh_gap_s: 0, full_after: 0, full_share: 0, tick_min: 5, sleep_gate: true },
      board: { mask_secrets: true },
      app: { theme: "light" },
    },
    fail: { send: "too many actions wait; try again later" },
    built: ["agents", "mashup"], // the data views are not in this build
  },

  mid: {
    label: "400 x 300",
    status: { Link: "not_found", Busy: "chirp", Name: "Jo", Error: "The display does not answer.", Detail: "ble: display not found", BatteryMV: 3010, BatteryPct: 1, BatteryAt: Date.now() - 30 * 60_000 },
    frame: [400, 300],
    preview: [400, 300],
    path: longPath,
    fail: {
      save: `open ${longPath.replace("config.json", "config-2718281828.tmp")}: read-only file system`,
    },
  },

  // rotation 90 or 270: the preview is the painted canvas, taller than wide
  strip: { label: "Strip 128 x 296", status: {}, frame: [128, 296] },
  midTall: { label: "300 x 400", status: {}, frame: [300, 400] },
  bigTall: { label: "1200 x 1600", status: {}, frame: [1200, 1600] },

  tall: {
    label: "Tall 480 x 800",
    // an advert with no name: the link keeps Name ""
    status: { Link: "connected", Busy: "volume", Name: "", BatteryMV: 4180, BatteryPct: 100, BatteryAt: Date.now() - 5 * 60_000 },
    frame: [480, 800],
    preview: [480, 800],
  },
};
