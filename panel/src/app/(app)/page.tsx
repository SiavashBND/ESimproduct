"use client";
import Link from "next/link";
import { api, unwrap } from "@/api/client";
import { Alert, Badge, Card, PageHeader, Spinner, Stat } from "@/components/ui";
import { useAuth } from "@/lib/auth";
import { dateTime, label, num } from "@/lib/fa";
import { useQuery } from "@/lib/hooks";

const one = { limit: 1 } as const;

export default function Dashboard() {
  const { can } = useAuth();
  const q = useQuery(async () => {
    const [users, online, offline, devices, active, expiring, mail, suspended, failedOps, warnings] = await Promise.all([
      can("users:read") ? unwrap(api.GET("/users", { params: { query: one } })) : null,
      can("devices:read") ? unwrap(api.GET("/devices", { params: { query: { ...one, status: "online" } } })) : null,
      can("devices:read") ? unwrap(api.GET("/devices", { params: { query: { ...one, status: "offline" } } })) : null,
      can("devices:read") ? unwrap(api.GET("/devices", { params: { query: one } })) : null,
      can("lines:read") ? unwrap(api.GET("/lines", { params: { query: { ...one, status: "active" } } })) : null,
      can("lines:read") ? unwrap(api.GET("/lines", { params: { query: { ...one, expiring_days: 7 } } })) : null,
      can("email:read") ? unwrap(api.GET("/email/accounts", { params: { query: one } })) : null,
      can("email:read") ? unwrap(api.GET("/email/accounts", { params: { query: { ...one, status: "suspended" } } })) : null,
      can("operations:read") ? unwrap(api.GET("/operations", { params: { query: { limit: 5, status: "failed" } } })) : null,
      can("logs:read") ? unwrap(api.GET("/logs/audit", { params: { query: { limit: 5, action: "line.expiry_warning" } } })) : null,
    ]);
    return { users, online, offline, devices, active, expiring, mail, suspended, failedOps, warnings };
  }, []);

  if (q.loading && !q.data) return <Spinner />;
  const d = q.data;
  if (!d) return <Alert>{q.error}</Alert>;

  const offline = d.offline?.total ?? 0;
  return (
    <>
      <PageHeader title="داشبورد" subtitle="نمای کلی وضعیت سامانه" />
      {q.error && <Alert>{q.error}</Alert>}
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        {d.users && <Stat title="کاربران" value={num(d.users.total)} />}
        {d.devices && <Stat title="دستگاه‌های GoIP" value={num(d.devices.total)} hint={`${num(d.online?.total)} آنلاین`} />}
        {d.devices && <Stat title="دستگاه‌های آفلاین" value={num(offline)} tone={offline > 0 ? "red" : undefined} />}
        {d.active && <Stat title="خطوط فعال" value={num(d.active.total)} />}
        {d.expiring && <Stat title="در آستانه انقضا (۷ روز)" value={num(d.expiring.total)} tone={d.expiring.total ? "amber" : undefined} />}
        {d.mail && <Stat title="حساب‌های ایمیل" value={num(d.mail.total)} hint={`${num(d.suspended?.total)} معلق`} />}
      </div>

      <div className="mt-6 grid gap-4 lg:grid-cols-2">
        {d.failedOps && (
          <Card title="خطاها: آخرین عملیات ناموفق" actions={<Link className="text-xs text-brand-600" href="/logs">همه</Link>}>
            {d.failedOps.items?.length ? (
              <ul className="divide-y divide-slate-100 text-sm">
                {d.failedOps.items.map((o) => (
                  <li key={o.id} className="py-2">
                    <div className="flex items-center justify-between"><span className="ltr font-mono text-xs">{o.kind}</span><Badge tone="red">{label("opStatus", o.status)[0]}</Badge></div>
                    <div className="mt-1 text-xs text-slate-500">{o.error} — {dateTime(o.created_at)}</div>
                  </li>
                ))}
              </ul>
            ) : <p className="text-sm text-slate-500">خطایی ثبت نشده است. ✓</p>}
          </Card>
        )}
        {d.warnings && (
          <Card title="هشدارها: انقضای نزدیک خطوط">
            {d.warnings.items?.length ? (
              <ul className="divide-y divide-slate-100 text-sm">
                {d.warnings.items.map((a) => {
                  const after = (a.after ?? {}) as { msisdn?: string; iccid?: string; days_left?: number };
                  return (
                    <li key={a.id} className="flex items-center justify-between py-2">
                      <span className="ltr">{after.msisdn ?? after.iccid ?? a.entity_id}</span>
                      <Badge tone="amber">{num(after.days_left)} روز مانده</Badge>
                    </li>
                  );
                })}
              </ul>
            ) : <p className="text-sm text-slate-500">هشداری وجود ندارد.</p>}
          </Card>
        )}
      </div>
    </>
  );
}
