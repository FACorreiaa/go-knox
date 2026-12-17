import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { openStream, withLastEventId } from "./sse";

test("withLastEventId leaves the url alone without an id", () => {
  expect(withLastEventId("/broadcast?channels=a", null)).toBe("/broadcast?channels=a");
});

test("withLastEventId appends the id", () => {
  expect(withLastEventId("/broadcast?channels=a", "7")).toBe(
    "/broadcast?channels=a&last_event_id=7",
  );
});

test("withLastEventId replaces an existing id", () => {
  expect(withLastEventId("/broadcast?channels=a&last_event_id=3", "9")).toBe(
    "/broadcast?channels=a&last_event_id=9",
  );
});

// FakeSource stands in for EventSource, which Node does not have.
class FakeSource {
  static all: FakeSource[] = [];
  readyState = 0;
  closed = false;
  private listeners = new Map<string, ((e: Event) => void)[]>();

  constructor(readonly url: string) {
    FakeSource.all.push(this);
  }

  addEventListener(name: string, fn: (e: Event) => void): void {
    this.listeners.set(name, [...(this.listeners.get(name) ?? []), fn]);
  }

  close(): void {
    this.readyState = 2;
    this.closed = true;
  }

  fire(name: string, e: Event): void {
    for (const fn of this.listeners.get(name) ?? []) fn(e);
  }

  send(name: string, data: string, id = ""): void {
    this.fire(name, new MessageEvent(name, { data, lastEventId: id }));
  }

  // A hard failure (e.g. an HTTP error): the browser gives up on this source.
  fail(): void {
    this.readyState = 2;
    this.fire("error", new Event("error"));
  }
}

const create = (url: string) => new FakeSource(url) as unknown as EventSource;

// probes records each status check; the stream answers with status.
let probes: string[] = [];
let status = 503;
const probe = async (url: string) => {
  probes.push(url);
  return status;
};
const opts = { create, probe };

beforeEach(() => {
  FakeSource.all = [];
  probes = [];
  status = 503;
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

test("openStream passes each named event's data to its handler", async () => {
  const got: string[] = [];
  openStream("/broadcast?channels=a", { notification: (d) => got.push(d) }, opts);
  FakeSource.all[0].send("notification", '{"id":"x"}', "5");
  expect(got).toEqual(['{"id":"x"}']);
});

test("openStream leaves a browser-managed reconnect alone", async () => {
  openStream("/broadcast?channels=a&last_event_id=3", { e: () => {} }, opts);
  const es = FakeSource.all[0];
  es.readyState = 0; // CONNECTING: the browser retries with Last-Event-ID itself
  es.fire("error", new Event("error"));
  await vi.runAllTimersAsync();
  expect(FakeSource.all).toHaveLength(1);
});

test("openStream resumes from the last seen id after a hard failure", async () => {
  openStream("/broadcast?channels=a&last_event_id=3", { e: () => {} }, opts);
  FakeSource.all[0].send("e", "one", "8");
  FakeSource.all[0].fail();
  expect(FakeSource.all).toHaveLength(1);
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakeSource.all).toHaveLength(2);
  expect(FakeSource.all[1].url).toBe("/broadcast?channels=a&last_event_id=8");
});

test("openStream keeps the page's cursor when nothing arrived before a failure", async () => {
  openStream("/broadcast?channels=a&last_event_id=3", { e: () => {} }, opts);
  FakeSource.all[0].fail();
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakeSource.all[1].url).toBe("/broadcast?channels=a&last_event_id=3");
});

test("openStream backs off between hard failures and resets once open", async () => {
  openStream("/s", { e: () => {} }, opts);
  FakeSource.all[0].fail();
  await vi.advanceTimersByTimeAsync(1000);
  FakeSource.all[1].fail();
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakeSource.all).toHaveLength(2);
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakeSource.all).toHaveLength(3);
  FakeSource.all[2].fire("open", new Event("open"));
  FakeSource.all[2].fail();
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakeSource.all).toHaveLength(4);
});

test("openStream's close stops the source and any pending reconnect", async () => {
  const close = openStream("/s", { e: () => {} }, opts);
  FakeSource.all[0].fail();
  close();
  await vi.runAllTimersAsync();
  expect(FakeSource.all).toHaveLength(1);
  expect(FakeSource.all[0].closed).toBe(true);
});

test("openStream stops for good when the stream answers 401 or 403", async () => {
  for (const code of [401, 403]) {
    FakeSource.all = [];
    status = code;
    openStream("/broadcast?channels=user.1&last_event_id=3", { e: () => {} }, opts);
    FakeSource.all[0].fail();
    await vi.runAllTimersAsync();
    expect(FakeSource.all).toHaveLength(1);
  }
  expect(probes).toEqual([
    "/broadcast?channels=user.1&last_event_id=3",
    "/broadcast?channels=user.1&last_event_id=3",
  ]);
});

test("openStream keeps retrying when the check itself fails", async () => {
  status = 0; // the probe could not reach the server
  openStream("/s", { e: () => {} }, opts);
  FakeSource.all[0].fail();
  await vi.advanceTimersByTimeAsync(1000);
  expect(FakeSource.all).toHaveLength(2);
});

test("openStream's close during the check prevents a reconnect", async () => {
  let answer: (n: number) => void = () => {};
  const slow = () => new Promise<number>((r) => (answer = r));
  const close = openStream("/s", { e: () => {} }, { create, probe: slow });
  FakeSource.all[0].fail();
  close();
  answer(503);
  await vi.runAllTimersAsync();
  expect(FakeSource.all).toHaveLength(1);
});
