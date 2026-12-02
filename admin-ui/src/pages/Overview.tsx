import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import type { OverviewData } from "../lib/types";
import { Card, ErrorBanner, StatusBadge } from "../components/ui";

function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KB", "MB", "GB"];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(1)} ${units[i]}`;
}

function Stat({ label, value, sub }: { label: string; value: string; sub?: string }) {
  return (
    <div className="glass rounded-2xl border border-border bg-surface/80 p-4 shadow-lg shadow-black/20">
      <div className="text-xs font-medium text-slate-400">{label}</div>
      <div className="font-heading mt-1 text-2xl font-semibold text-slate-100">{value}</div>
      {sub && <div className="mt-0.5 text-xs text-slate-500">{sub}</div>}
    </div>
  );
}

// SCR-02: Tổng quan Hệ thống — thống kê lưu lượng tổng hợp, tỷ lệ lỗi theo từng App,
// trạng thái Postgres/Redis.
export default function Overview() {
  const [data, setData] = useState<OverviewData | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api
      .get<OverviewData>("/admin/overview")
      .then(setData)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải dữ liệu."));
  }, []);

  if (error) return <ErrorBanner message={error} />;
  if (!data) return <div className="text-sm text-slate-400">Đang tải...</div>;

  const { requests_24h, apps, redis_used_memory } = data;
  const schemas = data.schemas ?? [];

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Tổng quan Hệ thống</h1>
        <p className="text-sm text-slate-400">Thống kê lưu lượng 24 giờ gần nhất, dung lượng từng Schema và bộ nhớ Redis.</p>
      </div>

      <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
        <Stat label="Tổng Request (24h)" value={requests_24h.total.toLocaleString()} />
        <Stat
          label="Tỷ lệ thành công"
          value={`${requests_24h.success_rate}%`}
          sub={`${requests_24h.failed.toLocaleString()} request lỗi`}
        />
        <Stat label="Độ trễ trung bình" value={`${requests_24h.avg_latency_ms} ms`} sub={`P95: ${requests_24h.p95_latency_ms} ms`} />
        <Stat label="Ứng dụng đang hoạt động" value={`${apps.active}/${apps.total}`} sub={`Redis: ${redis_used_memory}`} />
      </div>

      <Card title="Dung lượng từng Schema (PostgreSQL)">
        <div className="overflow-x-auto">
        <table className="w-full min-w-[560px] text-sm">
          <thead>
            <tr className="border-b border-white/5 text-left text-xs text-slate-400">
              <th className="py-2 pr-4 font-medium whitespace-nowrap">App Code</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Tên ứng dụng</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Schema</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Trạng thái</th>
              <th className="py-2 font-medium whitespace-nowrap">Dung lượng</th>
            </tr>
          </thead>
          <tbody>
            {schemas.map((s) => (
              <tr key={s.app_code} className="border-b border-white/5">
                <td className="py-2 pr-4 font-mono text-xs">{s.app_code}</td>
                <td className="py-2 pr-4">{s.app_name}</td>
                <td className="py-2 pr-4 font-mono text-xs text-slate-400">{s.schema_name}</td>
                <td className="py-2 pr-4">
                  <StatusBadge status={s.status} />
                </td>
                <td className="py-2">{formatBytes(s.size_bytes)}</td>
              </tr>
            ))}
            {schemas.length === 0 && (
              <tr>
                <td colSpan={5} className="py-6 text-center text-slate-500">
                  Chưa có ứng dụng nào.
                </td>
              </tr>
            )}
          </tbody>
        </table>
        </div>
      </Card>
    </div>
  );
}
