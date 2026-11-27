import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { EndpointDetail, EndpointRow, ParamSpec } from "../lib/types";
import { Button, Card, ErrorBanner, Field, Input, Modal, Select } from "../components/ui";
import ExportModal from "../components/ExportModal";
import StorageFilesPanel from "../components/StorageFilesPanel";

// SCR-04: Quản lý API Workspace — danh sách Endpoints, khai báo mới, bật/tắt nhanh,
// và nút Export API Documents trên từng dòng + toàn bộ Workspace.
export default function Endpoints() {
  const { appCode = "" } = useParams();
  const { isReadOnly } = useAuth();
  const [rows, setRows] = useState<EndpointRow[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<string | null>(null);
  const [showCreate, setShowCreate] = useState(false);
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
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể cập nhật trạng thái.");
    }
  };

  const filtered = (rows ?? []).filter(
    (r) => r.endpoint_code.toLowerCase().includes(search.toLowerCase()) || r.route_path.toLowerCase().includes(search.toLowerCase()),
  );

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-lg font-semibold text-slate-800">
            Workspace: {appCode} <span className="font-mono text-sm text-slate-400">(app_code: {appCode})</span>
          </h1>
          <p className="text-sm text-slate-500">Quản lý danh sách API Endpoints và xuất tài liệu tích hợp.</p>
        </div>
        <div className="flex gap-2">
          <Button variant="secondary" onClick={() => setExportTarget({})}>
            Export Toàn Bộ Workspace
          </Button>
          {!isReadOnly && <Button onClick={() => setShowCreate(true)}>+ Khai báo API Endpoint Mới</Button>}
        </div>
      </div>

      <ErrorBanner message={error} />

      <Card>
        <div className="mb-3">
          <Input placeholder="Tìm kiếm API (Mã, Path)..." value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-slate-100 text-left text-xs text-slate-500">
              <th className="py-2 font-medium">Mã API</th>
              <th className="py-2 font-medium">Method</th>
              <th className="py-2 font-medium">Đường dẫn Endpoint</th>
              <th className="py-2 font-medium">Auth Level</th>
              <th className="py-2 font-medium">Trạng thái</th>
              <th className="py-2 font-medium">Hành động</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((r) => (
              <tr key={r.endpoint_code} className="border-b border-slate-50 align-top">
                <td className="py-2 font-mono text-xs font-semibold">{r.endpoint_code}</td>
                <td className="py-2">
                  <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs">{r.http_method}</span>
                </td>
                <td className="py-2">
                  <div className="font-mono text-xs">/api/v1/{appCode}{r.route_path}</div>
                  <div className="text-xs text-slate-400">{r.description}</div>
                </td>
                <td className="py-2 text-xs">{r.auth_level === "APP_SIGN_USER_JWT" ? "App Sign + User JWT" : "App Sign"}</td>
                <td className="py-2">
                  <label className="flex items-center gap-1.5 text-xs">
                    <input
                      type="checkbox"
                      checked={r.is_enabled}
                      disabled={isReadOnly}
                      onChange={(e) => toggle(r.endpoint_code, "is_enabled", e.target.checked)}
                    />
                    {r.is_enabled ? "BẬT (ON)" : "TẮT (OFF)"}
                  </label>
                  <label className="mt-1 flex items-center gap-1.5 text-xs text-amber-600">
                    <input
                      type="checkbox"
                      checked={r.maintenance}
                      disabled={isReadOnly}
                      onChange={(e) => toggle(r.endpoint_code, "maintenance", e.target.checked)}
                    />
                    Bảo trì riêng
                  </label>
                </td>
                <td className="py-2">
                  <div className="flex flex-col items-start gap-1 text-xs font-medium">
                    <button className="text-brand-600 hover:underline" onClick={() => setEditing(r.endpoint_code)}>
                      {isReadOnly ? "Xem" : "Sửa"}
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
                <td colSpan={6} className="py-6 text-center text-slate-400">
                  Chưa có Endpoint nào.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Card>

      <StorageFilesPanel appCode={appCode} />

      {(showCreate || editing) && (
        <EndpointFormModal
          appCode={appCode}
          endpointCode={editing}
          onClose={() => {
            setShowCreate(false);
            setEditing(null);
          }}
          onSaved={() => {
            setShowCreate(false);
            setEditing(null);
            load();
          }}
        />
      )}

      {exportTarget && (
        <ExportModal
          appCode={appCode}
          endpointCode={exportTarget.endpointCode}
          onClose={() => setExportTarget(null)}
        />
      )}
    </div>
  );
}

function emptyParam(): ParamSpec {
  return { name: "", in: "body", type: "string", required: false };
}

