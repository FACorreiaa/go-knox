import { Link, router, usePage } from "@inertiajs/react";
import { type ReactNode, useEffect, useState } from "react";
import { Button } from "../components/ui/button";
import type { Flash } from "../types";
import { cn } from "../lib/utils";

/** The layout every page gets (createInertiaApp's layout option): nav, flash, page. */
export default function AppLayout({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-h-full flex-col">
      <Nav />
      <FlashNotice />
      {children}
    </div>
  );
}

function Nav() {
  const { auth, appName } = usePage().props;
  return (
    <nav className="border-b border-gray-200 bg-white">
      <div className="mx-auto flex max-w-5xl items-center justify-between px-6 py-3 text-sm">
        <Link href="/" className="font-semibold text-gray-900">
          {appName}
        </Link>
        <div className="flex items-center gap-4">
          {auth.user ? (
            <>
              <span className="text-gray-600">{auth.user.name}</span>
              <Button variant="link" size="none" onClick={() => router.post("/logout")}>
                Log out
              </Button>
            </>
          ) : (
            <>
              <Link href="/login" className="font-medium text-gray-700 hover:text-indigo-600">
                Log in
              </Link>
              <Link
                href="/register"
                className="rounded-md bg-indigo-600 px-3 py-1.5 font-medium text-white shadow-sm hover:bg-indigo-500"
              >
                Register
              </Link>
            </>
          )}
        </div>
      </div>
    </nav>
  );
}

const kinds = ["error", "warning", "success", "status"] as const;

const flashClass: Record<string, string> = {
  error: "border-red-200 bg-red-50 text-red-800",
  warning: "border-amber-200 bg-amber-50 text-amber-800",
};

/** page.flash (success, status, ...) as a notice the user can dismiss. */
function FlashNotice() {
  const { flash } = usePage();
  const [hidden, setHidden] = useState(false);
  // Each visit brings a new flash object: show its message again.
  useEffect(() => setHidden(false), [flash]);

  const kind = kinds.find((k) => typeof flash?.[k] === "string" && flash[k] !== "");
  if (!kind || hidden) return null;
  return (
    <div
      role="status"
      data-flash={kind}
      className={cn(
        "mx-auto mt-6 flex w-full max-w-2xl items-start justify-between gap-4 rounded-lg border px-4 py-3 text-sm",
        flashClass[kind] ?? "border-emerald-200 bg-emerald-50 text-emerald-800",
      )}
    >
      <span>{(flash as Flash)[kind]}</span>
      <button
        type="button"
        aria-label="Dismiss"
        className="opacity-60 hover:opacity-100"
        onClick={() => setHidden(true)}
      >
        ×
      </button>
    </div>
  );
}
