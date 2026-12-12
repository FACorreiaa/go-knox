/** The JSON payload of a "notification" broadcast. */
export interface Notification {
  id: string;
  message: string;
  at: string;
}

/** Returns list with n first, or list itself when it already has n's id (a replay). */
export function prependUnique(list: Notification[], n: Notification): Notification[] {
  return list.some((x) => x.id === n.id) ? list : [n, ...list];
}

/**
 * Parses a "notification" broadcast payload, or returns null when it is not
 * valid JSON or lacks a string id, message or at, so the caller skips it.
 */
export function parseNotification(data: string): Notification | null {
  let v: unknown;
  try {
    v = JSON.parse(data);
  } catch {
    return null;
  }
  if (typeof v !== "object" || v === null) return null;
  const n = v as Record<string, unknown>;
  return typeof n.id === "string" && typeof n.message === "string" && typeof n.at === "string"
    ? { id: n.id, message: n.message, at: n.at }
    : null;
}
