// A resuming EventSource for the server's replayable /broadcast stream.
//
// On a clean server close (or a dropped connection) the browser reconnects by
// itself and sends Last-Event-ID, which the server prefers when it is newer
// than the URL's last_event_id. After a hard failure (readyState CLOSED, e.g.
// an HTTP error during a deploy) the browser gives up, and a new EventSource
// starts without the header, so we carry the last seen id in the URL instead.
//
// EventSource does not say why it failed. Before reopening, we request the
// stream once ourselves to read the status: a 401 or 403 means this tab is no
// longer allowed on the stream (it was logged out), so we stop instead of
// retrying forever. Anything else, a failed check included, retries.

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
  /** Returns the HTTP status a request for url gets, or 0 when the request fails. */
  probe?: (url: string) => Promise<number>;
}

/**
 * Requests url and returns its status, or 0 when the request fails. A 200 is a
 * live stream, so the request is aborted as soon as the headers arrive.
 */
export async function streamStatus(url: string): Promise<number> {
  const ac = new AbortController();
  try {
    const res = await fetch(url, {
      headers: { Accept: "text/event-stream" },
      credentials: "same-origin",
      signal: ac.signal,
    });
    return res.status;
  } catch {
    return 0;
  } finally {
    ac.abort();
  }
}

// gone reports whether status means the stream will refuse every retry.
const gone = (status: number) => status === 401 || status === 403;

/**
 * Opens url and passes each named event's data to its handler. It reopens
 * after a hard failure, from the last seen id, with backoff, unless the
 * stream now answers 401 or 403. Returns close.
 */
export function openStream(
  url: string,
  on: Record<string, (data: string) => void>,
  { create = (u) => new EventSource(u), probe = streamStatus }: StreamOptions = {},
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
      void probe(withLastEventId(url, last)).then((status) => {
        if (closed || gone(status)) return;
        timer = setTimeout(connect, delay);
        delay = Math.min(delay * 2, MAX_RETRY_MS);
      });
    });
  };

  connect();
  return () => {
    closed = true;
    clearTimeout(timer);
    es.close();
  };
}
