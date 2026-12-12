import { Head, router } from "@inertiajs/react";
import { useState } from "react";
import { Button } from "../../components/ui/button";

export default function VerifyEmail() {
  const [sending, setSending] = useState(false);

  // The handler redirects back here with flash.status, which the layout shows.
  const resend = () =>
    router.post(
      "/email/verification-notification",
      {},
      {
        onStart: () => setSending(true),
        onFinish: () => setSending(false),
      },
    );

  return (
    <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-6 px-6 py-16">
      <Head title="Verify email" />
      <h1 className="text-2xl font-semibold tracking-tight">Verify your email</h1>
      <p className="text-sm text-gray-600">
        We sent a verification link to your email address. Open it to continue. Did not get the
        email? We can send another.
      </p>
      <Button className="w-full" onClick={resend} disabled={sending}>
        Resend verification email
      </Button>
      <div>
        <Button variant="ghost" size="none" onClick={() => router.post("/logout")}>
          Log out
        </Button>
      </div>
    </main>
  );
}
