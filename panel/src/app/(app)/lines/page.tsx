"use client";
import { useState } from "react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Can } from "@/components/shell";
import { Alert, Badge, Button, Card, Modal, PageHeader, Pagination, SearchBox, Select, SelectField, Table, Tabs, TextField, useToast } from "@/components/ui";
import { useAuth } from "@/lib/auth";
import { bytes, dateOnly, dateTime, label, num } from "@/lib/fa";
import { formErrors } from "@/lib/form";
import { messageOf, useDebounced, useQuery } from "@/lib/hooks";

type Line = Schemas["Line"];
type Operator = Schemas["Operator"];
type LineStatus = NonNullable<Line["status"]>;
const LIMIT = 20;
const STATUSES: LineStatus[] = ["inactive", "active", "suspended", "expired", "terminated"];
type Tab = "lines" | "operators" | "profiles";

export default function LinesPage() {
  const { can } = useAuth();
  const [tab, setTab] = useState<Tab>("lines");
  return (
    <>
      <PageHeader title="SIM / eSIM" subtitle="خطوط، اپراتورها و پروفایل‌های eSIM" />
      <Tabs value={tab} onChange={setTab} tabs={[{ key: "lines", label: "خطوط" }, { key: "operators", label: "اپراتورها" }, ...(can("lines:read") ? [{ key: "profiles" as const, label: "پروفایل‌های eSIM" }] : [])]} />
      {tab === "lines" && <LinesTab />}
      {tab === "operators" && <OperatorsTab />}
      {tab === "profiles" && <ProfilesTab />}
    </>
  );
}

