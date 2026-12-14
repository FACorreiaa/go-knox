/// <reference types="vite/client" />

// Registers the service worker in production builds only; the dev server
// never gets one.
export function registerServiceWorker(): void {
  if (!import.meta.env.PROD || !("serviceWorker" in navigator)) return;
  window.addEventListener("load", () => {
    navigator.serviceWorker
      .register("/sw.js")
      .catch((err: unknown) => console.warn("service worker registration failed", err));
  });
}
