import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";

// Each test imports pwa.ts anew. resetModules drops the cached module, so
// every import evaluates the file again.
async function load() {
  vi.resetModules();
  return import("./pwa");
}

let register: ReturnType<typeof vi.fn>;
let listeners: Map<string, () => void>;

beforeEach(() => {
  register = vi.fn(() => Promise.resolve({}));
  listeners = new Map();
  vi.stubGlobal("window", {
    addEventListener: (type: string, fn: () => void) => listeners.set(type, fn),
  });
  vi.stubGlobal("navigator", { serviceWorker: { register } });
});

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

test("registers nothing outside production", async () => {
  vi.stubEnv("PROD", false);
  const { registerServiceWorker } = await load();
  registerServiceWorker();
  listeners.get("load")?.();
  expect(listeners.size).toBe(0);
  expect(register).not.toHaveBeenCalled();
});

test("registers /sw.js once, on load, in production", async () => {
  vi.stubEnv("PROD", true);
  const { registerServiceWorker } = await load();
  registerServiceWorker();
  expect(register).not.toHaveBeenCalled();
  listeners.get("load")?.();
  expect(register).toHaveBeenCalledTimes(1);
  expect(register).toHaveBeenCalledWith("/sw.js");
});

test("a rejected registration is logged, not left unhandled", async () => {
  vi.stubEnv("PROD", true);
  const err = new Error("boom");
  register.mockImplementation(() => Promise.reject(err));
  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
  const unhandled = vi.fn();
  process.on("unhandledRejection", unhandled);
  try {
    const { registerServiceWorker } = await load();
    registerServiceWorker();
    listeners.get("load")?.();
    await new Promise((resolve) => setTimeout(resolve, 10));
    expect(warn).toHaveBeenCalledWith("service worker registration failed", err);
    expect(unhandled).not.toHaveBeenCalled();
  } finally {
    process.off("unhandledRejection", unhandled);
    warn.mockRestore();
  }
});

test("does nothing without serviceWorker support", async () => {
  vi.stubEnv("PROD", true);
  vi.stubGlobal("navigator", {});
  const { registerServiceWorker } = await load();
  expect(() => registerServiceWorker()).not.toThrow();
  expect(listeners.size).toBe(0);
});
