import { openStream } from "./sse";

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
 * The dashboard's live list (x-data="notifications"). It subscribes to the
 * stream URL in the element's data-stream attribute.
 */
export function notifications() {
  let close: (() => void) | undefined;
  return {
    items: [] as Notification[],
    init(this: { $el: HTMLElement; items: Notification[] }) {
      const url = this.$el.dataset.stream;
      if (!url) return;
      close = openStream(url, {
        notification: (data) => {
          this.items = prependUnique(this.items, JSON.parse(data) as Notification);
        },
        // The server lost our cursor (history pruned): start over from a fresh page.
        reset: () => location.reload(),
      });
    },
    destroy() {
      close?.();
    },
    time(n: Notification): string {
      return new Date(n.at).toLocaleTimeString();
    },
  };
}