function LinesTab() {
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [type, setType] = useState("");
  const [expiring, setExpiring] = useState(false);
  const [offset, setOffset] = useState(0);
  const [form, setForm] = useState<Line | "new" | null>(null);
  const q = useDebounced(search);
  const list = useQuery(() => unwrap(api.GET("/lines", { params: { query: {
    limit: LIMIT, offset, q: q || undefined, status: (status || undefined) as LineStatus | undefined,
    type: (type || undefined) as "physical" | "esim" | undefined, expiring_days: expiring ? 7 : undefined } } })), [q, status, type, expiring, offset]);
  const reset = () => setOffset(0);

  return (
    <Card actions={<Can perm="lines:write"><Button onClick={() => setForm("new")}>+ خط جدید</Button></Can>}>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <SearchBox placeholder="شماره یا ICCID…" value={search} onChange={(e) => { setSearch(e.target.value); reset(); }} />
        <Select aria-label="وضعیت" value={status} onChange={(e) => { setStatus(e.target.value); reset(); }}>
          <option value="">همه وضعیت‌ها</option>{STATUSES.map((s) => <option key={s} value={s}>{label("lineStatus", s)[0]}</option>)}
        </Select>
        <Select aria-label="نوع" value={type} onChange={(e) => { setType(e.target.value); reset(); }}>
          <option value="">همه انواع</option><option value="physical">فیزیکی</option><option value="esim">eSIM</option>
        </Select>
        <label className="flex items-center gap-1 text-sm"><input type="checkbox" checked={expiring} onChange={(e) => { setExpiring(e.target.checked); reset(); }} />در آستانه انقضا (۷ روز)</label>
      </div>
      {list.error && <Alert>{list.error}</Alert>}
      <Table rows={list.data?.items} loading={list.loading} rowKey={(l) => l.id ?? ""} onRow={(l) => setForm(l)}
        cols={[
          { header: "شماره", cell: (l) => <span className="ltr">{l.msisdn ?? "—"}</span> },
          { header: "ICCID", cell: (l) => <span className="ltr text-xs">{l.iccid ?? "—"}</span> },
          { header: "نوع", cell: (l) => <Badge tone="blue">{label("lineType", l.type)[0]}</Badge> },
          { header: "اپراتور", cell: (l) => l.operator_name ?? "—" },
          { header: "وضعیت", cell: (l) => <Badge tone={label("lineStatus", l.status)[1]}>{label("lineStatus", l.status)[0]}</Badge> },
          { header: "فعال‌سازی", cell: (l) => dateOnly(l.activated_at) },
          { header: "انقضا", cell: (l) => <span>{dateOnly(l.expires_at)} {l.days_to_expiry != null && l.days_to_expiry <= 7 && <Badge tone={l.days_to_expiry < 0 ? "red" : "amber"}>{l.days_to_expiry < 0 ? "گذشته" : `${num(l.days_to_expiry)} روز`}</Badge>}</span> },
          { header: "پورت", cell: (l) => (l.port ? `پورت ${num(l.port.port_no)}` : "—") },
        ]} />
      {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      {form && <LineForm line={form === "new" ? null : form} onClose={() => setForm(null)} onSaved={() => { setForm(null); list.reload(); }} />}
    </Card>
  );
}

const toDate = (s: string | null | undefined) => (s ? s.slice(0, 10) : "");
const fromDate = (d: string) => (d ? `${d}T00:00:00Z` : null);

function LineForm({ line, onClose, onSaved }: { line: Line | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const { can } = useAuth();
  const writable = can("lines:write");
  const ops = useQuery(() => unwrap(api.GET("/operators", { params: { query: { limit: 100 } } })), []);
  const users = useQuery(async () => (can("users:read") ? unwrap(api.GET("/users", { params: { query: { limit: 100 } } })) : null), []);
  const devices = useQuery(async () => (can("devices:read") ? unwrap(api.GET("/devices", { params: { query: { limit: 100 } } })) : null), []);
  const [v, setV] = useState({
    msisdn: line?.msisdn ?? "", iccid: line?.iccid ?? "", type: (line?.type ?? "physical") as "physical" | "esim", operator_id: line?.operator_id ?? "",
    status: (line?.status ?? "inactive") as LineStatus, activated_at: toDate(line?.activated_at), expires_at: toDate(line?.expires_at),
    assigned_user_id: line?.assigned_user_id ?? "", port_device: line?.port?.device_id ?? "", port_no: line?.port ? String(line.port.port_no) : "",
    provider: "mock", provider_ref: "",
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof formErrors>>({ fields: {}, message: "" });
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setV((s) => ({ ...s, [k]: e.target.value }));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr({ fields: {}, message: "" });
    try {
      if (!line) {
        await unwrap(api.POST("/lines", { body: {
          type: v.type, msisdn: v.msisdn || undefined, iccid: v.iccid || undefined, operator_id: v.operator_id || undefined, status: v.status,
          activated_at: fromDate(v.activated_at) ?? undefined, expires_at: fromDate(v.expires_at) ?? undefined, assigned_user_id: v.assigned_user_id || undefined,
          ...(v.type === "esim" ? { provider: v.provider, provider_ref: v.provider_ref } : {}),
        } }));
      } else {
        // absent key = unchanged, null = clear (PATCH semantics of the API)
        await unwrap(api.PATCH("/lines/{id}", { params: { path: { id: line.id! } }, body: {
          status: v.status, operator_id: v.operator_id || null, assigned_user_id: v.assigned_user_id || null,
          activated_at: fromDate(v.activated_at), expires_at: fromDate(v.expires_at),
          port: v.port_device && v.port_no ? { device_id: v.port_device, port_no: Number(v.port_no) } : null,
        } }));
      }
      toast("ذخیره شد.");
      onSaved();
    } catch (x) { setErr(formErrors(x)); } finally { setBusy(false); }
  }

  async function sync() {
    try {
      const r = await unwrap(api.POST("/lines/{id}/sync", { params: { path: { id: line!.id! } } }));
      if (r.operation?.status === "failed") toast(`همگام‌سازی ناموفق: ${r.operation.error ?? ""}`, "red"); else toast("همگام‌سازی انجام شد.");
      onSaved();
    } catch (x) { toast(messageOf(x), "red"); }
  }

  return (
    <Modal title={line ? "ویرایش خط" : "خط جدید"} onClose={onClose} wide>
      <form onSubmit={save} className="space-y-3">
        {err.message && <Alert>{err.message}</Alert>}
        <div className="grid gap-3 sm:grid-cols-2">
          <TextField label="شماره (MSISDN)" ltr disabled={!!line} value={v.msisdn} onChange={set("msisdn")} error={err.fields.msisdn} hint="مثلاً ‎+989121234567" />
          <TextField label="ICCID" ltr disabled={!!line} value={v.iccid} onChange={set("iccid")} error={err.fields.iccid} />
          <SelectField label="نوع" disabled={!!line} value={v.type} onChange={set("type")}><option value="physical">فیزیکی</option><option value="esim">eSIM</option></SelectField>
          <SelectField label="وضعیت" disabled={!writable} value={v.status} onChange={set("status")}>{STATUSES.map((s) => <option key={s} value={s}>{label("lineStatus", s)[0]}</option>)}</SelectField>
          <SelectField label="اپراتور" disabled={!writable} value={v.operator_id} onChange={set("operator_id")} error={err.fields.operator_id}>
            <option value="">—</option>{ops.data?.items?.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
          </SelectField>
          {users.data && (
            <SelectField label="کاربر اختصاص‌یافته" disabled={!writable} value={v.assigned_user_id} onChange={set("assigned_user_id")} error={err.fields.assigned_user_id}>
              <option value="">—</option>{users.data.items?.map((u) => <option key={u.id} value={u.id}>{u.full_name}</option>)}
            </SelectField>
          )}
          <TextField label="تاریخ فعال‌سازی" type="date" ltr disabled={!writable} value={v.activated_at} onChange={set("activated_at")} error={err.fields.activated_at} />
          <TextField label="تاریخ انقضا" type="date" ltr disabled={!writable} value={v.expires_at} onChange={set("expires_at")} error={err.fields.expires_at} />
          {!line && v.type === "esim" && <>
            <TextField label="تأمین‌کننده eSIM" ltr required value={v.provider} onChange={set("provider")} error={err.fields.provider} />
            <TextField label="شناسه پروفایل نزد تأمین‌کننده" ltr required value={v.provider_ref} onChange={set("provider_ref")} error={err.fields.provider_ref} />
          </>}
          {line && devices.data && <>
            <SelectField label="دستگاه GoIP (اختصاص به پورت)" disabled={!writable} value={v.port_device} onChange={set("port_device")} error={err.fields.port}>
              <option value="">— بدون پورت —</option>{devices.data.items?.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
            </SelectField>
            <TextField label="شماره پورت" type="number" ltr min={1} disabled={!writable || !v.port_device} value={v.port_no} onChange={set("port_no")} />
          </>}
        </div>
        <div className="flex justify-between gap-2">
          <div>{line?.type === "esim" && writable && <Button variant="secondary" onClick={sync}>همگام‌سازی پروفایل</Button>}</div>
          <div className="flex gap-2"><Button variant="secondary" onClick={onClose}>بستن</Button>{writable && <Button type="submit" busy={busy}>ذخیره</Button>}</div>
        </div>
      </form>
    </Modal>
  );
}

function OperatorsTab() {
  const [offset, setOffset] = useState(0);
  const [form, setForm] = useState<Operator | "new" | null>(null);
  const list = useQuery(() => unwrap(api.GET("/operators", { params: { query: { limit: LIMIT, offset } } })), [offset]);
  return (
    <Card actions={<Can perm="lines:write"><Button onClick={() => setForm("new")}>+ اپراتور جدید</Button></Can>}>
      {list.error && <Alert>{list.error}</Alert>}
      <Table rows={list.data?.items} loading={list.loading} rowKey={(o) => o.id ?? ""} onRow={(o) => setForm(o)}
        cols={[{ header: "نام", cell: (o) => o.name }, { header: "کشور", cell: (o) => <span className="ltr">{o.country || "—"}</span> }, { header: "MCC/MNC", cell: (o) => <span className="ltr">{o.mcc_mnc || "—"}</span> }]} />
      {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      {form && <OperatorForm op={form === "new" ? null : form} onClose={() => setForm(null)} onSaved={() => { setForm(null); list.reload(); }} />}
    </Card>
  );
}

function OperatorForm({ op, onClose, onSaved }: { op: Operator | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const { can } = useAuth();
  const [v, setV] = useState({ name: op?.name ?? "", country: op?.country ?? "", mcc_mnc: op?.mcc_mnc ?? "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof formErrors>>({ fields: {}, message: "" });
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement>) => setV((s) => ({ ...s, [k]: e.target.value }));
  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      if (op) await unwrap(api.PATCH("/operators/{id}", { params: { path: { id: op.id! } }, body: v }));
      else await unwrap(api.POST("/operators", { body: v }));
      toast("ذخیره شد.");
      onSaved();
    } catch (x) { setErr(formErrors(x)); } finally { setBusy(false); }
  }
  return (
    <Modal title={op ? "ویرایش اپراتور" : "اپراتور جدید"} onClose={onClose}>
      <form onSubmit={save} className="space-y-3">
        {err.message && <Alert>{err.message}</Alert>}
        <TextField label="نام" required disabled={!can("lines:write")} value={v.name} onChange={set("name")} error={err.fields.name} />
        <TextField label="کشور (کد دو حرفی)" ltr maxLength={2} disabled={!can("lines:write")} value={v.country} onChange={set("country")} error={err.fields.country} hint="مثلاً IR" />
        <TextField label="MCC/MNC" ltr disabled={!can("lines:write")} value={v.mcc_mnc} onChange={set("mcc_mnc")} error={err.fields.mcc_mnc} hint="۵ یا ۶ رقم؛ مثلاً 43211" />
        <div className="flex justify-end gap-2"><Button variant="secondary" onClick={onClose}>بستن</Button>{can("lines:write") && <Button type="submit" busy={busy}>ذخیره</Button>}</div>
      </form>
    </Modal>
  );
}

function ProfilesTab() {
  const toast = useToast();
  const [offset, setOffset] = useState(0);
  const [state, setState] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);
  const list = useQuery(() => unwrap(api.GET("/esim/profiles", { params: { query: { limit: LIMIT, offset, state: (state || undefined) as undefined } } })), [offset, state]);

  async function sync(id: string) {
    setBusyId(id);
    try {
      const r = await unwrap(api.POST("/esim/profiles/{id}/sync", { params: { path: { id } } }));
      if (r.operation?.status === "failed") toast(`همگام‌سازی ناموفق: ${r.operation.error ?? ""}`, "red"); else toast("همگام‌سازی انجام شد.");
      list.reload();
    } catch (x) { toast(messageOf(x), "red"); } finally { setBusyId(null); }
  }
  return (
    <Card>
      <div className="mb-3"><Select aria-label="وضعیت" value={state} onChange={(e) => { setState(e.target.value); setOffset(0); }}>
        <option value="">همه وضعیت‌ها</option>{["available", "active", "suspended", "expired", "unknown"].map((s) => <option key={s} value={s}>{label("profileState", s)[0]}</option>)}
      </Select></div>
      {list.error && <Alert>{list.error}</Alert>}
      <Table rows={list.data?.items} loading={list.loading} rowKey={(p) => p.id ?? ""}
        cols={[
          { header: "خط", cell: (p) => <span className="ltr">{p.line_msisdn ?? p.line_iccid ?? "—"}</span> },
          { header: "تأمین‌کننده", cell: (p) => <span className="ltr">{p.provider}</span> },
          { header: "وضعیت", cell: (p) => <Badge tone={label("profileState", p.state)[1]}>{label("profileState", p.state)[0]}</Badge> },
          { header: "مصرف", cell: (p) => { const u = p.usage as { used_bytes?: number; limit_bytes?: number } | null; return u ? `${bytes(u.used_bytes)}${u.limit_bytes ? ` از ${bytes(u.limit_bytes)}` : ""}` : "—"; } },
          { header: "آخرین همگام‌سازی", cell: (p) => dateTime(p.synced_at) },
          { header: "خطا", cell: (p) => <span className="text-xs text-red-600">{p.last_error}</span> },
          { header: "", cell: (p) => <Can perm="lines:write"><Button variant="secondary" busy={busyId === p.id} onClick={() => sync(p.id!)}>همگام‌سازی</Button></Can> },
        ]} />
      {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
    </Card>
  );
}
