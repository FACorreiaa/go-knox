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
