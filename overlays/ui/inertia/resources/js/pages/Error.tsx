import { Head, Link } from "@inertiajs/react";

/** The error page (web.ErrorHandler): {status, message}. */
export default function ErrorPage({ status, message }: { status: number; message: string }) {
  return (
    <main className="mx-auto flex w-full max-w-xl flex-1 flex-col items-center justify-center gap-3 px-6 py-24 text-center">
      <Head title={message} />
      <p className="text-6xl font-semibold text-indigo-600">{status}</p>
      <h1 className="text-xl font-medium">{message}</h1>
      <Link href="/" className="text-sm text-indigo-600 hover:underline">
        Back home
      </Link>
    </main>
  );
}
