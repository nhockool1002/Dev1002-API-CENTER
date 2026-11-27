import type { ReactNode } from "react";
import { Navigate } from "react-router-dom";
import { getToken } from "../lib/api";
import { useAuth } from "../lib/auth";

export default function ProtectedRoute({ children }: { children: ReactNode }) {
  const { user } = useAuth();
  if (!user || !getToken()) {
    return <Navigate to="/login" replace />;
  }
  return <>{children}</>;
}
