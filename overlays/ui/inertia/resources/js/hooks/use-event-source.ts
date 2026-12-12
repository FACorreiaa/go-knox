import { useEffect, useRef } from "react";
import { openStream } from "../sse";

/**
 * Subscribes to url (a /broadcast stream) while the component is mounted and
 * passes each `event` message's data to onMessage. A null url opens nothing.
 * The stream closes on unmount and reopens when url or event changes; a new
 * onMessage alone does not reopen it.
 *
 * It reopens a stream the browser gave up on (an HTTP error) from the last
 * seen id (openStream in resources/js/sse.ts, which the Templ UI shares). On
 * `event: reset` (the server can no longer replay from the cursor) it
 * reloads the page, which starts from a fresh cursor.
 */
export function useEventSource(
  url: string | null,
  event: string,
  onMessage: (data: string) => void,
): void {
  const handler = useRef(onMessage);
  useEffect(() => {
    handler.current = onMessage;
  });

  useEffect(() => {
    if (!url) return;
    return openStream(url, {
      [event]: (data) => handler.current(data),
      reset: () => location.reload(),
    });
  }, [url, event]);
}
