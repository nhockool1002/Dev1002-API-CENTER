import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, clearToken, setToken, SESSION_EXPIRED_EVENT } from "./api";
import type { AdminUser, LoginResponse } from "./types";

const USER_KEY = "dev1002_admin_user";

interface AuthContextValue {
  user: AdminUser | null;
  login: (email: string, password: string, otp: string) => Promise<void>;
  logout: () => void;
  canAccessApp: (appCode: string) => boolean;
  isReadOnly: boolean;
}

const AuthContext = createContext<AuthContextValue | null>(null);

function loadStoredUser(): AdminUser | null {
  const raw = localStorage.getItem(USER_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as AdminUser;
  } catch {
    return null;
  }
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<AdminUser | null>(() => loadStoredUser());

  useEffect(() => {
    const handleExpired = () => {
      localStorage.removeItem(USER_KEY);
      setUser(null);
    };
    window.addEventListener(SESSION_EXPIRED_EVENT, handleExpired);
    return () => window.removeEventListener(SESSION_EXPIRED_EVENT, handleExpired);
  }, []);

  const login = async (email: string, password: string, otp: string) => {
    const result = await api.post<LoginResponse>("/admin/auth/login", { email, password, otp });
    setToken(result.access_token);
    localStorage.setItem(USER_KEY, JSON.stringify(result.user));
    setUser(result.user);
  };

  const logout = () => {
    clearToken();
    localStorage.removeItem(USER_KEY);
    setUser(null);
  };

  const value = useMemo<AuthContextValue>(() => {
    const canAccessApp = (appCode: string) => {
      if (!user) return false;
      if (user.role === "super_admin") return true;
      return (user.assigned_apps ?? []).includes(appCode);
    };
    return { user, login, logout, canAccessApp, isReadOnly: user?.role === "developer" };
  }, [user]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within AuthProvider");
  return ctx;
}
