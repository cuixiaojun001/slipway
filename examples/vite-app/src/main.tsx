import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <main style={{ fontFamily: "system-ui", padding: 48 }}>
      <h1>It works.</h1>
      <p>This Vite app was deployed with Slipway.</p>
    </main>
  </StrictMode>,
);
