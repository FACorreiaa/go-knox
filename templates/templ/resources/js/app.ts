import "../css/app.css";
import "htmx.org";
import Alpine from "alpinejs";
import { notifications } from "./alpine/notifications";
import { registerServiceWorker } from "./pwa";

declare global {
  interface Window {
    Alpine: typeof Alpine;
  }
}

Alpine.data("notifications", notifications);

window.Alpine = Alpine;
Alpine.start();

registerServiceWorker();
