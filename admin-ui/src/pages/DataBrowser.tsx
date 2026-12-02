import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { DataRowDetail, DataRowsResult, DataTable } from "../lib/types";
import { Button, Card, ErrorBanner, Input, Modal } from "../components/ui";

// Data Browser: truy cập trực tiếp dữ liệu trong schema riêng của app (phân tích/khảo
// sát) và can thiệp dữ liệu vi phạm chính sách (xem/sửa/xoá từng dòng, khoá tài khoản
// user) — generic cho mọi app, dựa trên internal/admin/data.go.
export default function DataBrowser() {
  const { appCode = "" } = useParams();
  const [tables, setTables] = useState<DataTable[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);

  const load = () => {
    api
      .get<DataTable[]>(`/admin/apps/${appCode}/data/tables`)
      .then(setTables)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách bảng dữ liệu."));
  };

  useEffect(load, [appCode]);

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-800">
          Dữ liệu: {appCode} <span className="font-mono text-sm text-slate-400">(schema: app_{appCode})</span>
        </h1>
        <p className="text-sm text-slate-500">
          Xem dữ liệu để phân tích/khảo sát, và can thiệp (sửa/xoá/khoá tài khoản) với dữ liệu vi phạm chính sách. Cột mã hoá
          đầu-cuối (zero-knowledge) không bao giờ hiển thị nội dung thật.
        </p>
      </div>

      <ErrorBanner message={error} />

      <Card>
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-slate-100 text-left text-xs text-slate-500">
              <th className="py-2 font-medium">Bảng</th>
              <th className="py-2 font-medium">Số dòng</th>
              <th className="py-2 font-medium">Khoá chính</th>
              <th className="py-2 font-medium">Ghi chú</th>
              <th className="py-2 font-medium"></th>
            </tr>
          </thead>
          <tbody>
            {(tables ?? []).map((t) => (
              <tr key={t.table} className="border-b border-slate-50">
                <td className="py-2 font-mono text-xs font-semibold">{t.table}</td>
                <td className="py-2">{t.row_count}</td>
                <td className="py-2 font-mono text-xs">{t.pk_column || "—"}</td>
                <td className="py-2">
                  {t.has_sensitive_columns && (
                    <span className="rounded bg-indigo-100 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700">
                      Có cột mã hoá đầu-cuối
                    </span>
                  )}
                  {!t.row_actions_supported && (
                    <span className="ml-1 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600">
                      Không hỗ trợ xem/sửa/xoá theo dòng
                    </span>
                  )}
                </td>
                <td className="py-2 text-right">
                  <button className="text-xs font-medium text-brand-600 hover:underline" onClick={() => setSelected(t.table)}>
                    Mở bảng
                  </button>
                </td>
              </tr>
            ))}
            {tables !== null && tables.length === 0 && (
              <tr>
                <td colSpan={5} className="py-6 text-center text-slate-400">
                  Workspace này chưa có bảng dữ liệu nào.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </Card>

      {selected && (
        <TableRowsPanel
          appCode={appCode}
          table={selected}
          meta={(tables ?? []).find((t) => t.table === selected) ?? null}
          onClose={() => setSelected(null)}
        />
      )}
    </div>
  );
}

function TableRowsPanel({
  appCode,
  table,
  meta,
  onClose,
}: {
  appCode: string;
  table: string;
  meta: DataTable | null;
  onClose: () => void;
}) {
  const { isReadOnly } = useAuth();
  const [result, setResult] = useState<DataRowsResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [viewingID, setViewingID] = useState<string | null>(null);

  const load = () => {
    const params = new URLSearchParams({ page: String(page), limit: "50" });
    if (q) params.set("q", q);
    api
      .get<DataRowsResult>(`/admin/apps/${appCode}/data/tables/${table}/rows?${params.toString()}`)
      .then(setResult)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải dữ liệu bảng."));
  };

  useEffect(load, [appCode, table, page]);

  const search = (e: React.FormEvent) => {
    e.preventDefault();
    setPage(1);
    load();
  };

  const pkCol = result?.pk_column ?? "";
  const rowActionsSupported = meta?.row_actions_supported ?? false;
  const isUsersTable = table === "users";

  const remove = async (pkValue: string) => {
    if (!window.confirm(`Xoá hẳn 1 dòng khỏi bảng "${table}" (pk=${pkValue})? Hành động này không thể hoàn tác.`)) return;
    try {
      await api.del(`/admin/apps/${appCode}/data/tables/${table}/rows/${pkValue}`);
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể xoá bản ghi.");
    }
  };

  const lockUser = async (userID: string, locked: boolean) => {
    try {
      if (locked) {
        await api.post(`/admin/apps/${appCode}/users/${userID}/unlock`);
      } else {
        const reason = window.prompt("Lý do khoá tài khoản này (bắt buộc, sẽ lưu vào nhật ký kiểm toán):");
        if (!reason) return;
        await api.post(`/admin/apps/${appCode}/users/${userID}/lock`, { reason });
      }
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể cập nhật trạng thái khoá tài khoản.");
    }
  };

  return (
    <Modal title={`Bảng dữ liệu: ${table}`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      <form className="mb-3 flex gap-2" onSubmit={search}>
        <Input placeholder="Tìm kiếm trên mọi cột..." value={q} onChange={(e) => setQ(e.target.value)} />
        <Button type="submit" variant="secondary">
          Tìm
        </Button>
      </form>

      {!result ? (
        <div className="text-sm text-slate-500">Đang tải...</div>
      ) : (
        <>
          <div className="max-h-[50vh] overflow-auto">
            <table className="w-full text-xs">
              <thead>
                <tr className="border-b border-slate-100 text-left text-slate-500">
                  {result.columns.map((c) => (
                    <th key={c.name} className="whitespace-nowrap py-1.5 pr-3 font-medium">
                      {c.name}
                      {c.sensitive && <span className="ml-1 text-indigo-600">🔒</span>}
                    </th>
                  ))}
                  <th className="sticky right-0 bg-white py-1.5 pl-3 pr-1 font-medium shadow-[-4px_0_4px_-4px_rgba(0,0,0,0.15)]">
                    Hành động
                  </th>
                </tr>
              </thead>
              <tbody>
                {result.rows.map((row, idx) => {
                  const pkValue = String(row[pkCol] ?? "");
                  const locked = isUsersTable && row["locked_at"] != null;
                  return (
                    <tr key={pkValue || idx} className="border-b border-slate-50 align-top">
                      {result.columns.map((c) => (
                        <td key={c.name} className="max-w-[220px] truncate py-1.5 pr-3 font-mono">
                          {formatCell(row[c.name])}
                        </td>
                      ))}
                      <td className="sticky right-0 bg-white py-1.5 pl-3 pr-1 shadow-[-4px_0_4px_-4px_rgba(0,0,0,0.15)]">
                        <div className="flex flex-col items-start gap-1 font-sans font-medium">
                          {rowActionsSupported && (
                            <button className="text-brand-600 hover:underline" onClick={() => setViewingID(pkValue)}>
                              Xem/Sửa
                            </button>
                          )}
                          {rowActionsSupported && !isReadOnly && (
                            <button className="text-rose-600 hover:underline" onClick={() => remove(pkValue)}>
                              Xoá
                            </button>
                          )}
                          {isUsersTable && !isReadOnly && (
                            <button className="text-amber-600 hover:underline" onClick={() => lockUser(pkValue, locked)}>
                              {locked ? "Mở khoá" : "Khoá tài khoản"}
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
                {result.rows.length === 0 && (
                  <tr>
                    <td colSpan={result.columns.length + 1} className="py-6 text-center text-slate-400">
                      Không có dữ liệu.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>

          <div className="mt-3 flex items-center justify-between text-xs text-slate-500">
            <span>
              Tổng {result.total} dòng — trang {result.page}
            </span>
            <div className="flex gap-2">
              <Button variant="secondary" disabled={page <= 1} onClick={() => setPage((p) => p - 1)}>
                Trước
              </Button>
              <Button variant="secondary" disabled={page * result.limit >= result.total} onClick={() => setPage((p) => p + 1)}>
                Sau
              </Button>
            </div>
          </div>
        </>
      )}

      {viewingID !== null && (
        <RowDetailModal
          appCode={appCode}
          table={table}
          id={viewingID}
          isReadOnly={isReadOnly}
          onClose={() => setViewingID(null)}
          onChanged={load}
        />
      )}
    </Modal>
  );
}

function formatCell(v: unknown): string {
  if (v === null || v === undefined) return "—";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

function RowDetailModal({
  appCode,
  table,
  id,
  isReadOnly,
  onClose,
  onChanged,
}: {
  appCode: string;
  table: string;
  id: string;
  isReadOnly: boolean;
  onClose: () => void;
  onChanged: () => void;
}) {
  const [detail, setDetail] = useState<DataRowDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState<string | null>(null);

  const load = () => {
    api
      .get<DataRowDetail>(`/admin/apps/${appCode}/data/tables/${table}/rows/${id}`)
      .then(setDetail)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải chi tiết bản ghi."));
  };

  useEffect(load, [appCode, table, id]);

  const save = async (column: string) => {
    setSaving(column);
    try {
      await api.patch(`/admin/apps/${appCode}/data/tables/${table}/rows/${id}`, { column, value: edits[column] ?? "" });
      load();
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể lưu thay đổi.");
    } finally {
      setSaving(null);
    }
  };

  return (
    <Modal title={`Chi tiết bản ghi — ${table} (pk=${id})`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      {!detail ? (
        <div className="text-sm text-slate-500">Đang tải...</div>
      ) : (
        <div className="space-y-2">
          {Object.entries(detail.row).map(([col, value]) => {
            const isPK = col === detail.pk_column;
            const isSensitive = typeof value === "string" && value.includes("mã hoá đầu-cuối");
            const display = typeof value === "object" && value !== null ? JSON.stringify(value) : String(value ?? "");
            const locked = isPK || isSensitive || isReadOnly;
            return (
              <div key={col} className="flex items-center gap-2">
                <div className="w-40 shrink-0 font-mono text-xs text-slate-500">{col}</div>
                <input
                  className="flex-1 rounded-md border border-slate-300 px-2 py-1 text-xs disabled:bg-slate-50 disabled:text-slate-400"
                  defaultValue={display}
                  disabled={locked}
                  onChange={(e) => setEdits((prev) => ({ ...prev, [col]: e.target.value }))}
                />
                {!locked && (
                  <Button variant="secondary" disabled={saving === col} onClick={() => save(col)}>
                    Lưu
                  </Button>
                )}
              </div>
            );
          })}
          <div className="pt-2 text-right">
            <Button variant="secondary" onClick={onClose}>
              Đóng
            </Button>
          </div>
        </div>
      )}
    </Modal>
  );
}
