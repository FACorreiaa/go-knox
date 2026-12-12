import { expect, test } from "vite-plus/test";
import type { Notification } from "../notifications";
import { notifications } from "./notifications";

// open stands in for openStream: it keeps the handlers so the test can send.
function fakeOpen() {
  const stream = { url: "", on: {} as Record<string, (data: string) => void>, closed: false };
  const open = (url: string, on: Record<string, (data: string) => void>) => {
    stream.url = url;
    stream.on = on;
    return () => {
      stream.closed = true;
    };
  };
  return { stream, open };
}

const el = (stream?: string) => ({ dataset: { stream } }) as unknown as HTMLElement;
const n = (id: string): Notification => ({ id, message: id, at: "2026-12-10T12:00:00Z" });

test("notifications lists each notification once, newest first", () => {
  const { stream, open } = fakeOpen();
  const list = Object.assign(notifications({ open }), { $el: el("/broadcast?channels=u") });
  list.init();
  expect(stream.url).toBe("/broadcast?channels=u");
  stream.on.notification(JSON.stringify(n("a")));
  stream.on.notification(JSON.stringify(n("b")));
  stream.on.notification(JSON.stringify(n("a"))); // a replay
  expect(list.items.map((x) => x.id)).toEqual(["b", "a"]);
  list.destroy();
  expect(stream.closed).toBe(true);
});

test("notifications skips a malformed payload", () => {
  const { stream, open } = fakeOpen();
  const list = Object.assign(notifications({ open }), { $el: el("/s") });
  list.init();
  stream.on.notification(JSON.stringify(n("a")));
  for (const data of ["{", "null", "{}", '{"id":1,"message":"m","at":"t"}']) {
    stream.on.notification(data);
  }
  expect(list.items.map((x) => x.id)).toEqual(["a"]);
});

test("notifications opens nothing without data-stream", () => {
  const { stream, open } = fakeOpen();
  const list = Object.assign(notifications({ open }), { $el: el() });
  list.init();
  expect(stream.url).toBe("");
});
