// A resuming EventSource for the server's replayable /broadcast stream.
//
// On a clean server close (or a dropped connection) the browser reconnects by
// itself and sends Last-Event-ID, which the server prefers when it is newer
// than the URL's last_event_id. After a hard failure (readyState CLOSED, e.g.
// an HTTP error during a deploy) the browser gives up, and a new EventSource
// starts without the header, so we carry the last seen id in the URL instead.

/** Returns url with last_event_id set to id (replacing any), or url when id is null. */
export function withLastEventId(url: string, id: string | null): string {
  if (id === null) return url;
  const u = new URL(url, "http://sse.invalid");
  u.searchParams.set("last_event_id", id);
  return u.pathname + u.search + u.hash;
}

const CLOSED = 2; // EventSource.CLOSED
const MIN_RETRY_MS = 1000;
const MAX_RETRY_MS = 30_000;

export interface StreamOptions {
  create?: (url: string) => EventSource;
}

/**
 * Opens url and passes each named event's data to its handler. It reopens
 * after a hard failure, from the last seen id, with backoff. Returns close.
 */
export function openStream(
  url: string,
  on: Record<string, (data: string) => void>,
  { create = (u) => new EventSource(u) }: StreamOptions = {},
): () => void {
  let last: string | null = null;
  let es: EventSource;
  let delay = MIN_RETRY_MS;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let closed = false;

  const connect = () => {
    es = create(withLastEventId(url, last));
    for (const [name, fn] of Object.entries(on)) {
      es.addEventListener(name, (e) => {
        const m = e as MessageEvent<string>;
        if (m.lastEventId) last = m.lastEventId;
        fn(m.data);
      });
    }
    es.addEventListener("open", () => {
      delay = MIN_RETRY_MS;
    });
    es.addEventListener("error", () => {
      if (closed || es.readyState !== CLOSED) return;
      timer = setTimeout(connect, delay);
      delay = Math.min(delay * 2, MAX_RETRY_MS);
    });
  };

  connect();
  return () => {
    closed = true;
    clearTimeout(timer);
    es.close();
  };
}
