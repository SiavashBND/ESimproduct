"use client";
import { useState } from "react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Can } from "@/components/shell";
import { Alert, Badge, Button, Card, Confirm, Modal, PageHeader, Pagination, SearchBox, Select, Spinner, Stat, Table, TextField, useToast } from "@/components/ui";
import { useAuth } from "@/lib/auth";
import { dateTime, label, num } from "@/lib/fa";
import { formErrors } from "@/lib/form";
import { messageOf, useDebounced, useQuery } from "@/lib/hooks";

type Device = Schemas["Device"];
const LIMIT = 20;

export default function DevicesPage() {
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<"" | "unknown" | "online" | "offline">("");
  const [offset, setOffset] = useState(0);
  const [form, setForm] = useState<Device | "new" | null>(null);
  const [detail, setDetail] = useState<Device | null>(null);
  const q = useDebounced(search);
  const list = useQuery(() => unwrap(api.GET("/devices", { params: { query: { limit: LIMIT, offset, q: q || undefined, status: status || undefined } } })), [q, status, offset]);

  return (
    <>
      <PageHeader title="دستگاه‌های GoIP" subtitle="وضعیت اتصال، پورت‌ها و رویدادها"
        actions={<Can perm="devices:write"><Button onClick={() => setForm("new")}>+ دستگاه جدید</Button></Can>} />
      <Card>
        <div className="mb-3 flex flex-wrap gap-2">
          <SearchBox placeholder="جستجوی نام یا سریال…" value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} />
          <Select aria-label="وضعیت" value={status} onChange={(e) => { setStatus(e.target.value as typeof status); setOffset(0); }}>
            <option value="">همه وضعیت‌ها</option><option value="online">آنلاین</option><option value="offline">آفلاین</option><option value="unknown">نامشخص</option>
          </Select>
        </div>
        {list.error && <Alert>{list.error}</Alert>}
        <Table rows={list.data?.items} loading={list.loading} rowKey={(d) => d.id ?? ""} onRow={(d) => setDetail(d)}
          cols={[
            { header: "نام", cell: (d) => d.name },
            { header: "مدل", cell: (d) => <span className="ltr">{d.model || "—"}</span> },
            { header: "Firmware", cell: (d) => <span className="ltr">{d.firmware || "—"}</span> },
            { header: "وضعیت", cell: (d) => { const [t, tone] = label("deviceStatus", d.status); return <Badge tone={tone}>{t}</Badge>; } },
            { header: "آخرین اتصال", cell: (d) => dateTime(d.last_seen_at) },
            { header: "خطای اخیر", cell: (d) => <span className="text-xs text-red-600">{d.last_error || ""}</span> },
          ]} />
        {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      </Card>
      {form && <DeviceForm device={form === "new" ? null : form} onClose={() => setForm(null)} onSaved={() => { setForm(null); setDetail(null); list.reload(); }} />}
      {detail && !form && <DeviceDetail device={detail} onClose={() => setDetail(null)} onEdit={() => setForm(detail)} onChanged={list.reload} />}
    </>
  );
}

