import "../css/app.css";
import "htmx.org";
import Alpine from "alpinejs";
import { notifications } from "./notifications";

declare global {
  interface Window {
    Alpine: typeof Alpine;
  }
}

Alpine.data("notifications", notifications);

window.Alpine = Alpine;
Alpine.start();
