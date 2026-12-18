"use client";
import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { api, onTokenRefreshed, refreshSession, setAccessToken, setSessionLostHandler, unwrap, type Schemas } from "@/api/client";
import { hasPerm } from "./permissions";

type User = Schemas["UserInfo"];
interface AuthState {
  user: User | null;
  loading: boolean;
  login(email: string, password: string): Promise<void>;
  logout(): Promise<void>;
  can(perm: string): boolean;
}

const Ctx = createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    setSessionLostHandler(() => { setAccessToken(null); setUser(null); });
    const off = onTokenRefreshed((t) => setUser(t.user ?? null));
    // Restore the session from the refresh cookie after a reload.
    refreshSession().finally(() => setLoading(false));
    return off;
  }, []);

  const login = useCallback(async (email: string, password: string) => {
    const t = await unwrap(api.POST("/auth/login", { body: { email, password } }));
    setAccessToken(t.access_token ?? null);
    setUser(t.user ?? null);
  }, []);

  const logout = useCallback(async () => {
    await api.POST("/auth/logout").catch(() => undefined);
    setAccessToken(null);
    setUser(null);
  }, []);

  const value = useMemo<AuthState>(
    () => ({ user, loading, login, logout, can: (p) => hasPerm(user?.permissions, p) }),
    [user, loading, login, logout],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useAuth(): AuthState {
  const v = useContext(Ctx);
  if (!v) throw new Error("useAuth outside AuthProvider");
  return v;
}
