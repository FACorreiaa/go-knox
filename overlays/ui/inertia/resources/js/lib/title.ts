import type { Page } from "@inertiajs/core";

// The document title: "<page title> · <app name>", or the app name alone.
// app.tsx passes it to createInertiaApp; --ssr's ssr.tsx reuses it.
export function title(title: string, page: Page): string {
  const app = String(page.props.appName ?? "");
  return title && title !== app ? `${title} · ${app}` : app;
}
