"use client";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { Alert, Button, TextField } from "@/components/ui";
import { useAuth } from "@/lib/auth";
import { messageOf } from "@/lib/hooks";

export default function LoginPage() {
  const { user, loading, login } = useAuth();
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => { if (!loading && user) router.replace("/"); }, [loading, user, router]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await login(email.trim(), password);
      router.replace("/");
    } catch (err) {
      setError(messageOf(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center p-4">
      <form onSubmit={submit} className="w-full max-w-sm space-y-4 rounded-2xl border border-slate-200 bg-white p-6 shadow-sm">
        <div>
          <h1 className="text-xl font-bold text-slate-900">ورود به پنل مدیریت</h1>
          <p className="mt-1 text-sm text-slate-500">برای ادامه وارد حساب خود شوید.</p>
        </div>
        {error && <Alert>{error}</Alert>}
        <TextField label="ایمیل" type="email" ltr autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
        <TextField label="رمز عبور" type="password" ltr autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        <Button type="submit" busy={busy} className="w-full">ورود</Button>
      </form>
    </div>
  );
}
