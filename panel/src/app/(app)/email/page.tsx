"use client";
import { useState } from "react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Can } from "@/components/shell";
import { Alert, Badge, Button, Card, Confirm, Modal, PageHeader, Pagination, SearchBox, Select, SelectField, Table, TextField, useToast } from "@/components/ui";
import { useAuth } from "@/lib/auth";
import { dateTime, label } from "@/lib/fa";
import { formErrors } from "@/lib/form";
import { messageOf, useDebounced, useQuery } from "@/lib/hooks";

type Account = Schemas["EmailAccount"];
const LIMIT = 20;

export default function EmailPage() {
  const toast = useToast();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [offset, setOffset] = useState(0);
  const [form, setForm] = useState<Account | "new" | null>(null);
  const [confirm, setConfirm] = useState<{ acc: Account; suspend: boolean } | null>(null);
  const [syncing, setSyncing] = useState(false);
  const [created, setCreated] = useState<{ email: string; password: string } | null>(null);
  const q = useDebounced(search);
  const list = useQuery(() => unwrap(api.GET("/email/accounts", { params: { query: { limit: LIMIT, offset, q: q || undefined, status: (status || undefined) as "active" | undefined } } })), [q, status, offset]);

  async function runOp(p: Promise<{ operation?: Schemas["Operation"] }>, ok: string) {
    try {
      const r = await p;
      if (r.operation?.status === "failed") toast(`عملیات ناموفق: ${r.operation.error ?? ""}`, "red"); else toast(ok);
      list.reload();
    } catch (e) { toast(messageOf(e), "red"); }
  }
  const sync = async () => { setSyncing(true); await runOp(unwrap(api.POST("/email/sync")), "همگام‌سازی با سرویس‌دهنده انجام شد."); setSyncing(false); };

  return (
    <>
      <PageHeader title="ایمیل سازمانی" subtitle="مدیریت حساب‌های Google Workspace"
        actions={<Can perm="email:write">
          <Button variant="secondary" busy={syncing} onClick={sync}>همگام‌سازی با گوگل</Button>
          <Button onClick={() => setForm("new")}>+ حساب جدید</Button>
        </Can>} />
      <Card>
        <div className="mb-3 flex flex-wrap gap-2">
          <SearchBox placeholder="جستجوی نشانی یا نام…" value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} />
          <Select aria-label="وضعیت" value={status} onChange={(e) => { setStatus(e.target.value); setOffset(0); }}>
            <option value="">همه وضعیت‌ها</option>{["active", "suspended", "pending", "missing"].map((s) => <option key={s} value={s}>{label("emailStatus", s)[0]}</option>)}
          </Select>
        </div>
        {list.error && <Alert>{list.error}</Alert>}
        <Table rows={list.data?.items} loading={list.loading} rowKey={(a) => a.id ?? ""}
          cols={[
            { header: "نام", cell: (a) => `${a.first_name} ${a.last_name}` },
            { header: "نشانی", cell: (a) => <span className="ltr">{a.email}</span> },
            { header: "سازمان", cell: (a) => a.organization_name ?? "—" },
            { header: "وضعیت", cell: (a) => <Badge tone={label("emailStatus", a.status)[1]}>{label("emailStatus", a.status)[0]}</Badge> },
            { header: "ایجاد", cell: (a) => dateTime(a.created_at) },
            { header: "خطا", cell: (a) => <span className="text-xs text-red-600">{a.last_error}</span> },
            { header: "", cell: (a) => (
              <Can perm="email:write">
                <div className="flex gap-1">
                  <Button variant="ghost" onClick={() => setForm(a)}>ویرایش</Button>
                  {a.status === "active" && <Button variant="ghost" onClick={() => setConfirm({ acc: a, suspend: true })}>تعلیق</Button>}
                  {a.status === "suspended" && <Button variant="ghost" onClick={() => setConfirm({ acc: a, suspend: false })}>فعال‌سازی</Button>}
                </div>
              </Can>
            ) },
          ]} />
        {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      </Card>

      {form && <AccountForm acc={form === "new" ? null : form} onClose={() => setForm(null)}
        onSaved={(pw) => { setForm(null); list.reload(); if (pw) setCreated(pw); }} />}
      {confirm && (
        <Confirm title={confirm.suspend ? "تعلیق حساب" : "فعال‌سازی حساب"} danger={confirm.suspend} confirmLabel={confirm.suspend ? "تعلیق" : "فعال‌سازی"}
          message={confirm.suspend ? `حساب ${confirm.acc.email} معلق می‌شود و کاربر نمی‌تواند وارد شود.` : `حساب ${confirm.acc.email} دوباره فعال می‌شود.`}
          onClose={() => setConfirm(null)}
          onConfirm={() => runOp(unwrap(api.POST(confirm.suspend ? "/email/accounts/{id}/suspend" : "/email/accounts/{id}/activate", { params: { path: { id: confirm.acc.id! } } })), "انجام شد.")} />
      )}
      {created && (
        <Modal title="حساب ساخته شد" onClose={() => setCreated(null)}>
          <Alert tone="amber">رمز اولیه فقط همین یک بار نمایش داده می‌شود و ذخیره نمی‌شود. آن را به‌صورت امن به کاربر بدهید؛ کاربر باید در اولین ورود آن را تغییر دهد.</Alert>
          <dl className="my-4 space-y-2 text-sm">
            <div><dt className="text-slate-500">نشانی</dt><dd className="ltr font-mono">{created.email}</dd></div>
            <div><dt className="text-slate-500">رمز اولیه</dt><dd className="ltr select-all rounded bg-slate-100 p-2 font-mono">{created.password}</dd></div>
          </dl>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => navigator.clipboard?.writeText(created.password)}>کپی رمز</Button>
            <Button onClick={() => setCreated(null)}>بستن</Button>
          </div>
        </Modal>
      )}
    </>
  );
}