function EndpointFormModal({
  appCode,
  endpointCode,
  onClose,
  onSaved,
}: {
  appCode: string;
  endpointCode: string | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { isReadOnly } = useAuth();
  const isEdit = !!endpointCode;
  const [loading, setLoading] = useState(isEdit);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [code, setCode] = useState(endpointCode ?? "");
  const [method, setMethod] = useState("POST");
  const [path, setPath] = useState("/");
  const [description, setDescription] = useState("");
  const [authLevel, setAuthLevel] = useState<"APP_SIGN" | "APP_SIGN_USER_JWT">("APP_SIGN");
  const [params, setParams] = useState<ParamSpec[]>([]);
  const [successSample, setSuccessSample] = useState("{}");

  useEffect(() => {
    if (!isEdit) return;
    api
      .get<EndpointDetail>(`/admin/apps/${appCode}/endpoints/${endpointCode}`)
      .then((detail) => {
        setMethod(detail.http_method);
        setPath(detail.route_path);
        setDescription(detail.description);
        setAuthLevel(detail.auth_level);
        setParams(detail.request_schema ?? []);
        setSuccessSample(detail.success_sample !== undefined && detail.success_sample !== null ? JSON.stringify(detail.success_sample, null, 2) : "{}");
      })
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải chi tiết Endpoint."))
      .finally(() => setLoading(false));
  }, [appCode, endpointCode, isEdit]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    let parsedSample: unknown = undefined;
    try {
      parsedSample = successSample.trim() ? JSON.parse(successSample) : undefined;
    } catch {
      setError("JSON mẫu response không hợp lệ.");
      setSaving(false);
      return;
    }
    const payload = {
      endpoint_code: code,
      http_method: method,
      route_path: path.startsWith("/") ? path : `/${path}`,
      description,
      auth_level: authLevel,
      require_user_jwt: authLevel === "APP_SIGN_USER_JWT",
      request_schema: params.filter((p) => p.name),
      success_sample: parsedSample,
      business_errors: [],
      changelog: [],
    };
    try {
      if (isEdit) {
        await api.put(`/admin/apps/${appCode}/endpoints/${endpointCode}`, payload);
      } else {
        await api.post(`/admin/apps/${appCode}/endpoints`, payload);
      }
      onSaved();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể lưu Endpoint.");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal title={isEdit ? `Sửa Endpoint ${endpointCode}` : "Khai báo API Endpoint Mới"} onClose={onClose} wide>
      {loading ? (
        <div className="text-sm text-slate-500">Đang tải...</div>
      ) : (
        <form onSubmit={submit}>
          <ErrorBanner message={error} />
          <div className="grid grid-cols-2 gap-x-4">
            <Field label="Mã API (endpoint_code)">
              <Input required disabled={isEdit} value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} placeholder="AAA" />
            </Field>
            <Field label="HTTP Method">
              <Select value={method} onChange={(e) => setMethod(e.target.value)}>
                {["GET", "POST", "PUT", "DELETE", "PATCH"].map((m) => (
                  <option key={m}>{m}</option>
                ))}
              </Select>
            </Field>
            <Field label={`Đường dẫn (sau /api/v1/${appCode})`}>
              <Input required value={path} onChange={(e) => setPath(e.target.value)} placeholder="/aaa" />
            </Field>
            <Field label="Mức độ Xác thực (Auth Level)">
              <Select value={authLevel} onChange={(e) => setAuthLevel(e.target.value as "APP_SIGN" | "APP_SIGN_USER_JWT")}>
                <option value="APP_SIGN">App Sign</option>
                <option value="APP_SIGN_USER_JWT">App Sign + User JWT</option>
              </Select>
            </Field>
          </div>
          <Field label="Mô tả ngắn">
            <Input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Kích hoạt gói Pro" />
          </Field>

          <div className="mb-2 mt-3 flex items-center justify-between">
            <span className="text-xs font-medium text-slate-600">Tham số Đầu vào (Request Body)</span>
            <button
              type="button"
              className="text-xs font-medium text-brand-600 hover:underline"
              onClick={() => setParams([...params, emptyParam()])}
            >
              + Thêm tham số
            </button>
          </div>
          <div className="space-y-2">
            {params.map((p, idx) => (
              <div key={idx} className="grid grid-cols-12 gap-1.5 rounded-md border border-slate-100 p-2">
                <input
                  className="col-span-3 rounded border border-slate-200 px-2 py-1 text-xs"
                  placeholder="tên trường"
                  value={p.name}
                  onChange={(e) => updateParam(params, setParams, idx, { name: e.target.value })}
                />
                <select
                  className="col-span-2 rounded border border-slate-200 px-1 py-1 text-xs"
                  value={p.type}
                  onChange={(e) => updateParam(params, setParams, idx, { type: e.target.value as ParamSpec["type"] })}
                >
                  <option value="string">string</option>
                  <option value="number">number</option>
                  <option value="boolean">boolean</option>
                  <option value="object">object</option>
                </select>
                <label className="col-span-2 flex items-center gap-1 text-xs">
                  <input
                    type="checkbox"
                    checked={p.required}
                    onChange={(e) => updateParam(params, setParams, idx, { required: e.target.checked })}
                  />
                  Bắt buộc
                </label>
                <input
                  className="col-span-4 rounded border border-slate-200 px-2 py-1 text-xs"
                  placeholder="mô tả"
                  value={p.description ?? ""}
                  onChange={(e) => updateParam(params, setParams, idx, { description: e.target.value })}
                />
                <button
                  type="button"
                  className="col-span-1 text-xs text-rose-500"
                  onClick={() => setParams(params.filter((_, i) => i !== idx))}
                >
                  Xóa
                </button>
              </div>
            ))}
            {params.length === 0 && <div className="text-xs text-slate-400">Chưa có tham số nào.</div>}
          </div>

          <Field label="JSON mẫu Response Thành công (data)">
            <textarea
              className="h-24 w-full rounded-md border border-slate-300 px-3 py-1.5 font-mono text-xs"
              value={successSample}
              onChange={(e) => setSuccessSample(e.target.value)}
            />
          </Field>

          <div className="mt-4 flex justify-end gap-2">
            <Button type="button" variant="secondary" onClick={onClose}>
              Đóng
            </Button>
            {!isReadOnly && (
              <Button type="submit" disabled={saving}>
                {saving ? "Đang lưu..." : "Lưu Endpoint"}
              </Button>
            )}
          </div>
        </form>
      )}
    </Modal>
  );
}

function updateParam(
  params: ParamSpec[],
  setParams: (p: ParamSpec[]) => void,
  idx: number,
  patch: Partial<ParamSpec>,
) {
  const next = params.slice();
  next[idx] = { ...next[idx], ...patch };
  setParams(next);
}
