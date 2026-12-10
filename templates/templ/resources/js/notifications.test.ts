import { expect, test } from "vite-plus/test";
import { type Notification, parseNotification, prependUnique } from "./notifications";

const n = (id: string, message = id): Notification => ({ id, message, at: "2026-12-10T12:00:00Z" });

test("prependUnique puts the newest notification first", () => {
  expect(prependUnique([n("a")], n("b")).map((x) => x.id)).toEqual(["b", "a"]);
});

test("prependUnique ignores a notification it already has (a replay)", () => {
  const list = [n("b"), n("a")];
  expect(prependUnique(list, n("a", "replayed"))).toBe(list);
});

test("parseNotification reads a notification payload", () => {
  expect(parseNotification(JSON.stringify(n("a", "hello")))).toEqual(n("a", "hello"));
});

test("parseNotification returns null for a malformed payload", () => {
  for (const data of ["", "{", "null", "42", '"x"', "{}", '{"id":1,"message":"m","at":"t"}']) {
    expect(parseNotification(data)).toBeNull();
  }
});
