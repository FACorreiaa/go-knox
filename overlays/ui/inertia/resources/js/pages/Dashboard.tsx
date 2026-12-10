import { Head, useHttp, usePage } from "@inertiajs/react";
import { useState } from "react";
import { Button } from "../components/ui/button";
import { useEventSource } from "../hooks/use-event-source";
import { type Notification, parseNotification, prependUnique } from "../lib/notifications";

/** props.stream is the user's private /broadcast stream, with its cursor. */
export default function Dashboard({ stream }: { stream?: string }) {
  const { auth } = usePage().props;
  const [items, setItems] = useState<Notification[]>([]);
  // POST /dashboard/notify answers 204, not a page, so it goes through
  // Inertia's HTTP client (which sends X-XSRF-TOKEN) rather than the router.
  const notify = useHttp({});
  const [failed, setFailed] = useState(false);
  const send = () => {
    setFailed(false);
    notify.post("/dashboard/notify").catch(() => setFailed(true));
  };

  useEventSource(stream ?? null, "notification", (data) => {
    // A malformed payload is skipped rather than breaking the list.
    const n = parseNotification(data);
    if (!n) return;
    // A reconnect may replay a notification already shown: prependUnique drops it.
    setItems((list) => prependUnique(list, n));
  });

  return (
    <main className="mx-auto flex w-full max-w-2xl flex-1 flex-col gap-4 px-6 py-16">
      <Head title="Dashboard" />
      <h1 className="text-3xl font-semibold tracking-tight">Dashboard</h1>
      {auth.user && (
        <p className="text-gray-600">
          Signed in as {auth.user.name} ({auth.user.email}).
        </p>
      )}
      <div>
        <Button size="sm" disabled={notify.processing} onClick={send}>
          Send test notification
        </Button>
      </div>
      {failed && (
        <p className="text-sm text-red-600">
          The notification could not be sent. Try again in a minute.
        </p>
      )}
      {stream && (
        <ul id="notifications" className="flex flex-col gap-2">
          {items.map((n) => (
            <li
              key={n.id}
              className="rounded-lg border border-indigo-200 bg-indigo-50 px-4 py-3 text-sm text-indigo-900"
            >
              <span className="font-medium">{n.message}</span>
              <span className="ml-2 text-indigo-600">{new Date(n.at).toLocaleTimeString()}</span>
            </li>
          ))}
        </ul>
      )}
    </main>
  );
}
