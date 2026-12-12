import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { DataRowDetail, DataRowsResult, DataTable } from "../lib/types";
import { Button, Card, ErrorBanner, Input, Modal } from "../components/ui";
import { CardSkeleton, TableSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";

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
        <h1 className="text-lg font-semibold text-slate-100">
          Dữ liệu: {appCode} <span className="font-mono text-sm text-slate-500">(schema: app_{appCode})</span>
        </h1>
        <p className="text-sm text-slate-400">
          Xem dữ liệu để phân tích/khảo sát, và can thiệp (sửa/xoá/khoá tài khoản) với dữ liệu vi phạm chính sách. Cột mã hoá
          đầu-cuối (zero-knowledge) không bao giờ hiển thị nội dung thật.
        </p>
      </div>

      <ErrorBanner message={error} />

      <Card>
        {tables === null ? (
          <TableSkeleton rows={6} cols={5} />
        ) : (
        <div className="overflow-x-auto">
        <table className="w-full min-w-[680px] border-separate border-spacing-0 text-sm">
          <thead>
            <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
              <th className="border-b border-border py-2.5 pr-3 whitespace-nowrap">Bảng</th>
              <th className="border-b border-border py-2.5 pr-3 whitespace-nowrap">Số dòng</th>
              <th className="border-b border-border py-2.5 pr-3 whitespace-nowrap">Khoá chính</th>
              <th className="border-b border-border py-2.5 pr-3 whitespace-nowrap">Ghi chú</th>
              <th className="border-b border-border py-2.5"></th>
            </tr>
          </thead>
          <tbody>
            {(tables ?? []).map((t) => (
              <tr key={t.table} className="group cursor-pointer hover:bg-white/5" onClick={() => setSelected(t.table)}>
                <td className="border-b border-white/5 py-2.5 pr-3 font-mono text-xs font-semibold text-slate-100">
                  {t.table}
                </td>
                <td className="border-b border-white/5 py-2.5 pr-3 tabular-nums text-slate-300">{t.row_count}</td>
                <td className="border-b border-white/5 py-2.5 pr-3 font-mono text-xs text-slate-400">
                  {t.pk_column || "—"}
                </td>
                <td className="border-b border-white/5 py-2.5 pr-3">
                  <div className="flex flex-wrap gap-1">
                    {t.has_sensitive_columns && (
                      <span className="rounded-full bg-indigo-500/10 px-2 py-0.5 text-[10px] font-medium text-indigo-400">
                        🔒 Có cột mã hoá đầu-cuối
                      </span>
                    )}
                    {!t.row_actions_supported && (
                      <span className="rounded-full bg-white/10 px-2 py-0.5 text-[10px] font-medium text-slate-300">
                        Không hỗ trợ xem/sửa/xoá theo dòng
                      </span>
                    )}
                  </div>
                </td>
                <td className="border-b border-white/5 py-2.5 text-right">
                  <span className="text-xs font-medium text-brand-600 group-hover:underline">Mở bảng →</span>
                </td>
              </tr>
            ))}
            {tables !== null && tables.length === 0 && (
              <tr>
                <td colSpan={5} className="py-6 text-center text-slate-500">
                  Workspace này chưa có bảng dữ liệu nào.
                </td>
              </tr>
            )}
          </tbody>
        </table>
        </div>
        )}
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
  const toast = useToast();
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
      toast.success("Đã xoá bản ghi.");
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể xoá bản ghi."));
    }
  };

  const lockUser = async (userID: string, locked: boolean) => {
    try {
      if (locked) {
        await api.post(`/admin/apps/${appCode}/users/${userID}/unlock`);
        toast.success("Đã mở khoá tài khoản.");
      } else {
        const reason = window.prompt("Lý do khoá tài khoản này (bắt buộc, sẽ lưu vào nhật ký kiểm toán):");
        if (!reason) return;
        await api.post(`/admin/apps/${appCode}/users/${userID}/lock`, { reason });
        toast.success("Đã khoá tài khoản.");
      }
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật trạng thái khoá tài khoản."));
    }
  };

  return (
    <Modal title={`Bảng dữ liệu: ${table}`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      <form className="mb-3 flex flex-col gap-2 sm:flex-row" onSubmit={search}>
        <Input placeholder="Tìm kiếm trên mọi cột..." value={q} onChange={(e) => setQ(e.target.value)} />
        <Button type="submit" variant="secondary">
          Tìm
        </Button>
      </form>

      {!result ? (
        <TableSkeleton rows={6} cols={5} />
      ) : (
        <>
          <div className="max-h-[55vh] overflow-auto rounded-xl border border-border">
            <table className="w-full border-separate border-spacing-0 text-xs">
              <thead>
                <tr className="text-left text-slate-400">
                  {result.columns.map((c) => (
                    <th
                      key={c.name}
                      className="sticky top-0 z-10 whitespace-nowrap border-b border-border bg-surface-2 py-2 pl-3 pr-3 font-medium"
                    >
                      {c.name}
                      {c.sensitive && <span className="ml-1 text-indigo-400">🔒</span>}
                    </th>
                  ))}
                  <th className="sticky top-0 z-10 whitespace-nowrap border-b border-border bg-surface-2 py-2 pl-3 pr-3 text-right font-medium">
                    Hành động
                  </th>
                </tr>
              </thead>
              <tbody>
                {result.rows.map((row, idx) => {
                  const pkValue = String(row[pkCol] ?? "");
                  const locked = isUsersTable && row["locked_at"] != null;
                  const rowBg = locked ? "bg-rose-500/10" : idx % 2 === 1 ? "bg-white/[0.03]" : "bg-surface";
                  const labels = row["_labels"] as Record<string, unknown> | undefined;
                  return (
                    <tr key={pkValue || idx} className={rowBg}>
                      {result.columns.map((c) => {
                        const label = labels?.[c.name];
                        return (
                          <td
                            key={c.name}
                            title={label != null ? `${formatCell(row[c.name])} — ${String(label)}` : formatCell(row[c.name])}
                            className="max-w-[220px] truncate border-b border-white/5 py-2 pl-3 pr-3 font-mono text-slate-100"
                          >
                            {c.name === "locked_at" && locked ? (
                              <span className="rounded-full bg-rose-500/15 px-2 py-0.5 font-sans text-[10px] font-semibold text-rose-400">
                                Đã khoá
                              </span>
                            ) : (
                              <>
                                {formatCell(row[c.name])}
                                {label != null && (
                                  <span className="ml-1 font-sans text-[10px] font-normal text-slate-500">({String(label)})</span>
                                )}
                              </>
                            )}
                          </td>
                        );
                      })}
                      <td
                        className={`whitespace-nowrap border-b border-white/5 py-1.5 pl-3 pr-3 text-right ${rowBg}`}
                      >
                        <div className="flex items-center justify-end gap-1 font-sans">
                          {rowActionsSupported && (
                            <button
                              className="rounded px-1.5 py-0.5 font-medium text-brand-600 hover:bg-brand-50"
                              onClick={() => setViewingID(pkValue)}
                            >
                              Xem/Sửa
                            </button>
                          )}
                          {isUsersTable && !isReadOnly && (
                            <button
                              className="rounded px-1.5 py-0.5 font-medium text-amber-400 hover:bg-amber-500/10"
                              onClick={() => lockUser(pkValue, locked)}
                            >
                              {locked ? "Mở khoá" : "Khoá"}
                            </button>
                          )}
                          {rowActionsSupported && !isReadOnly && (
                            <button
                              className="rounded px-1.5 py-0.5 font-medium text-rose-400 hover:bg-rose-500/10"
                              onClick={() => remove(pkValue)}
                            >
                              Xoá
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
                {result.rows.length === 0 && (
                  <tr>
                    <td colSpan={result.columns.length + 1} className="py-6 text-center text-slate-500">
                      Không có dữ liệu.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>

          <div className="mt-3 flex items-center justify-between text-xs text-slate-400">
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
  const toast = useToast();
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
      toast.success(`Đã lưu cột "${column}".`);
      load();
      onChanged();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể lưu thay đổi."));
    } finally {
      setSaving(null);
    }
  };

  return (
    <Modal title={`Chi tiết bản ghi — ${table} (pk=${id})`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      {!detail ? (
        <CardSkeleton lines={6} />
      ) : (
        <>
        <div className="divide-y divide-white/5 rounded-xl border border-border">
          {Object.entries(detail.row)
            .filter(([col]) => col !== "_labels")
            .map(([col, value]) => {
              const isPK = col === detail.pk_column;
              const isSensitive = typeof value === "string" && value.includes("mã hoá đầu-cuối");
              const display = typeof value === "object" && value !== null ? JSON.stringify(value) : String(value ?? "");
              const locked = isPK || isSensitive || isReadOnly;
              const label = (detail.row["_labels"] as Record<string, unknown> | undefined)?.[col];
              return (
                <div key={col} className="flex flex-col gap-2 px-3 py-2 sm:flex-row sm:items-center sm:gap-3">
                  <div className="flex shrink-0 items-center gap-1 font-mono text-xs text-slate-400 sm:w-40">
                    {col}
                    {isPK && (
                      <span className="rounded bg-white/10 px-1 py-0.5 font-sans text-[9px] font-semibold uppercase text-slate-400">
                        PK
                      </span>
                    )}
                    {isSensitive && <span title="Dữ liệu mã hoá đầu-cuối">🔒</span>}
                  </div>
                  <div className="flex items-center gap-2">
                    <input
                      className="min-w-0 flex-1 rounded-xl border border-border bg-white/5 px-2 py-1 text-xs text-slate-100 disabled:border-border disabled:bg-white/5 disabled:text-slate-500"
                      defaultValue={display}
                      disabled={locked}
                      onChange={(e) => setEdits((prev) => ({ ...prev, [col]: e.target.value }))}
                    />
                    {label != null && <span className="shrink-0 font-sans text-xs text-slate-500">({String(label)})</span>}
                    {!locked && (
                      <Button variant="secondary" disabled={saving === col} onClick={() => save(col)}>
                        Lưu
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
        </div>
        <div className="pt-3 text-right">
          <Button variant="secondary" onClick={onClose}>
            Đóng
          </Button>
        </div>
        </>
      )}
    </Modal>
  );
}
