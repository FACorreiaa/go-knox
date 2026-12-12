/**
 * What the dashboard makes of POST /dashboard/notify's answer, given its
 * status (undefined when none arrived or it was not JSON): only the
 * endpoint's 204 is a sent notification. A 401 means the session expired
 * (useHttp asks for JSON, so the server answers 401 rather than redirecting),
 * so the user should log in again. Anything else failed.
 */
export function notifyOutcome(status: number | undefined): "sent" | "login" | "failed" {
  if (status === 204) return "sent";
  if (status === 401) return "login";
  return "failed";
}
