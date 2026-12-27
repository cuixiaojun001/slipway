import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development the API runs elsewhere (the k3d ingress); production serves the
// built files and the API from the same origin.
const api = process.env.VITE_API_URL ?? "http://localhost:8080";

export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: false },
  server: {
    port: 5173,
    proxy: {
      "^/(projects|deployments|auth|github|users|tokens|healthz)(?:/|[?]|$)": { target: api, changeOrigin: true },
    },
  },
});
