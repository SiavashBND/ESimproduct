"use client";
import { useState } from "react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Can } from "@/components/shell";
import { Alert, Badge, Button, Card, Modal, PageHeader, Pagination, SearchBox, Select, SelectField, Spinner, Table, TextField, useToast } from "@/components/ui";
import { dateOnly, label, roleNames } from "@/lib/fa";
import { formErrors } from "@/lib/form";
import { useDebounced, useQuery } from "@/lib/hooks";
import { useAuth } from "@/lib/auth";

type User = Schemas["User"];
const LIMIT = 20;
const ROLES = ["admin", "operator", "viewer"];

export default function UsersPage() {
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<"" | "active" | "disabled">("");
  const [offset, setOffset] = useState(0);
  const [edit, setEdit] = useState<User | "new" | null>(null);
  const q = useDebounced(search);
  const list = useQuery(() => unwrap(api.GET("/users", { params: { query: { limit: LIMIT, offset, q: q || undefined, status: status || undefined } } })), [q, status, offset]);

  return (
    <>
      <PageHeader title="کاربران" subtitle="مدیریت کاربران، نقش‌ها و سرویس‌های اختصاص‌یافته"
        actions={<Can perm="users:write"><Button onClick={() => setEdit("new")}>+ کاربر جدید</Button></Can>} />
      <Card>
        <div className="mb-3 flex flex-wrap gap-2">
          <SearchBox placeholder="جستجوی نام یا ایمیل…" value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} />
          <Select aria-label="وضعیت" value={status} onChange={(e) => { setStatus(e.target.value as typeof status); setOffset(0); }}>
            <option value="">همه وضعیت‌ها</option><option value="active">فعال</option><option value="disabled">غیرفعال</option>
          </Select>
        </div>
        {list.error && <Alert>{list.error}</Alert>}
        <Table rows={list.data?.items} loading={list.loading} rowKey={(u) => u.id ?? ""} onRow={(u) => setEdit(u)}
          cols={[
            { header: "نام", cell: (u) => u.full_name },
            { header: "ایمیل", cell: (u) => <span className="ltr">{u.email}</span> },
            { header: "نقش‌ها", cell: (u) => (u.roles ?? []).map((r) => roleNames[r] ?? r).join("، ") || "—" },
            { header: "وضعیت", cell: (u) => { const [t, tone] = label("userStatus", u.status); return <Badge tone={tone}>{t}</Badge>; } },
            { header: "ایجاد", cell: (u) => dateOnly(u.created_at) },
          ]} />
        {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      </Card>
      {edit && <UserModal user={edit === "new" ? null : edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); list.reload(); }} />}
    </>
  );
}

function UserModal({ user, onClose, onSaved }: { user: User | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const { can, user: me } = useAuth();
  const writable = can("users:write");
  const [fullName, setFullName] = useState(user?.full_name ?? "");
  const [email, setEmail] = useState(user?.email ?? "");
  const [password, setPassword] = useState("");
  const [status, setStatus] = useState<"active" | "disabled">(user?.status ?? "active");
  const [roles, setRoles] = useState<string[]>(user?.roles ?? ["viewer"]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof formErrors>>({ fields: {}, message: "" });

  // "Services" of a user = the lines and e-mail accounts assigned to them.
  const services = useQuery(async () => {
    if (!user?.id) return null;
    const [lines, mail] = await Promise.all([
      can("lines:read") ? unwrap(api.GET("/lines", { params: { query: { limit: 50, assigned_user_id: user.id } } })) : null,
      can("email:read") ? unwrap(api.GET("/email/accounts", { params: { query: { limit: 50, user_id: user.id } } })) : null,
    ]);
    return { lines: lines?.items ?? [], mail: mail?.items ?? [] };
  }, [user?.id]);

  const toggle = (r: string) => setRoles((l) => (l.includes(r) ? l.filter((x) => x !== r) : [...l, r]));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr({ fields: {}, message: "" });
    try {
      if (!user) {
        await unwrap(api.POST("/users", { body: { full_name: fullName.trim(), email: email.trim(), password, roles } }));
      } else {
        await unwrap(api.PATCH("/users/{id}", { params: { path: { id: user.id! } }, body: { full_name: fullName.trim(), status, ...(password ? { password } : {}) } }));
        if (JSON.stringify([...roles].sort()) !== JSON.stringify([...(user.roles ?? [])].sort())) {
          await unwrap(api.POST("/users/{id}/roles", { params: { path: { id: user.id! } }, body: { roles } }));
        }
      }
      toast("ذخیره شد.");
      onSaved();
    } catch (x) {
      setErr(formErrors(x));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal title={user ? "ویرایش کاربر" : "کاربر جدید"} onClose={onClose} wide>
      <form onSubmit={save} className="space-y-3">
        {err.message && <Alert>{err.message}</Alert>}
        <div className="grid gap-3 sm:grid-cols-2">
          <TextField label="نام کامل" required disabled={!writable} value={fullName} onChange={(e) => setFullName(e.target.value)} error={err.fields.full_name} />
          <TextField label="ایمیل" type="email" ltr required disabled={!!user || !writable} value={email} onChange={(e) => setEmail(e.target.value)} error={err.fields.email} />
          <TextField label={user ? "رمز عبور جدید" : "رمز عبور"} type="password" ltr autoComplete="new-password" required={!user} disabled={!writable} minLength={10}
            value={password} onChange={(e) => setPassword(e.target.value)} error={err.fields.password} hint={user ? "برای تغییر نکردن خالی بگذارید (حداقل ۱۰ نویسه)" : "حداقل ۱۰ نویسه"} />
          {user && (
            <SelectField label="وضعیت" disabled={!writable || user.id === me?.id} value={status} onChange={(e) => setStatus(e.target.value as typeof status)}>
              <option value="active">فعال</option><option value="disabled">غیرفعال</option>
            </SelectField>
          )}
        </div>
        <fieldset disabled={!writable}>
          <legend className="mb-1 text-sm font-medium text-slate-700">نقش‌ها (سطح دسترسی)</legend>
          <div className="flex flex-wrap gap-4">
            {ROLES.map((r) => (
              <label key={r} className="flex items-center gap-2 text-sm">
                <input type="checkbox" checked={roles.includes(r)} onChange={() => toggle(r)} />{roleNames[r]}
              </label>
            ))}
          </div>
          {err.fields.roles && <p className="text-xs text-red-600">{err.fields.roles}</p>}
        </fieldset>

        {user && (
          <div>
            <h3 className="mb-1 text-sm font-medium text-slate-700">سرویس‌های اختصاص‌یافته</h3>
            {services.loading ? <Spinner /> : (
              <div className="space-y-1 rounded-lg bg-slate-50 p-3 text-sm">
                {services.data?.lines.map((l) => <div key={l.id}>خط: <span className="ltr inline-block">{l.msisdn ?? l.iccid}</span> <Badge tone={label("lineStatus", l.status)[1]}>{label("lineStatus", l.status)[0]}</Badge></div>)}
                {services.data?.mail.map((m) => <div key={m.id}>ایمیل: <span className="ltr inline-block">{m.email}</span> <Badge tone={label("emailStatus", m.status)[1]}>{label("emailStatus", m.status)[0]}</Badge></div>)}
                {!services.data?.lines.length && !services.data?.mail.length && <span className="text-slate-500">سرویسی اختصاص داده نشده است.</span>}
              </div>
            )}
          </div>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>بستن</Button>
          {writable && <Button type="submit" busy={busy}>ذخیره</Button>}
        </div>
      </form>
    </Modal>
  );
}
