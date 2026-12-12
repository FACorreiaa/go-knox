import { Head, Link, useForm } from "@inertiajs/react";
import type { FormEvent } from "react";
import { Button } from "../../components/ui/button";
import { Card } from "../../components/ui/card";
import { Input, InputError } from "../../components/ui/input";
import { Label } from "../../components/ui/label";

export default function ForgotPassword() {
  const form = useForm({ email: "" });

  // On success the handler redirects here with flash.status, which the layout shows.
  const submit = (e: FormEvent) => {
    e.preventDefault();
    form.post("/forgot-password");
  };

  return (
    <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-6 px-6 py-16">
      <Head title="Forgot password" />
      <h1 className="text-2xl font-semibold tracking-tight">Forgot your password?</h1>
      <p className="text-sm text-gray-600">
        Enter your email address and we will send you a link to choose a new one.
      </p>
      <Card className="p-6">
        <form onSubmit={submit} className="space-y-4">
          <div>
            <Label htmlFor="email">Email</Label>
            <Input
              id="email"
              type="email"
              value={form.data.email}
              onChange={(e) => form.setData("email", e.target.value)}
              required
              autoComplete="email"
            />
            <InputError field="email" message={form.errors.email} />
          </div>
          <Button type="submit" className="w-full" disabled={form.processing}>
            Email password reset link
          </Button>
        </form>
      </Card>
      <p className="text-sm text-gray-600">
        <Link href="/login" className="font-medium text-indigo-600 hover:text-indigo-500">
          Back to log in
        </Link>
      </p>
    </main>
  );
}
