import { mkdirSync, writeFileSync } from "node:fs";
import inertia from "@inertiajs/vite";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import laravel from "laravel-vite-plugin";
import { defineConfig, lazyPlugins } from "vite-plus";

// emptyOutDir wipes public/build, including the .gitkeep that keeps the Go
// embed compiling before the first build. Put it back after every build.
const keepGitkeep = {
  name: "keep-gitkeep",
  apply: "build" as const,
  closeBundle() {
    mkdirSync("public/build", { recursive: true });
    writeFileSync("public/build/.gitkeep", "");
  },
};

export default defineConfig({
  plugins: lazyPlugins(() => [
    // app.tsx imports resources/css/app.css, so the CSS is part of that entry.
    // laravel-vite-plugin refuses to start a dev server when CI is set, and
    // vitest loads this config as one. Unit tests don't need it.
    ...(process.env.VITEST
      ? []
      : [
          laravel({
            input: ["resources/js/app.tsx"],
            // ssr and ssrOutputDirectory are used only by --ssr apps.
            ssr: "resources/js/ssr.tsx",
            ssrOutputDirectory: "build/ssr",
            refresh: true,
          }),
        ]),
    inertia(),
    react(),
    tailwindcss(),
    keepGitkeep,
  ]),
  server: { host: "localhost" },
  // Used only by --ssr apps: the SSR bundle runs without node_modules, so it
  // inlines its imports.
  ssr: { noExternal: true },
  // views/app.html is a Go html/template: the HTML formatter would rewrite
  // its {{ }} actions.
  fmt: { ignorePatterns: ["views/app.html", "views/head_extras.html"] },
});
