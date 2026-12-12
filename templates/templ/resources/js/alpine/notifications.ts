import { type Notification, parseNotification, prependUnique } from "../notifications";
import { openStream } from "../sse";

/**
 * The Templ dashboard's live list (x-data="notifications"), the Alpine glue
 * around the shared ../notifications and ../sse modules. It subscribes to
 * the stream URL in the element's data-stream attribute. open is for tests.
 */
export function notifications({ open = openStream }: { open?: typeof openStream } = {}) {
  let close: (() => void) | undefined;
  return {
    items: [] as Notification[],
    init(this: { $el: HTMLElement; items: Notification[] }) {
      const url = this.$el.dataset.stream;
      if (!url) return;
      close = open(url, {
        notification: (data) => {
          // A malformed payload is skipped rather than breaking the list.
          const n = parseNotification(data);
          // A reconnect may replay a notification already shown: prependUnique drops it.
          if (n) this.items = prependUnique(this.items, n);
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
