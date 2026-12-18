"use client";
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "@/api/client";
import { errorText } from "./fa";

export interface Query<T> { data: T | undefined; error: string | null; loading: boolean; reload(): void }

/** Runs `fn` on mount and whenever `deps` change; stale answers are ignored. */
export function useQuery<T>(fn: () => Promise<T>, deps: unknown[]): Query<T> {
  const [data, setData] = useState<T>();
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [tick, setTick] = useState(0);
  const seq = useRef(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;

  useEffect(() => {
    const my = ++seq.current;
    setLoading(true);
    fnRef.current().then(
      (d) => { if (my === seq.current) { setData(d); setError(null); setLoading(false); } },
      (e) => { if (my === seq.current) { setError(messageOf(e)); setLoading(false); } },
    );
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);

  return { data, error, loading, reload: useCallback(() => setTick((t) => t + 1), []) };
}

export function messageOf(e: unknown): string {
  if (e instanceof ApiError) return errorText(e.code, e.message);
  return "ارتباط با سرور برقرار نشد.";
}

/** Debounces a fast-changing value (search boxes). */
export function useDebounced<T>(v: T, ms = 300): T {
  const [d, setD] = useState(v);
  useEffect(() => { const t = setTimeout(() => setD(v), ms); return () => clearTimeout(t); }, [v, ms]);
  return d;
}
