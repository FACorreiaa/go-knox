import { createInertiaApp } from "@inertiajs/react";
import AppLayout from "./layouts/AppLayout";
import { title } from "./lib/title";

// The server-side rendering entry (--ssr), built by `vp build --ssr` into
// build/ssr/ssr.js. It mirrors app.tsx minus what only a browser needs: the
// React refresh preamble, the CSS (the browser loads it through app.tsx) and
// the progress bar. @inertiajs/vite wraps this call in createServer from
// @inertiajs/react/server in production builds, which listens on 13714.
createInertiaApp({
  pages: "./pages",
  layout: () => AppLayout,
  title,
});
