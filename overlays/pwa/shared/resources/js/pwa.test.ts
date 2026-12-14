import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";

// A fresh module per test, so the stubbed import.meta.env.PROD takes effect.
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

test("does nothing without serviceWorker support", async () => {
  vi.stubEnv("PROD", true);
  vi.stubGlobal("navigator", {});
  const { registerServiceWorker } = await load();
  expect(() => registerServiceWorker()).not.toThrow();
  expect(listeners.size).toBe(0);
});
