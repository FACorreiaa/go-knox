// The props every page gets from the server (web.ShareProps) and the flash
// data (page.flash), typed for usePage() through Inertia's InertiaConfig.

/** The signed-in user (props.auth.user). */
export interface User {
  id: number;
  name: string;
  email: string;
  email_verified: boolean;
}

/** Props every page gets, besides errors. */
export interface SharedProps {
  [key: string]: unknown;
  auth: { user: User | null };
  appName: string;
}

/** One-time messages: web.Flash(c, s.Sessions, kind, msg) arrives as page.flash[kind]. */
export interface Flash {
  [key: string]: unknown;
  success?: string;
  status?: string;
  error?: string;
  warning?: string;
}

declare module "@inertiajs/core" {
  export interface InertiaConfig {
    sharedPageProps: SharedProps;
    flashDataType: Flash;
  }
}
