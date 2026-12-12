import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError, triggerDownload } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { EndpointDetail, EndpointRow } from "../lib/types";
import { Button, Card, ErrorBanner, Input, Modal } from "../components/ui";
import { CardSkeleton, TableSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";
import ExportModal from "../components/ExportModal";
import StorageFilesPanel from "../components/StorageFilesPanel";

// SCR-04: Quản lý API Workspace — danh sách Endpoints (khai báo sẵn trong code của từng
// ứng dụng, tự đồng bộ lúc server khởi động), bật/tắt nhanh, và Export API Documents.
export default function Endpoints() {
  const { appCode = "" } = useParams();
  const { isReadOnly } = useAuth();
  const toast = useToast();
  const [rows, setRows] = useState<EndpointRow[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [viewing, setViewing] = useState<string | null>(null);
  const [exportTarget, setExportTarget] = useState<{ endpointCode?: string } | null>(null);

  const load = () => {
    api
      .get<EndpointRow[]>(`/admin/apps/${appCode}/endpoints`)
      .then(setRows)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách API."));
  };

  useEffect(load, [appCode]);

  const toggle = async (endpointCode: string, field: "is_enabled" | "maintenance", value: boolean) => {
    try {
      await api.patch(`/admin/apps/${appCode}/endpoints/${endpointCode}/toggle`, { [field]: value });
      toast.success(field === "is_enabled" ? (value ? "Đã bật Endpoint." : "Đã tắt Endpoint.") : value ? "Đã bật bảo trì riêng." : "Đã tắt bảo trì riêng.");
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật trạng thái."));
    }
  };

  const filtered = (rows ?? []).filter(
    (r) => r.endpoint_code.toLowerCase().includes(search.toLowerCase()) || r.route_path.toLowerCase().includes(search.toLowerCase()),
  );

  const downloadOrderFormat = async () => {
    try {
      const { blob, filename } = await api.downloadGet(`/admin/apps/${appCode}/order-format`);
      triggerDownload(blob, filename);
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể tải Order Format."));
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <h1 className="text-lg font-semibold text-slate-100">
            Workspace: {appCode} <span className="font-mono text-sm text-slate-500">(app_code: {appCode})</span>
          </h1>
          <p className="text-sm text-slate-400">
            Danh sách API Endpoints khai báo trong code của ứng dụng này — xuất hiện tự động, không khai báo thủ công.
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" onClick={downloadOrderFormat}>
            Tải Order Format API Mới
          </Button>
          <Button variant="secondary" onClick={() => setExportTarget({})}>
            Export Toàn Bộ Workspace
          </Button>
        </div>
      </div>

      <ErrorBanner message={error} />

      <Card>
        <div className="mb-3">
          <Input placeholder="Tìm kiếm API (Mã, Path)..." value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        {rows === null ? (
          <TableSkeleton rows={6} cols={6} />
        ) : (
        <div className="overflow-x-auto">
        <table className="w-full min-w-[760px] text-sm">
          <thead>
            <tr className="border-b border-white/5 text-left text-xs text-slate-400">
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Mã API</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Method</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Đường dẫn Endpoint</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Auth Level</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Trạng thái</th>
              <th className="py-2 font-medium whitespace-nowrap">Hành động</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((r) => (
              <tr key={r.endpoint_code} className="border-b border-white/5 align-top">
                <td className="py-2 pr-4 font-mono text-xs font-semibold">{r.endpoint_code}</td>
                <td className="py-2 pr-4">
                  <span className="rounded bg-white/10 px-1.5 py-0.5 font-mono text-xs">{r.http_method}</span>
                </td>
                <td className="py-2 pr-4">
                  <div className="font-mono text-xs">
                    /api/v1/{appCode}
                    {r.route_path}
                  </div>
                  <div className="text-xs text-slate-500">{r.description}</div>
                  {(r.raw_body || r.raw_response) && (
                    <span className="mt-1 inline-block rounded bg-indigo-500/15 px-1.5 py-0.5 text-[10px] font-medium text-indigo-400">
                      {r.raw_body && r.raw_response ? "Binary Request/Response" : r.raw_body ? "Binary Request" : "Binary Response"}
                    </span>
                  )}
                </td>
                <td className="py-2 pr-4 text-xs">{r.auth_level === "APP_SIGN_USER_JWT" ? "App Sign + User JWT" : "App Sign"}</td>
                <td className="py-2 pr-4">
                  <label className="flex items-center gap-1.5 text-xs">
                    <input
                      type="checkbox"
                      className="accent-brand-600"
                      checked={r.is_enabled}
                      disabled={isReadOnly}
                      onChange={(e) => toggle(r.endpoint_code, "is_enabled", e.target.checked)}
                    />
                    {r.is_enabled ? "BẬT (ON)" : "TẮT (OFF)"}
                  </label>
                  <label className="mt-1 flex items-center gap-1.5 text-xs text-amber-400">
                    <input
                      type="checkbox"
                      className="accent-brand-600"
                      checked={r.maintenance}
                      disabled={isReadOnly}
                      onChange={(e) => toggle(r.endpoint_code, "maintenance", e.target.checked)}
                    />
                    Bảo trì riêng
                  </label>
                </td>
                <td className="py-2">
                  <div className="flex flex-col items-start gap-1 text-xs font-medium">
                    <button className="text-brand-600 hover:underline" onClick={() => setViewing(r.endpoint_code)}>
                      Xem chi tiết
                    </button>
                    <button className="text-brand-600 hover:underline" onClick={() => setExportTarget({ endpointCode: r.endpoint_code })}>
                      Export API Doc
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {filtered.length === 0 && (
              <tr>
                <td colSpan={6} className="py-6 text-center text-slate-500">
                  Chưa có Endpoint nào — khai báo trong code (internal/workspaces/{appCode}/routes.go) rồi deploy lại để nó xuất hiện ở
                  đây.
                </td>
              </tr>
            )}
          </tbody>
        </table>
        </div>
        )}
      </Card>

      <StorageFilesPanel appCode={appCode} />

      {viewing && <EndpointDetailModal appCode={appCode} endpointCode={viewing} onClose={() => setViewing(null)} />}

      {exportTarget && <ExportModal appCode={appCode} endpointCode={exportTarget.endpointCode} onClose={() => setExportTarget(null)} />}
    </div>
  );
}

// EndpointDetailModal hiển thị READ-ONLY toàn bộ "hợp đồng" của 1 Endpoint (method, path,
// tham số, mẫu response...) — dữ liệu này đến từ code của ứng dụng (EndpointSpec), Admin
// Dashboard không còn sửa trực tiếp các trường này nữa.
function EndpointDetailModal({ appCode, endpointCode, onClose }: { appCode: string; endpointCode: string; onClose: () => void }) {
  const [detail, setDetail] = useState<EndpointDetail | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api
      .get<EndpointDetail>(`/admin/apps/${appCode}/endpoints/${endpointCode}`)
      .then(setDetail)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải chi tiết Endpoint."));
  }, [appCode, endpointCode]);

  return (
    <Modal title={`Chi tiết Endpoint ${endpointCode} (chỉ đọc — khai báo trong code)`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      {!detail ? (
        <CardSkeleton lines={5} />
      ) : (
        <div className="space-y-3 text-sm">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <div className="text-xs font-medium text-slate-400">HTTP Method</div>
              <div className="font-mono">{detail.http_method}</div>
            </div>
            <div>
              <div className="text-xs font-medium text-slate-400">Đường dẫn</div>
              <div className="font-mono">
                /api/v1/{appCode}
                {detail.route_path}
              </div>
            </div>
            <div>
              <div className="text-xs font-medium text-slate-400">Mức xác thực</div>
              <div>{detail.auth_level === "APP_SIGN_USER_JWT" ? "App Sign + User JWT" : "App Sign"}</div>
            </div>
            <div>
              <div className="text-xs font-medium text-slate-400">Mô tả</div>
              <div>{detail.description || "—"}</div>
            </div>
          </div>

          <div>
            <div className="mb-1 text-xs font-medium text-slate-400">Tham số Đầu vào (Request Body)</div>
            {detail.request_schema.length === 0 ? (
              <div className="text-xs text-slate-500">Endpoint này không có tham số đầu vào.</div>
            ) : (
              <div className="overflow-x-auto">
              <table className="w-full min-w-[480px] text-xs">
                <thead>
                  <tr className="border-b border-white/5 text-left text-slate-400">
                    <th className="py-1 pr-4 font-medium whitespace-nowrap">Tên</th>
                    <th className="py-1 pr-4 font-medium whitespace-nowrap">Kiểu</th>
                    <th className="py-1 pr-4 font-medium whitespace-nowrap">Bắt buộc</th>
                    <th className="py-1 font-medium whitespace-nowrap">Mô tả</th>
                  </tr>
                </thead>
                <tbody>
                  {detail.request_schema.map((p) => (
                    <tr key={p.name} className="border-b border-white/5">
                      <td className="py-1 pr-4 font-mono">{p.name}</td>
                      <td className="py-1 pr-4">{p.type}</td>
                      <td className="py-1 pr-4">{p.required ? "Có" : "Không"}</td>
                      <td className="py-1">{p.description ?? "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              </div>
            )}
          </div>

          {detail.success_sample !== undefined && detail.success_sample !== null && (
            <div>
              <div className="mb-1 text-xs font-medium text-slate-400">JSON mẫu Response Thành công</div>
              <pre className="max-h-48 overflow-auto rounded-xl bg-black/30 p-3 text-xs text-slate-100">
                {JSON.stringify(detail.success_sample, null, 2)}
              </pre>
            </div>
          )}

          <div className="text-right">
            <Button variant="secondary" onClick={onClose}>
              Đóng
            </Button>
          </div>
        </div>
      )}
    </Modal>
  );
}
