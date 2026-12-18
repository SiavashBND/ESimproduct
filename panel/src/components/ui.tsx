"use client";
import { createContext, useCallback, useContext, useEffect, useId, useState } from "react";
import type { Tone } from "@/lib/fa";
import { num } from "@/lib/fa";

const cx = (...a: (string | false | undefined)[]) => a.filter(Boolean).join(" ");

/* ---------- buttons & fields ---------- */
type BtnProps = React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" | "danger" | "ghost"; busy?: boolean };
export function Button({ variant = "primary", busy, className, children, disabled, ...p }: BtnProps) {
  const base = "inline-flex items-center justify-center gap-1 rounded-lg px-3 py-2 text-sm font-medium transition disabled:opacity-50 disabled:cursor-not-allowed";
  const v = {
    primary: "bg-brand-600 text-white hover:bg-brand-700",
    secondary: "border border-slate-300 bg-white text-slate-700 hover:bg-slate-50",
    danger: "bg-red-600 text-white hover:bg-red-700",
    ghost: "text-slate-600 hover:bg-slate-100",
  }[variant];
  return (
    <button type="button" {...p} disabled={disabled || busy} className={cx(base, v, className)}>
      {busy && <span className="h-3 w-3 animate-spin rounded-full border-2 border-current border-t-transparent" />}
      {children}
    </button>
  );
}

const inputCls = "w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-100 disabled:bg-slate-100";

export function Field({ label, error, hint, children }: { label: string; error?: string; hint?: string; children: (id: string) => React.ReactNode }) {
  const id = useId();
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="block text-sm font-medium text-slate-700">{label}</label>
      {children(id)}
      {hint && !error && <p className="text-xs text-slate-500">{hint}</p>}
      {error && <p className="text-xs text-red-600" role="alert">{error}</p>}
    </div>
  );
}

export function TextField({ label, error, hint, ltr, ...p }: React.InputHTMLAttributes<HTMLInputElement> & { label: string; error?: string; hint?: string; ltr?: boolean }) {
  return <Field label={label} error={error} hint={hint}>{(id) => <input id={id} {...p} className={cx(inputCls, ltr && "ltr")} />}</Field>;
}

export function SelectField({ label, error, children, ...p }: React.SelectHTMLAttributes<HTMLSelectElement> & { label: string; error?: string }) {
  return <Field label={label} error={error}>{(id) => <select id={id} {...p} className={inputCls}>{children}</select>}</Field>;
}

export function SearchBox(p: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input type="search" {...p} className={cx(inputCls, "max-w-xs")} />;
}

export function Select(p: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return <select {...p} className={cx(inputCls, "w-auto")} />;
}

/* ---------- display ---------- */
const tones: Record<Tone, string> = {
  green: "bg-emerald-50 text-emerald-700 ring-emerald-200",
  red: "bg-red-50 text-red-700 ring-red-200",
  amber: "bg-amber-50 text-amber-700 ring-amber-200",
  slate: "bg-slate-100 text-slate-600 ring-slate-200",
  blue: "bg-blue-50 text-blue-700 ring-blue-200",
};
export function Badge({ children, tone = "slate" }: { children: React.ReactNode; tone?: Tone }) {
  return <span className={cx("inline-block whitespace-nowrap rounded-full px-2 py-0.5 text-xs ring-1", tones[tone])}>{children}</span>;
}

export function Card({ title, actions, children, className }: { title?: string; actions?: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <section className={cx("rounded-xl border border-slate-200 bg-white shadow-sm", className)}>
      {(title || actions) && (
        <header className="flex items-center justify-between gap-2 border-b border-slate-100 px-4 py-3">
          <h2 className="text-sm font-semibold text-slate-700">{title}</h2>
          <div className="flex gap-2">{actions}</div>
        </header>
      )}
      <div className="p-4">{children}</div>
    </section>
  );
}

export function PageHeader({ title, subtitle, actions }: { title: string; subtitle?: string; actions?: React.ReactNode }) {
  return (
    <div className="mb-5 flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 className="text-xl font-bold text-slate-900">{title}</h1>
        {subtitle && <p className="mt-1 text-sm text-slate-500">{subtitle}</p>}
      </div>
      <div className="flex flex-wrap gap-2">{actions}</div>
    </div>
  );
}

export function Stat({ title, value, hint, tone }: { title: string; value: React.ReactNode; hint?: string; tone?: Tone }) {
  return (
    <div className="rounded-xl border border-slate-200 bg-white p-4 shadow-sm">
      <div className="text-sm text-slate-500">{title}</div>
      <div className={cx("mt-1 text-2xl font-bold", tone === "red" ? "text-red-600" : tone === "amber" ? "text-amber-600" : "text-slate-900")}>{value}</div>
      {hint && <div className="mt-1 text-xs text-slate-500">{hint}</div>}
    </div>
  );
}

export function Alert({ tone = "red", children }: { tone?: "red" | "amber" | "green" | "blue"; children: React.ReactNode }) {
  const t = { red: "bg-red-50 text-red-800 border-red-200", amber: "bg-amber-50 text-amber-800 border-amber-200", green: "bg-emerald-50 text-emerald-800 border-emerald-200", blue: "bg-blue-50 text-blue-800 border-blue-200" }[tone];
  return <div role="alert" className={cx("rounded-lg border px-3 py-2 text-sm", t)}>{children}</div>;
}

export function Spinner() {
  return <div className="flex justify-center p-8"><span className="h-6 w-6 animate-spin rounded-full border-2 border-brand-500 border-t-transparent" aria-label="در حال بارگذاری" /></div>;
}