function AccountForm({ acc, onClose, onSaved }: { acc: Account | null; onClose: () => void; onSaved: (pw?: { email: string; password: string }) => void }) {
  const toast = useToast();
  const { can } = useAuth();
  const orgs = useQuery(async () => (can("organizations:read") ? unwrap(api.GET("/organizations", { params: { query: { limit: 100 } } })) : null), []);
  const users = useQuery(async () => (can("users:read") ? unwrap(api.GET("/users", { params: { query: { limit: 100 } } })) : null), []);
  const [v, setV] = useState({ first_name: acc?.first_name ?? "", last_name: acc?.last_name ?? "", email: acc?.email ?? "", organization_id: acc?.organization_id ?? "", user_id: acc?.user_id ?? "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof formErrors>>({ fields: {}, message: "" });
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setV((s) => ({ ...s, [k]: e.target.value }));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr({ fields: {}, message: "" });
    try {
      if (acc) {
        await unwrap(api.PATCH("/email/accounts/{id}", { params: { path: { id: acc.id! } }, body: {
          first_name: v.first_name, last_name: v.last_name, organization_id: v.organization_id || null, user_id: v.user_id || null } }));
        toast("ذخیره شد.");
        onSaved();
      } else {
        const r = await unwrap(api.POST("/email/accounts", { body: {
          first_name: v.first_name, last_name: v.last_name, email: v.email, organization_id: v.organization_id || undefined, user_id: v.user_id || undefined } }));
        if (r.account) { onSaved({ email: r.account.email!, password: r.initial_password ?? "" }); return; }
        // provider failure is reported inside the operation (HTTP 200)
        setErr({ fields: {}, message: `ساخت حساب ناموفق بود: ${r.operation?.error ?? ""}` });
      }
    } catch (x) { setErr(formErrors(x)); } finally { setBusy(false); }
  }
  return (
    <Modal title={acc ? "ویرایش حساب ایمیل" : "حساب ایمیل جدید"} onClose={onClose}>
      <form onSubmit={save} className="space-y-3">
        {err.message && <Alert>{err.message}</Alert>}
        <div className="grid grid-cols-2 gap-3">
          <TextField label="نام" required value={v.first_name} onChange={set("first_name")} error={err.fields.first_name} />
          <TextField label="نام خانوادگی" required value={v.last_name} onChange={set("last_name")} error={err.fields.last_name} />
        </div>
        <TextField label="نشانی ایمیل" type="email" ltr required disabled={!!acc} value={v.email} onChange={set("email")} error={err.fields.email} hint={acc ? "نشانی قابل تغییر نیست" : "باید به دامنه سازمان تعلق داشته باشد"} />
        {orgs.data && <SelectField label="سازمان" value={v.organization_id} onChange={set("organization_id")} error={err.fields.organization_id}><option value="">—</option>{orgs.data.items?.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}</SelectField>}
        {users.data && <SelectField label="کاربر مرتبط" value={v.user_id} onChange={set("user_id")} error={err.fields.user_id}><option value="">—</option>{users.data.items?.map((u) => <option key={u.id} value={u.id}>{u.full_name}</option>)}</SelectField>}
        <div className="flex justify-end gap-2"><Button variant="secondary" onClick={onClose}>انصراف</Button><Button type="submit" busy={busy}>{acc ? "ذخیره" : "ساخت حساب"}</Button></div>
      </form>
    </Modal>
  );
}
