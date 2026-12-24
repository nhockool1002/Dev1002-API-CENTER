import { Suspense, lazy } from "react";
import { Navigate, Route, Routes } from "react-router-dom";
import Layout from "./components/Layout";
import LicensePanel from "./components/LicensePanel";
import ProtectedRoute from "./components/ProtectedRoute";
import { StatCardSkeleton, TableSkeleton } from "./components/Skeleton";
import { ToastProvider } from "./components/Toast";
import { AuthProvider } from "./lib/auth";
import Apps from "./pages/Apps";
import DataBrowser from "./pages/DataBrowser";
import Endpoints from "./pages/Endpoints";
import Login from "./pages/Login";
import Logs from "./pages/Logs";
import ManageGameCongThanh from "./pages/ManageGameCongThanh";
import ManageMotobrawl from "./pages/ManageMotobrawl";
import Security from "./pages/Security";
import Simulator from "./pages/Simulator";
import Storage from "./pages/Storage";

// Tách riêng chunk vì Overview dùng recharts (thư viện vẽ biểu đồ khá nặng),
// tránh làm phình bundle chính dùng chung cho mọi trang khác.
const Overview = lazy(() => import("./pages/Overview"));

function OverviewSkeleton() {
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
        {Array.from({ length: 4 }).map((_, i) => (
          <StatCardSkeleton key={i} />
        ))}
      </div>
      <div className="glass rounded-2xl border border-border bg-surface/80 p-4 shadow-lg shadow-black/20">
        <TableSkeleton rows={4} cols={4} />
      </div>
    </div>
  );
}

export default function App() {
  return (
    <ToastProvider>
      <AuthProvider>
        <Routes>
          <Route path="/login" element={<Login />} />
          <Route
            element={
              <ProtectedRoute>
                <Layout />
              </ProtectedRoute>
            }
          >
            <Route
              path="/overview"
              element={
                <Suspense fallback={<OverviewSkeleton />}>
                  <Overview />
                </Suspense>
              }
            />
            <Route path="/apps" element={<Apps />} />
            <Route path="/apps/:appCode/endpoints" element={<Endpoints />} />
            <Route path="/apps/:appCode/security" element={<Security />} />
            <Route path="/apps/:appCode/data" element={<DataBrowser />} />
            <Route path="/apps/:appCode/license" element={<LicensePanel />} />
            <Route path="/apps/:appCode/manage" element={<ManageMotobrawl />} />
            <Route path="/apps/gamecongthanh/manage" element={<ManageGameCongThanh />} />
            <Route path="/tools/simulator" element={<Simulator />} />
            <Route path="/logs" element={<Logs />} />
            <Route path="/settings/storage" element={<Storage />} />
          </Route>
          <Route path="*" element={<Navigate to="/overview" replace />} />
        </Routes>
      </AuthProvider>
    </ToastProvider>
  );
}
