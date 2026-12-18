"use client";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect } from "react";
import { useAuth } from "@/lib/auth";
import { NAV } from "@/lib/permissions";
import { roleNames } from "@/lib/fa";
import { Alert, Button, Spinner } from "./ui";

/** Authenticated layout: redirects anonymous visitors to /login and filters the menu by permission. */
export function Shell({ children }: { children: React.ReactNode }) {
  const { user, loading, logout, can } = useAuth();
  const router = useRouter();
  const path = usePathname();

  useEffect(() => { if (!loading && !user) router.replace("/login"); }, [loading, user, router]);
  if (loading || !user) return <div className="flex h-screen items-center justify-center"><Spinner /></div>;

  const items = NAV.filter((n) => can(n.perm));
  const current = NAV.find((n) => (n.href === "/" ? path === "/" : path.startsWith(n.href)));

  return (
    <div className="flex min-h-screen">
      <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-l border-slate-200 bg-white md:flex">
        <div className="border-b border-slate-100 px-5 py-4 text-lg font-bold text-brand-700">پنل مدیریت</div>
        <nav className="flex-1 space-y-1 p-3" aria-label="منوی اصلی">
          {items.map((n) => {
            const active = n.href === "/" ? path === "/" : path.startsWith(n.href);
            return (
              <Link key={n.href} href={n.href} className={`flex items-center gap-3 rounded-lg px-3 py-2 text-sm ${active ? "bg-brand-50 font-semibold text-brand-700" : "text-slate-600 hover:bg-slate-50"}`}>
                <span aria-hidden className="w-4 text-center">{n.icon}</span>{n.label}
              </Link>
            );
          })}
        </nav>
        <div className="border-t border-slate-100 p-4 text-sm">
          <div className="font-medium">{user.full_name}</div>
          <div className="ltr truncate text-xs text-slate-500">{user.email}</div>
          <div className="mt-1 text-xs text-slate-500">{(user.roles ?? []).map((r) => roleNames[r] ?? r).join("، ")}</div>
          <Button variant="secondary" className="mt-3 w-full" onClick={async () => { await logout(); router.replace("/login"); }}>خروج</Button>
        </div>
      </aside>
      <main className="min-w-0 flex-1 p-4 md:p-8">
        {current && !can(current.perm) ? <Alert>شما به این بخش دسترسی ندارید.</Alert> : children}
      </main>
    </div>
  );
}

/** Hides children unless the user holds the permission (used for action buttons). */
export function Can({ perm, children }: { perm: string; children: React.ReactNode }) {
  const { can } = useAuth();
  return can(perm) ? <>{children}</> : null;
}
