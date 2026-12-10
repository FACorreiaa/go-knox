import { Head, Link, router, usePage } from "@inertiajs/react";
import { useState } from "react";
import { Button } from "../components/ui/button";
import { Card } from "../components/ui/card";

export default function Welcome() {
  const { auth, appName } = usePage().props;
  const [open, setOpen] = useState(false);
  const [pinging, setPinging] = useState(false);

  // The handler queues a job and redirects back with flash.success.
  const ping = () =>
    router.post(
      "/welcome/ping",
      {},
      {
        preserveScroll: true,
        onStart: () => setPinging(true),
        onFinish: () => setPinging(false),
      },
    );

  return (
    <main className="mx-auto flex w-full max-w-2xl flex-1 flex-col justify-center gap-8 px-6 py-16">
      <Head title={appName} />
      <header className="space-y-2">
        <h1 className="text-4xl font-semibold tracking-tight">{appName}</h1>
        <p className="text-gray-600">
          Go, Echo, Inertia and React. Edit{" "}
          <code className="rounded bg-gray-100 px-1">resources/js/pages/Welcome.tsx</code> to start.
        </p>
      </header>
      <section className="flex items-center gap-4">
        <Button onClick={ping} disabled={pinging}>
          Ping the server
        </Button>
      </section>
      {!auth.user && (
        <section className="flex gap-4 text-sm">
          <Link href="/login" className="font-medium text-indigo-600 hover:text-indigo-500">
            Log in
          </Link>
          <Link href="/register" className="font-medium text-indigo-600 hover:text-indigo-500">
            Register
          </Link>
        </section>
      )}
      <Card>
        <button
          type="button"
          className="flex w-full items-center justify-between px-4 py-3 text-left text-sm font-medium"
          onClick={() => setOpen(!open)}
          aria-expanded={open}
        >
          What is wired up
          <span>{open ? "Hide" : "Show"}</span>
        </button>
        {open && (
          <div className="border-t border-gray-200 px-4 py-3 text-sm text-gray-600">
            <ul className="list-disc space-y-1 pl-5">
              <li>Sessions in Postgres, with flash messages</li>
              <li>CSRF via Fetch Metadata, with a token fallback</li>
              <li>River for background jobs</li>
              <li>Vite assets served from /build/</li>
            </ul>
          </div>
        )}
      </Card>
    </main>
  );
}
