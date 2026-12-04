import { mkdirSync, writeFileSync } from "node:fs";
import tailwindcss from "@tailwindcss/vite";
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
    laravel({
      input: ["resources/css/app.css", "resources/js/app.ts"],
      refresh: ["views/**/*.templ"],
    }),
    tailwindcss(),
    keepGitkeep,
  ]),
  server: { host: "localhost" },
});
