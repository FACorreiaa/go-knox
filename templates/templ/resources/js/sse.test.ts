import { expect, test } from "vite-plus/test";
import { withLastEventId } from "./sse";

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
