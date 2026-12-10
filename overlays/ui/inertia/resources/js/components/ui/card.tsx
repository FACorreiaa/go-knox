import type { ComponentProps } from "react";
import { cn } from "../../lib/utils";

/** A white bordered panel, as forms and the welcome toggle use. */
export function Card({ className, ...props }: ComponentProps<"div">) {
  return <div className={cn("rounded-lg border border-gray-200 bg-white", className)} {...props} />;
}
