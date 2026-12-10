import { expect, test } from "vite-plus/test";
import { type Notification, prependUnique } from "./notifications";

const n = (id: string, message = id): Notification => ({ id, message, at: "2026-12-10T12:00:00Z" });

test("prependUnique puts the newest notification first", () => {
  expect(prependUnique([n("a")], n("b")).map((x) => x.id)).toEqual(["b", "a"]);
});

test("prependUnique ignores a notification it already has (a replay)", () => {
  const list = [n("b"), n("a")];
  expect(prependUnique(list, n("a", "replayed"))).toBe(list);
});
