import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";

export default defineConfig(({ mode }) => ({
  server: {
    // mygo dev loads this address (devUrl in mygo.json).
    port: 5173,
    strictPort: true,
    // The fake reads the board goldens in board/testdata.
    fs: mode === "fake" ? { allow: [".."] } : undefined,
  },
  // `bun run fake`: the page runs in a normal browser on a fake of the bindings. Never in a build.
  resolve: mode === "fake" ? { alias: { "mygo-runtime": fileURLToPath(new URL("src/fake.ts", import.meta.url)) } } : undefined,
}));
