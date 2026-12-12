import { Head, Link, useForm } from "@inertiajs/react";
import type { FormEvent } from "react";
import { Button } from "../../components/ui/button";
import { Card } from "../../components/ui/card";
import { Input, InputError } from "../../components/ui/input";
import { Label } from "../../components/ui/label";

export default function Register() {
  const form = useForm({ name: "", email: "", password: "", password_confirmation: "" });

  const submit = (e: FormEvent) => {
    e.preventDefault();
    form.post("/register", { onFinish: () => form.reset("password", "password_confirmation") });
  };

  return (
    <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-6 px-6 py-16">
      <Head title="Register" />
      <h1 className="text-2xl font-semibold tracking-tight">Create an account</h1>
      <Card className="p-6">
        <form onSubmit={submit} className="space-y-4">
          <div>
            <Label htmlFor="name">Name</Label>
            <Input
              id="name"
              type="text"
              value={form.data.name}
              onChange={(e) => form.setData("name", e.target.value)}
              required
              autoComplete="name"
            />
            <InputError field="name" message={form.errors.name} />
          </div>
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
              autoComplete="new-password"
            />
            <InputError field="password" message={form.errors.password} />
          </div>
          <div>
            <Label htmlFor="password_confirmation">Confirm password</Label>
            <Input
              id="password_confirmation"
              type="password"
              value={form.data.password_confirmation}
              onChange={(e) => form.setData("password_confirmation", e.target.value)}
              required
              autoComplete="new-password"
            />
            <InputError field="password_confirmation" message={form.errors.password_confirmation} />
          </div>
          <Button type="submit" className="w-full" disabled={form.processing}>
            Register
          </Button>
        </form>
      </Card>
      <p className="text-sm text-gray-600">
        Already registered?{" "}
        <Link href="/login" className="font-medium text-indigo-600 hover:text-indigo-500">
          Log in
        </Link>
      </p>
    </main>
  );
}
