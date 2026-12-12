import { expect, test } from "vite-plus/test";
import { notifyOutcome } from "./notify";

test("notifyOutcome: only a 204 is a sent notification", () => {
  expect(notifyOutcome(204)).toBe("sent");
  // A 200 is not the endpoint's answer, e.g. a redirect followed to a page.
  for (const status of [200, 302, 403, 419, 422, 429, 500, undefined]) {
    expect(notifyOutcome(status)).toBe("failed");
  }
});

test("notifyOutcome: a 401 (the session expired) sends the user to log in", () => {
  expect(notifyOutcome(401)).toBe("login");
});
