import "@vitejs/plugin-react/preamble";
import "../css/app.css";
import { createInertiaApp } from "@inertiajs/react";
import AppLayout from "./layouts/AppLayout";

// Pages are resources/js/pages/<Component>.tsx, where <Component> is the
// name a handler passes to web.Page (e.g. "Auth/Login"). @inertiajs/vite
// turns `pages` into a lazy import.meta.glob resolver.
createInertiaApp({
  pages: "./pages",
  layout: () => AppLayout,
  title: (title, page) => {
    const app = String(page.props.appName ?? "");
    return title && title !== app ? `${title} · ${app}` : app;
  },
  progress: { color: "#4f46e5" },
});
