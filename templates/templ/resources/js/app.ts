import "../css/app.css";
import htmx from "htmx.org";
import "htmx-ext-sse";
import Alpine from "alpinejs";
import { installSseShim } from "./sse";

declare global {
  interface Window {
    Alpine: typeof Alpine;
  }
}

installSseShim(htmx);

window.Alpine = Alpine;
Alpine.start();
