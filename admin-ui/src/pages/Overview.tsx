import { useEffect, useState } from "react";
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import { api, ApiError } from "../lib/api";
import type { OverviewData } from "../lib/types";
import { Card, ErrorBanner, StatusBadge } from "../components/ui";
import { Skeleton, StatCardSkeleton, TableSkeleton } from "../components/Skeleton";

const CHART_COLORS = ["#22d3ee", "#f43f5e", "#a78bfa", "#fbbf24", "#34d399", "#60a5fa", "#f472b6", "#f97316"];

const chartTooltipStyle = {
  background: "rgba(15, 23, 42, 0.95)",
  border: "1px solid rgba(255,255,255,0.1)",
  borderRadius: 12,
  fontSize: 12,
  color: "#e2e8f0",
};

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
  if (!data) {
    return (
      <div className="space-y-6">
        <div>
          <Skeleton className="h-5 w-56" />
          <Skeleton className="mt-2 h-3.5 w-80" />
        </div>
        <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
          {Array.from({ length: 4 }).map((_, i) => (
            <StatCardSkeleton key={i} />
          ))}
        </div>
        <Card title="Request lỗi theo giờ (24h gần nhất)">
          <Skeleton className="h-64 w-full" />
        </Card>
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <Card title="Top mã lỗi (24h gần nhất)">
            <Skeleton className="h-56 w-full" />
          </Card>
          <Card title="Request lỗi theo từng App (24h gần nhất)">
            <Skeleton className="h-56 w-full" />
          </Card>
        </div>
        <Card title="Dung lượng từng Schema (PostgreSQL)">
          <TableSkeleton rows={5} cols={5} />
        </Card>
      </div>
    );
  }

  const { requests_24h, apps, redis_used_memory } = data;
  const schemas = data.schemas ?? [];
  const hourly = (data.hourly_errors ?? []).map((b) => ({
    ...b,
    label: new Date(b.hour).toLocaleTimeString("vi-VN", { hour: "2-digit", minute: "2-digit" }),
  }));
  const topErrors = data.top_error_codes ?? [];
  const byApp = data.errors_by_app_24h ?? [];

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

      <Card title="Request lỗi theo giờ (24h gần nhất)">
        {hourly.every((b) => b.error_count === 0) ? (
          <div className="py-8 text-center text-sm text-slate-500">Không có request lỗi nào trong 24h gần nhất.</div>
        ) : (
          <div className="h-64 w-full">
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={hourly} margin={{ top: 8, right: 8, left: -16, bottom: 0 }}>
                <defs>
                  <linearGradient id="failedGrad" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="5%" stopColor="#f43f5e" stopOpacity={0.4} />
                    <stop offset="95%" stopColor="#f43f5e" stopOpacity={0} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.06)" vertical={false} />
                <XAxis dataKey="label" stroke="#64748b" fontSize={11} tickLine={false} axisLine={false} />
                <YAxis stroke="#64748b" fontSize={11} tickLine={false} axisLine={false} allowDecimals={false} />
                <Tooltip contentStyle={chartTooltipStyle} labelStyle={{ color: "#94a3b8" }} />
                <Area type="monotone" dataKey="error_count" name="Request lỗi" stroke="#f43f5e" fill="url(#failedGrad)" />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        )}
      </Card>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Top mã lỗi (24h gần nhất)">
          {topErrors.length === 0 ? (
            <div className="py-8 text-center text-sm text-slate-500">Không có lỗi nào trong 24h gần nhất.</div>
          ) : (
            <div className="flex flex-col gap-4 sm:flex-row sm:items-center">
              <div className="h-56 w-full sm:w-1/2">
                <ResponsiveContainer width="100%" height="100%">
                  <PieChart>
                    <Pie data={topErrors} dataKey="count" nameKey="error_code" innerRadius={45} outerRadius={75} paddingAngle={2}>
                      {topErrors.map((_, i) => (
                        <Cell key={i} fill={CHART_COLORS[i % CHART_COLORS.length]} />
                      ))}
                    </Pie>
                    <Tooltip contentStyle={chartTooltipStyle} />
                  </PieChart>
                </ResponsiveContainer>
              </div>
              <ul className="w-full space-y-1.5 text-xs sm:w-1/2">
                {topErrors.map((e, i) => (
                  <li key={e.error_code} className="flex items-center justify-between gap-2">
                    <span className="flex items-center gap-1.5 truncate font-mono text-slate-300">
                      <span
                        className="inline-block h-2 w-2 shrink-0 rounded-full"
                        style={{ background: CHART_COLORS[i % CHART_COLORS.length] }}
                      />
                      {e.error_code}
                    </span>
                    <span className="shrink-0 font-semibold text-slate-100">{e.count.toLocaleString()}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </Card>

        <Card title="Request lỗi theo từng App (24h gần nhất)">
          {byApp.length === 0 ? (
            <div className="py-8 text-center text-sm text-slate-500">Không có request lỗi nào trong 24h gần nhất.</div>
          ) : (
            <div className="h-56 w-full">
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={byApp} layout="vertical" margin={{ top: 0, right: 8, left: 8, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.06)" horizontal={false} />
                  <XAxis type="number" stroke="#64748b" fontSize={11} tickLine={false} axisLine={false} allowDecimals={false} />
                  <YAxis dataKey="app_code" type="category" stroke="#64748b" fontSize={11} tickLine={false} axisLine={false} width={70} />
                  <Tooltip contentStyle={chartTooltipStyle} labelStyle={{ color: "#94a3b8" }} cursor={{ fill: "rgba(255,255,255,0.04)" }} />
                  <Bar dataKey="error_count" name="Request lỗi" fill="#f43f5e" radius={[0, 6, 6, 0]} />
                </BarChart>
              </ResponsiveContainer>
            </div>
          )}
        </Card>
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
