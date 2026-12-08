import { defineConfig } from "vite";

export default defineConfig({
  server: {
    // mygo dev loads this address (devUrl in mygo.json).
    port: 5173,
    strictPort: true,
  },
});