function DeviceDetail({ device, onClose, onEdit, onChanged }: { device: Device; onClose: () => void; onEdit: () => void; onChanged: () => void }) {
  const toast = useToast();
  const { can } = useAuth();
  const id = device.id!;
  const [busy, setBusy] = useState(false);
  const [del, setDel] = useState(false);
  const status = useQuery(() => unwrap(api.GET("/devices/{id}/status", { params: { path: { id } } })), [id]);
  const ports = useQuery(() => unwrap(api.GET("/devices/{id}/ports", { params: { path: { id } } })), [id]);
  const events = useQuery(() => unwrap(api.GET("/devices/{id}/events", { params: { path: { id }, query: { limit: 10 } } })), [id]);

  const reloadAll = () => { status.reload(); ports.reload(); events.reload(); onChanged(); };
  async function sync() {
    setBusy(true);
    try {
      const r = await unwrap(api.POST("/devices/{id}/sync", { params: { path: { id } } }));
      if (r.operation?.status === "failed") toast(`اتصال به دستگاه ناموفق بود: ${r.operation.error ?? ""}`, "red");
      else toast("وضعیت دستگاه به‌روز شد.");
      reloadAll();
    } catch (e) { toast(messageOf(e), "red"); } finally { setBusy(false); }
  }
  const d = status.data?.device ?? device;
  const summary = status.data?.ports ?? {};

  return (
    <Modal title={`دستگاه: ${device.name}`} onClose={onClose} wide>
      <div className="mb-4 flex flex-wrap gap-2">
        <Can perm="devices:write">
          <Button busy={busy} onClick={sync}>بررسی اتصال و همگام‌سازی</Button>
          <Button variant="secondary" onClick={onEdit}>ویرایش</Button>
          <Button variant="danger" onClick={() => setDel(true)}>حذف</Button>
        </Can>
      </div>
      <div className="mb-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat title="وضعیت" value={<Badge tone={label("deviceStatus", d.status)[1]}>{label("deviceStatus", d.status)[0]}</Badge>} />
        <Stat title="تعداد پورت" value={num(summary.total)} />
        <Stat title="پورت متصل" value={num(summary.up)} />
        <Stat title="بدون سیم‌کارت" value={num(summary.no_sim)} />
      </div>
      <dl className="mb-4 grid grid-cols-2 gap-2 text-sm sm:grid-cols-3">
        <div><dt className="text-slate-500">مدل</dt><dd className="ltr">{d.model || "—"}</dd></div>
        <div><dt className="text-slate-500">Firmware</dt><dd className="ltr">{d.firmware || "—"}</dd></div>
        <div><dt className="text-slate-500">سریال</dt><dd className="ltr">{d.serial || "—"}</dd></div>
        {can("devices:write") && <div><dt className="text-slate-500">نشانی</dt><dd className="ltr">{d.host}:{d.port}</dd></div>}
        <div><dt className="text-slate-500">آخرین اتصال</dt><dd>{dateTime(d.last_seen_at)}</dd></div>
      </dl>
      {d.last_error && <div className="mb-4"><Alert>{d.last_error}</Alert></div>}

      <h3 className="mb-1 text-sm font-semibold">پورت‌ها</h3>
      {ports.loading ? <Spinner /> : (
        <Table rows={ports.data?.items} rowKey={(p) => String(p.port_no)}
          cols={[
            { header: "پورت", cell: (p) => num(p.port_no) },
            { header: "وضعیت", cell: (p) => <Badge tone={label("portStatus", p.status)[1]}>{label("portStatus", p.status)[0]}</Badge> },
            { header: "سیگنال", cell: (p) => (p.signal == null ? "—" : `${num(p.signal)}٪`) },
            { header: "خط", cell: (p) => (p.line_id ? "اختصاص‌یافته" : "—") },
            { header: "به‌روزرسانی", cell: (p) => dateTime(p.updated_at) },
          ]} />
      )}
      <h3 className="mb-1 mt-4 text-sm font-semibold">گزارش مشکلات و رویدادها</h3>
      <Table rows={events.data?.items} loading={events.loading} rowKey={(e) => String(e.id)}
        cols={[
          { header: "زمان", cell: (e) => dateTime(e.created_at) },
          { header: "نوع", cell: (e) => <span className="ltr font-mono text-xs">{e.type}</span> },
          { header: "شدت", cell: (e) => <Badge tone={label("severity", e.severity)[1]}>{label("severity", e.severity)[0]}</Badge> },
          { header: "پورت", cell: (e) => num(e.port_no) },
        ]} />
      {del && (
        <Confirm title="حذف دستگاه" danger confirmLabel="حذف" message={`دستگاه «${device.name}» و تاریخچه آن حذف می‌شود. ادامه می‌دهید؟`}
          onClose={() => setDel(false)}
          onConfirm={async () => { try { await unwrap(api.DELETE("/devices/{id}", { params: { path: { id } } })); toast("حذف شد."); onChanged(); onClose(); } catch (e) { toast(messageOf(e), "red"); } }} />
      )}
    </Modal>
  );
}

function DeviceForm({ device, onClose, onSaved }: { device: Device | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [v, setV] = useState({ name: device?.name ?? "", adapter: device?.adapter ?? "mock", host: device?.host ?? "", port: String(device?.port ?? 80), model: device?.model ?? "", serial: device?.serial ?? "", username: "", password: "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof formErrors>>({ fields: {}, message: "" });
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement>) => setV((s) => ({ ...s, [k]: e.target.value }));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr({ fields: {}, message: "" });
    try {
      const base = { name: v.name.trim(), host: v.host.trim(), port: Number(v.port), model: v.model, serial: v.serial };
      if (device) {
        await unwrap(api.PATCH("/devices/{id}", { params: { path: { id: device.id! } }, body: { ...base, ...(v.username ? { username: v.username } : {}), ...(v.password ? { password: v.password } : {}) } }));
      } else {
        await unwrap(api.POST("/devices", { body: { ...base, adapter: v.adapter, username: v.username, password: v.password } }));
      }
      toast("ذخیره شد.");
      onSaved();
    } catch (x) { setErr(formErrors(x)); } finally { setBusy(false); }
  }
  return (
    <Modal title={device ? "ویرایش دستگاه" : "دستگاه جدید"} onClose={onClose}>
      <form onSubmit={save} className="space-y-3">
        {err.message && <Alert>{err.message}</Alert>}
        <TextField label="نام" required value={v.name} onChange={set("name")} error={err.fields.name} />
        {!device && <TextField label="Adapter" ltr required value={v.adapter} onChange={set("adapter")} error={err.fields.adapter} hint="فعلاً فقط mock (Adapter واقعی منتظر مستندات)" />}
        <div className="grid grid-cols-3 gap-3">
          <div className="col-span-2"><TextField label="نشانی (Host)" ltr required value={v.host} onChange={set("host")} error={err.fields.host} /></div>
          <TextField label="پورت" type="number" ltr required min={1} max={65535} value={v.port} onChange={set("port")} error={err.fields.port} />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <TextField label="مدل" ltr value={v.model} onChange={set("model")} />
          <TextField label="سریال" ltr value={v.serial} onChange={set("serial")} error={err.fields.serial} />
          <TextField label="نام کاربری دستگاه" ltr autoComplete="off" value={v.username} onChange={set("username")} />
          <TextField label="رمز دستگاه" type="password" ltr autoComplete="new-password" value={v.password} onChange={set("password")} hint={device ? "خالی = بدون تغییر" : undefined} />
        </div>
        <div className="flex justify-end gap-2"><Button variant="secondary" onClick={onClose}>انصراف</Button><Button type="submit" busy={busy}>ذخیره</Button></div>
      </form>
    </Modal>
  );
}
