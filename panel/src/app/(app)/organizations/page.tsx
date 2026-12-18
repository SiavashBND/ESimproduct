"use client";
import { useState } from "react";
import { api, unwrap, type Schemas } from "@/api/client";
import { Can } from "@/components/shell";
import { Alert, Button, Card, Modal, PageHeader, Pagination, SearchBox, Table, TextField, useToast } from "@/components/ui";
import { dateOnly } from "@/lib/fa";
import { formErrors } from "@/lib/form";
import { useDebounced, useQuery } from "@/lib/hooks";

type Org = Schemas["Organization"];
const LIMIT = 20;

export default function OrganizationsPage() {
  const [search, setSearch] = useState("");
  const [offset, setOffset] = useState(0);
  const [edit, setEdit] = useState<Org | "new" | null>(null);
  const q = useDebounced(search);
  const list = useQuery(() => unwrap(api.GET("/organizations", { params: { query: { limit: LIMIT, offset, q: q || undefined } } })), [q, offset]);

  return (
    <>
      <PageHeader title="سازمان‌ها" subtitle="سازمان‌هایی که حساب‌های ایمیل به آن‌ها تعلق دارد"
        actions={<Can perm="organizations:write"><Button onClick={() => setEdit("new")}>+ سازمان جدید</Button></Can>} />
      <Card>
        <div className="mb-3"><SearchBox placeholder="جستجوی نام…" value={search} onChange={(e) => { setSearch(e.target.value); setOffset(0); }} /></div>
        {list.error && <Alert>{list.error}</Alert>}
        <Table rows={list.data?.items} loading={list.loading} rowKey={(o) => o.id ?? ""}
          onRow={(o) => setEdit(o)}
          cols={[{ header: "نام", cell: (o) => o.name }, { header: "دامنه", cell: (o) => <span className="ltr">{o.domain || "—"}</span> }, { header: "تاریخ ایجاد", cell: (o) => dateOnly(o.created_at) }]} />
        {list.data && <Pagination total={list.data.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />}
      </Card>
      {edit && <OrgForm org={edit === "new" ? null : edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); list.reload(); }} />}
    </>
  );
}

function OrgForm({ org, onClose, onSaved }: { org: Org | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [name, setName] = useState(org?.name ?? "");
  const [domain, setDomain] = useState(org?.domain ?? "");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<ReturnType<typeof formErrors>>({ fields: {}, message: "" });

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const body = { name: name.trim(), domain: domain.trim().toLowerCase() };
      if (org) await unwrap(api.PATCH("/organizations/{id}", { params: { path: { id: org.id! } }, body }));
      else await unwrap(api.POST("/organizations", { body }));
      toast("ذخیره شد.");
      onSaved();
    } catch (x) {
      setErr(formErrors(x));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal title={org ? "ویرایش سازمان" : "سازمان جدید"} onClose={onClose}>
      <form onSubmit={save} className="space-y-3">
        {err.message && <Alert>{err.message}</Alert>}
        <TextField label="نام" required value={name} onChange={(e) => setName(e.target.value)} error={err.fields.name} />
        <TextField label="دامنه" ltr value={domain} onChange={(e) => setDomain(e.target.value)} error={err.fields.domain} hint="مثلاً example.com (اختیاری)" />
        <div className="flex justify-end gap-2"><Button variant="secondary" onClick={onClose}>انصراف</Button><Button type="submit" busy={busy}>ذخیره</Button></div>
      </form>
    </Modal>
  );
}
