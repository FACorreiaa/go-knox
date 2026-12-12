import type { ComponentProps } from "react";
import { cn } from "../../lib/utils";

const variants = {
  default:
    "bg-indigo-600 text-white shadow-sm hover:bg-indigo-500 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600",
  link: "text-indigo-600 hover:text-indigo-500",
  ghost: "text-gray-600 hover:text-gray-900",
};

const sizes = {
  default: "px-4 py-2",
  sm: "px-3 py-1.5",
  none: "",
};

export interface ButtonProps extends ComponentProps<"button"> {
  variant?: keyof typeof variants;
  size?: keyof typeof sizes;
}

/** A button in the app's style. type defaults to "button". */
export function Button({
  variant = "default",
  size = "default",
  className,
  type = "button",
  ...props
}: ButtonProps) {
  return (
    <button
      type={type}
      className={cn(
        "inline-flex items-center justify-center rounded-md text-sm font-medium disabled:pointer-events-none disabled:opacity-50",
        variants[variant],
        sizes[size],
        className,
      )}
      {...props}
    />
  );
}
