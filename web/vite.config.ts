import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// The build is copied into internal/webui/dist by `make build`, which the
// binary embeds and serves from the same origin as the API
// (docs/adrs/005-web-ui-in-the-binary.md).
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    sourcemap: false,
    // One bundle, served from the binary on the same machine: most of it
    // is the contract's descriptors, and splitting it saves nothing there.
    chunkSizeWarningLimit: 800,
  },
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.ts", "src/**/*.test.tsx"],
  },
});
