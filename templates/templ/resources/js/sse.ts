// Glue between htmx-ext-sse and the server's replayable /broadcast stream.
//
// On a clean server close the browser reconnects by itself and sends
// Last-Event-ID. The extension only builds a NEW EventSource after a hard
// failure (readyState CLOSED, e.g. an HTTP error), and that one starts
// without the header, so we carry the last seen id in the URL instead.

/** Returns url with last_event_id set to id (replacing any), or url when id is null. */
export function withLastEventId(url: string, id: string | null): string {
  if (id === null) return url;
  const u = new URL(url, "http://sse.invalid");
  u.searchParams.set("last_event_id", id);
  return u.pathname + u.search + u.hash;
}

/** Tracks the last event id and makes reconnects resume from it. */
export function installSseShim(htmx: object): void {
  let last: string | null = null;
  document.addEventListener("htmx:sseMessage", (e) => {
    const id = (e as CustomEvent<MessageEvent>).detail?.lastEventId;
    if (id) last = id;
  });
  // htmx-ext-sse reads this hook off the htmx object; htmx.org does not type it.
  (htmx as { createEventSource?: (url: string) => EventSource }).createEventSource = (url) => {
    const es = new EventSource(withLastEventId(url, last));
    // The server lost our cursor (history pruned): start over from a fresh page.
    es.addEventListener("reset", () => location.reload());
    return es;
  };
}
