import type { ComponentProps } from "react";
import { cn } from "../../lib/utils";

export function Input({ className, ...props }: ComponentProps<"input">) {
  return (
    <input
      className={cn(
        "mt-1 block w-full rounded-md border border-gray-300 px-3 py-2 text-sm shadow-sm focus:border-indigo-600 focus:outline-none focus:ring-1 focus:ring-indigo-600",
        className,
      )}
      {...props}
    />
  );
}

/** The message under a field; nothing when message is empty. */
export function InputError({ field, message }: { field: string; message?: string }) {
  if (!message) return null;
  return (
    <p className="mt-1 text-sm text-red-600" data-error={field}>
      {message}
    </p>
  );
}
