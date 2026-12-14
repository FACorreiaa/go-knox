import "@vitejs/plugin-react/preamble";
import "../css/app.css";
import { createInertiaApp } from "@inertiajs/react";
import AppLayout from "./layouts/AppLayout";
import { title } from "./lib/title";
import { registerServiceWorker } from "./pwa";

// Pages are resources/js/pages/<Component>.tsx, where <Component> is the
// name a handler passes to web.Page (e.g. "Auth/Login"). @inertiajs/vite
// turns `pages` into a lazy import.meta.glob resolver.
createInertiaApp({
  pages: "./pages",
  layout: () => AppLayout,
  title,
  progress: { color: "#4f46e5" },
});

registerServiceWorker();
