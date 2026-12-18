"use client";
import { useState } from "react";
import { api, unwrap } from "@/api/client";
import { Alert, Badge, Card, Modal, PageHeader, Pagination, SearchBox, Select, Table, Tabs } from "@/components/ui";
import { useAuth } from "@/lib/auth";
import { dateTime, label, num } from "@/lib/fa";
import { useDebounced, useQuery } from "@/lib/hooks";

const LIMIT = 25;
type Tab = "audit" | "operations" | "requests";

export default function LogsPage() {
  const { can } = useAuth();
  const [tab, setTab] = useState<Tab>("audit");
  return (
    <>
      <PageHeader title="گزارش‌ها و لاگ‌ها" subtitle="فعالیت کاربران، عملیات سیستم و درخواست‌های API" />
      <Tabs value={tab} onChange={setTab} tabs={[{ key: "audit", label: "فعالیت کاربران (Audit)" }, ...(can("operations:read") ? [{ key: "operations" as const, label: "عملیات سیستم" }] : []), { key: "requests", label: "درخواست‌های API" }]} />
      {tab === "audit" && <AuditTab />}
      {tab === "operations" && <OperationsTab />}
      {tab === "requests" && <RequestsTab />}
    </>
  );
}

function AuditTab() {
  const [action, setAction] = useState("");
  const [entity, setEntity] = useState("");
  const [offset, setOffset] = useState(0);
  const [open, setOpen] = useState<unknown>(null);
  const a = useDebounced(action);
  const list = useQuery(() => unwrap(api.GET("/logs/audit", { params: { query: { limit: LIMIT, offset, action: a || undefined, entity: entity || undefined } } })), [a, entity, offset]);
  return (
    <Card>
      <div className="mb-3 flex flex-wrap gap-2">
        <SearchBox placeholder="عملیات (مثلاً user.create)" dir="ltr" value={action} onChange={(e) => { setAction(e.target.value); setOffset(0); }} />
        <Select aria-label="موجودیت" value={entity} onChange={(e) => { setEntity(e.target.value); setOffset(0); }}>
          <option value="">همه موجودیت‌ها</option>
          {["user", "device", "line", "operator", "esim_profile", "email_account", "organization", "api_client"].map((x) => <option key={x} value={x}>{x}</option>)}
        </Select>
      </div>
      {list.error && <Alert>{list.error}</Alert>}
      <Table rows={list.data?.items} loading={list.loading} rowKey={(e) => String(e.id)} onRow={(e) => setOpen(e)}
        cols={[
          { header: "زمان", cell: (e) => dateTime(e.created_at) },
          { header: "عملیات", cell: (e) => <span className="ltr font-mono text-xs">{e.action}</span> },
          { header: "موجودیت", cell: (e) => <span className="ltr text-xs">{e.entity}</span> },
          { header: "عامل", cell: (e) => <Badge>{e.actor_type}</Badge> },
          { header: "IP", cell: (e) => <span className="ltr text-xs">{e.ip}</span> },
        ]} />
      {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      {open != null && <Modal title="جزئیات رویداد" onClose={() => setOpen(null)} wide><pre dir="ltr" className="max-h-96 overflow-auto rounded bg-slate-900 p-3 text-xs text-slate-100">{JSON.stringify(open, null, 2)}</pre></Modal>}
    </Card>
  );
}

function OperationsTab() {
  const [status, setStatus] = useState("");
  const [offset, setOffset] = useState(0);
  const list = useQuery(() => unwrap(api.GET("/operations", { params: { query: { limit: LIMIT, offset, status: (status || undefined) as "failed" | undefined } } })), [status, offset]);
  return (
    <Card>
      <div className="mb-3"><Select aria-label="وضعیت" value={status} onChange={(e) => { setStatus(e.target.value); setOffset(0); }}>
        <option value="">همه وضعیت‌ها</option>{["succeeded", "failed", "running", "pending"].map((s) => <option key={s} value={s}>{label("opStatus", s)[0]}</option>)}
      </Select></div>
      {list.error && <Alert>{list.error}</Alert>}
      <Table rows={list.data?.items} loading={list.loading} rowKey={(o) => o.id ?? ""}
        cols={[
          { header: "زمان", cell: (o) => dateTime(o.created_at) },
          { header: "نوع", cell: (o) => <span className="ltr font-mono text-xs">{o.kind}</span> },
          { header: "هدف", cell: (o) => <span className="ltr text-xs">{o.target}</span> },
          { header: "وضعیت", cell: (o) => <Badge tone={label("opStatus", o.status)[1]}>{label("opStatus", o.status)[0]}</Badge> },
          { header: "خطا", cell: (o) => <span className="text-xs text-red-600">{o.error}</span> },
        ]} />
      {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
    </Card>
  );
}

function RequestsTab() {
  const [errorsOnly, setErrorsOnly] = useState(false);
  const [offset, setOffset] = useState(0);
  const list = useQuery(() => unwrap(api.GET("/logs/requests", { params: { query: { limit: LIMIT, offset, status_min: errorsOnly ? 400 : undefined } } })), [errorsOnly, offset]);
  return (
    <Card>
      <label className="mb-3 flex items-center gap-2 text-sm"><input type="checkbox" checked={errorsOnly} onChange={(e) => { setErrorsOnly(e.target.checked); setOffset(0); }} />فقط خطاها (کد ۴۰۰ و بالاتر)</label>
      {list.error && <Alert>{list.error}</Alert>}
      <Table rows={list.data?.items} loading={list.loading} rowKey={(r) => String(r.id)}
        cols={[
          { header: "زمان", cell: (r) => dateTime(r.created_at) },
          { header: "متد", cell: (r) => <span className="ltr font-mono text-xs">{r.method}</span> },
          { header: "مسیر", cell: (r) => <span className="ltr font-mono text-xs">{r.path}</span> },
          { header: "کد", cell: (r) => <Badge tone={(r.status ?? 0) >= 500 ? "red" : (r.status ?? 0) >= 400 ? "amber" : "green"}>{num(r.status)}</Badge> },
          { header: "زمان پاسخ", cell: (r) => `${num(r.latency_ms)} ms` },
          { header: "عامل", cell: (r) => <Badge>{r.actor_type}</Badge> },
        ]} />
      {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
    </Card>
  );
}