export function Empty({ children = "موردی یافت نشد." }: { children?: React.ReactNode }) {
  return <div className="p-8 text-center text-sm text-slate-500">{children}</div>;
}

/* ---------- table ---------- */
export interface Column<T> { header: string; cell: (row: T) => React.ReactNode; className?: string }

export function Table<T>({ rows, cols, rowKey, loading, onRow }: { rows: T[] | undefined; cols: Column<T>[]; rowKey: (r: T) => string; loading?: boolean; onRow?: (r: T) => void }) {
  if (!rows) return loading ? <Spinner /> : null;
  return (
    <div className={cx("overflow-x-auto", loading && "opacity-60")}>
      <table className="w-full text-right text-sm">
        <thead className="border-b border-slate-200 bg-slate-50 text-xs text-slate-500">
          <tr>{cols.map((c) => <th key={c.header} className={cx("px-3 py-2 font-medium", c.className)}>{c.header}</th>)}</tr>
        </thead>
        <tbody className="divide-y divide-slate-100">
          {rows.map((r) => (
            <tr key={rowKey(r)} onClick={onRow ? () => onRow(r) : undefined} className={cx(onRow && "cursor-pointer", "hover:bg-slate-50")}>
              {cols.map((c) => <td key={c.header} className={cx("px-3 py-2 align-middle", c.className)}>{c.cell(r)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
      {rows.length === 0 && <Empty />}
    </div>
  );
}

export function Pagination({ total, limit, offset, onChange }: { total: number; limit: number; offset: number; onChange: (offset: number) => void }) {
  if (total <= limit) return total > 0 ? <div className="px-3 py-2 text-xs text-slate-500">{num(total)} مورد</div> : null;
  const page = Math.floor(offset / limit) + 1;
  const pages = Math.ceil(total / limit);
  return (
    <div className="flex items-center justify-between border-t border-slate-100 px-3 py-2 text-sm">
      <span className="text-xs text-slate-500">{num(total)} مورد — صفحه {num(page)} از {num(pages)}</span>
      <div className="flex gap-2">
        <Button variant="secondary" disabled={page <= 1} onClick={() => onChange(offset - limit)}>قبلی</Button>
        <Button variant="secondary" disabled={page >= pages} onClick={() => onChange(offset + limit)}>بعدی</Button>
      </div>
    </div>
  );
}

/* ---------- modal ---------- */
export function Modal({ title, onClose, children, wide }: { title: string; onClose: () => void; children: React.ReactNode; wide?: boolean }) {
  useEffect(() => {
    const h = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [onClose]);
  return (
    <div className="fixed inset-0 z-40 flex items-start justify-center overflow-y-auto bg-slate-900/40 p-4" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div role="dialog" aria-modal="true" aria-label={title} className={cx("mt-10 w-full rounded-xl bg-white shadow-xl", wide ? "max-w-3xl" : "max-w-lg")}>
        <header className="flex items-center justify-between border-b border-slate-100 px-4 py-3">
          <h2 className="font-semibold">{title}</h2>
          <button aria-label="بستن" onClick={onClose} className="rounded p-1 text-slate-500 hover:bg-slate-100">✕</button>
        </header>
        <div className="p-4">{children}</div>
      </div>
    </div>
  );
}

export function Confirm({ title, message, confirmLabel = "تأیید", danger, onConfirm, onClose }: { title: string; message: string; confirmLabel?: string; danger?: boolean; onConfirm: () => Promise<void> | void; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  return (
    <Modal title={title} onClose={onClose}>
      <p className="mb-4 text-sm text-slate-600">{message}</p>
      <div className="flex justify-end gap-2">
        <Button variant="secondary" onClick={onClose}>انصراف</Button>
        <Button variant={danger ? "danger" : "primary"} busy={busy} onClick={async () => { setBusy(true); try { await onConfirm(); } finally { setBusy(false); onClose(); } }}>{confirmLabel}</Button>
      </div>
    </Modal>
  );
}

export function Tabs<T extends string>({ tabs, value, onChange }: { tabs: { key: T; label: string }[]; value: T; onChange: (k: T) => void }) {
  return (
    <div role="tablist" className="mb-4 flex gap-1 border-b border-slate-200">
      {tabs.map((t) => (
        <button key={t.key} role="tab" aria-selected={value === t.key} onClick={() => onChange(t.key)}
          className={cx("-mb-px border-b-2 px-4 py-2 text-sm", value === t.key ? "border-brand-600 font-semibold text-brand-700" : "border-transparent text-slate-500 hover:text-slate-700")}>
          {t.label}
        </button>
      ))}
    </div>
  );
}

/* ---------- toasts ---------- */
interface Toast { id: number; tone: "green" | "red"; text: string }
const ToastCtx = createContext<(text: string, tone?: "green" | "red") => void>(() => {});
export const useToast = () => useContext(ToastCtx);

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<Toast[]>([]);
  const push = useCallback((text: string, tone: "green" | "red" = "green") => {
    const id = Date.now() + Math.random();
    setItems((l) => [...l, { id, tone, text }]);
    setTimeout(() => setItems((l) => l.filter((t) => t.id !== id)), 5000);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="fixed bottom-4 left-4 z-50 flex flex-col gap-2" aria-live="polite">
        {items.map((t) => (
          <div key={t.id} className={cx("rounded-lg px-4 py-2 text-sm text-white shadow-lg", t.tone === "green" ? "bg-emerald-600" : "bg-red-600")}>{t.text}</div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}
