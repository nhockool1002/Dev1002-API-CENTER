import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { AppSummary, CreateAppResult } from "../lib/types";
import { Button, Card, ErrorBanner, Field, Input, Modal, StatusBadge } from "../components/ui";
import { TableSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";

// SCR-03: Danh sách & Tạo App — quản lý Workspaces, khởi tạo PostgreSQL Schema độc lập.
export default function Apps() {
  const { user, isReadOnly } = useAuth();
  const toast = useToast();
  const [apps, setApps] = useState<AppSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [created, setCreated] = useState<CreateAppResult | null>(null);
  const [editingCode, setEditingCode] = useState<string | null>(null);
  const [editName, setEditName] = useState("");
  const [saving, setSaving] = useState(false);

  const load = () => {
    api
      .get<AppSummary[]>("/admin/apps")
      .then(setApps)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách ứng dụng."));
  };

  useEffect(load, []);

  const startEdit = (a: AppSummary) => {
    setEditingCode(a.app_code);
    setEditName(a.app_name);
    setError(null);
  };

  const saveEdit = async (appCode: string) => {
    const name = editName.trim();
    if (!name) return;
    setSaving(true);
    try {
      await api.patch(`/admin/apps/${appCode}`, { app_name: name });
      setEditingCode(null);
      toast.success("Đã cập nhật tên ứng dụng.");
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật tên ứng dụng."));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-lg font-semibold text-slate-100">Danh sách Ứng dụng (Workspaces)</h1>
          <p className="text-sm text-slate-400">Mỗi ứng dụng sở hữu một PostgreSQL Schema &amp; cặp khóa ký số riêng biệt.</p>
        </div>
        {user?.role === "super_admin" && (
          <Button className="self-start sm:self-auto" onClick={() => setShowCreate(true)}>
            + Tạo Ứng dụng Mới
          </Button>
        )}
      </div>

      <ErrorBanner message={error} />

      <Card>
        {apps === null ? (
          <TableSkeleton rows={5} cols={7} />
        ) : (
        <div className="overflow-x-auto">
        <table className="w-full min-w-[760px] text-sm">
          <thead>
            <tr className="border-b border-white/5 text-left text-xs text-slate-400">
              <th className="py-2 pr-4 font-medium whitespace-nowrap">App Code</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Tên ứng dụng</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Schema DB</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Store Identifiers</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Trạng thái</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">API</th>
              <th className="py-2 font-medium" />
            </tr>
          </thead>
          <tbody>
            {apps?.map((a) => (
              <tr key={a.app_code} className="border-b border-white/5">
                <td className="py-2 pr-4 font-mono text-xs">{a.app_code}</td>
                <td className="py-2 pr-4 font-medium">
                  {editingCode === a.app_code ? (
                    <div className="flex items-center gap-2">
                      <Input
                        autoFocus
                        value={editName}
                        onChange={(e) => setEditName(e.target.value)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") saveEdit(a.app_code);
                          if (e.key === "Escape") setEditingCode(null);
                        }}
                      />
                      <button
                        className="text-xs font-medium text-brand-600 hover:underline disabled:opacity-50"
                        disabled={saving}
                        onClick={() => saveEdit(a.app_code)}
                      >
                        Lưu
                      </button>
                      <button className="text-xs font-medium text-slate-400 hover:underline" onClick={() => setEditingCode(null)}>
                        Hủy
                      </button>
                    </div>
                  ) : (
                    <div className="group/name flex items-center gap-2">
                      <span>{a.app_name}</span>
                      {!isReadOnly && (
                        <button
                          className="text-xs text-slate-500 opacity-0 hover:text-brand-600 group-hover/name:opacity-100"
                          title="Sửa tên ứng dụng"
                          onClick={() => startEdit(a)}
                        >
                          ✎
                        </button>
                      )}
                    </div>
                  )}
                </td>
                <td className="py-2 pr-4 font-mono text-xs text-slate-400">{a.schema_name}</td>
                <td className="py-2 pr-4 text-xs text-slate-400">
                  {a.android_package && <div>Android: {a.android_package}</div>}
                  {a.ios_bundle_id && <div>iOS: {a.ios_bundle_id}</div>}
                </td>
                <td className="py-2 pr-4">
                  <StatusBadge status={a.status} />
                </td>
                <td className="py-2 pr-4">{a.endpoint_count}</td>
                <td className="py-2 text-right">
                  <div className="flex justify-end gap-3 text-xs font-medium">
                    <Link to={`/apps/${a.app_code}/endpoints`} className="text-brand-600 hover:underline">
                      API
                    </Link>
                    <Link to={`/apps/${a.app_code}/security`} className="text-brand-600 hover:underline">
                      Bảo mật
                    </Link>
                    <Link to={`/apps/${a.app_code}/data`} className="text-brand-600 hover:underline">
                      Dữ liệu
                    </Link>
                    <Link to={`/apps/${a.app_code}/license`} className="text-brand-600 hover:underline">
                      Giấy phép
                    </Link>
                    {(a.app_code === "motobrawl" || a.app_code === "gamecongthanh") && (
                      <Link to={`/apps/${a.app_code}/manage`} className="text-brand-600 hover:underline">
                        Quản trị
                      </Link>
                    )}
                  </div>
                </td>
              </tr>
            ))}
            {apps && apps.length === 0 && (
              <tr>
                <td colSpan={7} className="py-6 text-center text-slate-500">
                  Chưa có ứng dụng nào được khởi tạo.
                </td>
              </tr>
            )}
          </tbody>
        </table>
        </div>
        )}
      </Card>

      {showCreate && (
        <CreateAppModal
          onClose={() => setShowCreate(false)}
          onCreated={(result) => {
            setShowCreate(false);
            setCreated(result);
            toast.success(`Đã khởi tạo ứng dụng "${result.app_code}" thành công.`);
            load();
          }}
        />
      )}

      {created && (
        <Modal title="Khởi tạo thành công — Lưu lại khóa bí mật" onClose={() => setCreated(null)}>
          <p className="mb-3 text-sm text-rose-400">{created.warning}</p>
          <dl className="space-y-2 text-sm">
            <div>
              <dt className="text-xs font-medium text-slate-400">X-App-ID</dt>
              <dd className="font-mono text-xs break-all">{created.app_id}</dd>
            </div>
            <div>
              <dt className="text-xs font-medium text-slate-400">X-App-Secret</dt>
              <dd className="font-mono text-xs break-all">{created.app_secret}</dd>
            </div>
            <div>
              <dt className="text-xs font-medium text-slate-400">Schema</dt>
              <dd className="font-mono text-xs">{created.schema_name}</dd>
            </div>
          </dl>
          <div className="mt-4 text-right">
            <Button onClick={() => setCreated(null)}>Đã lưu lại, Đóng</Button>
          </div>
        </Modal>
      )}
    </div>
  );
}

function CreateAppModal({ onClose, onCreated }: { onClose: () => void; onCreated: (r: CreateAppResult) => void }) {
  const [appName, setAppName] = useState("");
  const [appCode, setAppCode] = useState("");
  const [android, setAndroid] = useState("");
  const [ios, setIos] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      const result = await api.post<CreateAppResult>("/admin/apps", {
        app_name: appName,
        app_code: appCode,
        android_package: android,
        ios_bundle_id: ios,
      });
      onCreated(result);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.fieldErrors.map((f) => `${f.field}: ${f.reason}`).join(" — ") || err.message);
      } else {
        setError("Không thể tạo ứng dụng.");
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal title="Tạo Ứng dụng Mới" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={error} />
        <Field label="Tên ứng dụng">
          <Input required value={appName} onChange={(e) => setAppName(e.target.value)} placeholder="Ứng dụng ZZZ" />
        </Field>
        <Field label="App Code (chữ thường, số, gạch dưới — 2-30 ký tự)">
          <Input
            required
            value={appCode}
            onChange={(e) => setAppCode(e.target.value.toLowerCase())}
            placeholder="zzz"
            pattern="^[a-z][a-z0-9_]{1,29}$"
          />
        </Field>
        <Field label="Android Package Name (tùy chọn)">
          <Input value={android} onChange={(e) => setAndroid(e.target.value)} placeholder="com.dev1002.zzz" />
        </Field>
        <Field label="iOS Bundle ID (tùy chọn)">
          <Input value={ios} onChange={(e) => setIos(e.target.value)} placeholder="com.dev1002.zzz" />
        </Field>
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" disabled={loading}>
            {loading ? "Đang khởi tạo..." : "Khởi tạo Workspace & Schema"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
