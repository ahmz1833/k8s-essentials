import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { fileURLToPath } from "node:url"
import { defineConfig } from "vitest/config"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  // Monaco is large, but it is loaded from this computer and only when an editor opens.
  build: { chunkSizeWarningLimit: 4000, emptyOutDir: true },
  test: { environment: "jsdom" },
})
