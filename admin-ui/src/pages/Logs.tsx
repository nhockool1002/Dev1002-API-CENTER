import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { AuditLogRow, RequestLogRow } from "../lib/types";
import { Button, Card, ErrorBanner, Input } from "../components/ui";

// SCR-07: Nhật ký & Tra cứu Lỗi — Request Logs (4xx/5xx) + Admin Audit Logs (chỉ đọc).
export default function Logs() {
  const { user } = useAuth();
  const [tab, setTab] = useState<"requests" | "audit">("requests");

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-800">Nhật ký & Tra cứu Lỗi</h1>
        <p className="text-sm text-slate-500">Tra cứu request lỗi theo request_id/app_code/error_code và lịch sử kiểm toán quản trị.</p>
      </div>

      <div className="flex gap-2 border-b border-slate-200">
        <button
          className={`border-b-2 px-3 py-2 text-sm font-medium ${tab === "requests" ? "border-brand-600 text-brand-700" : "border-transparent text-slate-500"}`}
          onClick={() => setTab("requests")}
        >
          Request Lỗi
        </button>
        {user?.role === "super_admin" && (
          <button
            className={`border-b-2 px-3 py-2 text-sm font-medium ${tab === "audit" ? "border-brand-600 text-brand-700" : "border-transparent text-slate-500"}`}
            onClick={() => setTab("audit")}
          >
            Audit Log Quản trị
          </button>
        )}
      </div>

      {tab === "requests" ? <RequestLogsPanel /> : <AuditLogsPanel />}
    </div>
  );
}

function RequestLogsPanel() {
  const [requestId, setRequestId] = useState("");
  const [appCode, setAppCode] = useState("");
  const [errorCode, setErrorCode] = useState("");
  const [rows, setRows] = useState<RequestLogRow[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  const search = async () => {
    setLoading(true);
    setError(null);
    const params = new URLSearchParams();
    if (requestId) params.set("request_id", requestId);
    if (appCode) params.set("app_code", appCode);
    if (errorCode) params.set("error_code", errorCode);
    try {
      const data = await api.get<RequestLogRow[]>(`/admin/logs/requests?${params.toString()}`);
      setRows(data);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể tải nhật ký.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="space-y-3">
      <Card>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-4">
          <Input placeholder="request_id" value={requestId} onChange={(e) => setRequestId(e.target.value)} />
          <Input placeholder="app_code" value={appCode} onChange={(e) => setAppCode(e.target.value)} />
          <Input placeholder="error_code (VD: SIG_VERIFICATION_FAILED)" value={errorCode} onChange={(e) => setErrorCode(e.target.value)} />
          <Button disabled={loading} onClick={search}>
            {loading ? "Đang tìm..." : "Tra cứu"}
          </Button>
        </div>
      </Card>

      <ErrorBanner message={error} />

      <Card>
        <table className="w-full text-xs">
          <thead>
            <tr className="border-b border-slate-100 text-left text-slate-500">
              <th className="py-2 font-medium">Thời gian</th>
              <th className="py-2 font-medium">App</th>
              <th className="py-2 font-medium">Endpoint</th>
              <th className="py-2 font-medium">HTTP</th>
              <th className="py-2 font-medium">Mã lỗi</th>
              <th className="py-2 font-medium">Thông báo</th>
              <th className="py-2 font-medium">request_id</th>
              <th className="py-2 font-medium">IP</th>
            </tr>
          </thead>
          <tbody>
            {rows?.map((r) => (
              <tr key={r.id} className="border-b border-slate-50">
                <td className="py-2 whitespace-nowrap">{new Date(r.created_at).toLocaleString("vi-VN")}</td>
                <td className="py-2 font-mono">{r.app_code}</td>
                <td className="py-2 font-mono">{r.endpoint_code}</td>
                <td className="py-2">
                  {r.http_method} {r.http_status}
                </td>
                <td className="py-2 font-mono text-rose-600">{r.error_code}</td>
                <td className="py-2">{r.message}</td>
                <td className="py-2 font-mono text-slate-400">{r.request_id}</td>
                <td className="py-2">{r.client_ip}</td>
              </tr>
            ))}
            {rows && rows.length === 0 && (
              <tr>
                <td colSpan={8} className="py-6 text-center text-slate-400">
                  Không có dữ liệu phù hợp.
                </td>
              </tr>
            )}
            {!rows && (
              <tr>
                <td colSpan={8} className="py-6 text-center text-slate-400">
                  Nhập điều kiện và nhấn Tra cứu.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Card>
    </div>
  );
}

function AuditLogsPanel() {
  const [rows, setRows] = useState<AuditLogRow[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = () => {
    api
      .get<AuditLogRow[]>("/admin/logs/audit")
      .then(setRows)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải Audit Log."));
  };

  useEffect(load, []);

  return (
    <div className="space-y-3">
      <ErrorBanner message={error} />
      <Card>
        <table className="w-full text-xs">
          <thead>
            <tr className="border-b border-slate-100 text-left text-slate-500">
              <th className="py-2 font-medium">Thời gian</th>
              <th className="py-2 font-medium">Admin</th>
              <th className="py-2 font-medium">Hành động</th>
              <th className="py-2 font-medium">App</th>
              <th className="py-2 font-medium">Chi tiết</th>
            </tr>
          </thead>
          <tbody>
            {rows?.map((r) => (
              <tr key={r.id} className="border-b border-slate-50 align-top">
                <td className="py-2 whitespace-nowrap">{new Date(r.created_at).toLocaleString("vi-VN")}</td>
                <td className="py-2">{r.admin_email}</td>
                <td className="py-2 font-mono text-brand-700">{r.action}</td>
                <td className="py-2 font-mono">{r.target_app_code}</td>
                <td className="py-2 font-mono text-slate-400">{JSON.stringify(r.payload)}</td>
              </tr>
            ))}
            {rows && rows.length === 0 && (
              <tr>
                <td colSpan={5} className="py-6 text-center text-slate-400">
                  Chưa có hoạt động nào được ghi nhận.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Card>
    </div>
  );
}
