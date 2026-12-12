import { Head, Link, useForm } from "@inertiajs/react";
import type { FormEvent } from "react";
import { Button } from "../../components/ui/button";
import { Card } from "../../components/ui/card";
import { Input, InputError } from "../../components/ui/input";
import { Label } from "../../components/ui/label";

export default function Login() {
  const form = useForm({ email: "", password: "", remember: false });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    form.post("/login", { onFinish: () => form.reset("password") });
  };

  return (
    <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-6 px-6 py-16">
      <Head title="Log in" />
      <h1 className="text-2xl font-semibold tracking-tight">Log in</h1>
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
          <div>
            <Label htmlFor="password">Password</Label>
            <Input
              id="password"
              type="password"
              value={form.data.password}
              onChange={(e) => form.setData("password", e.target.value)}
              required
              autoComplete="current-password"
            />
            <InputError field="password" message={form.errors.password} />
          </div>
          <label className="flex items-center gap-2 text-sm text-gray-700">
            <input
              type="checkbox"
              checked={form.data.remember}
              onChange={(e) => form.setData("remember", e.target.checked)}
              className="rounded border-gray-300 text-indigo-600 focus:ring-indigo-600"
            />
            Remember me
          </label>
          <Button type="submit" className="w-full" disabled={form.processing}>
            Log in
          </Button>
        </form>
      </Card>
      <p className="text-sm text-gray-600">
        <Link href="/forgot-password" className="font-medium text-indigo-600 hover:text-indigo-500">
          Forgot your password?
        </Link>
      </p>
      <p className="text-sm text-gray-600">
        New here?{" "}
        <Link href="/register" className="font-medium text-indigo-600 hover:text-indigo-500">
          Register
        </Link>
      </p>
    </main>
  );
}
