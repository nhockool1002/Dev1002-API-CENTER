import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import { Button, Card } from "./ui";

interface StorageFile {
  key: string;
  size_bytes: number;
  last_modified: string;
}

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

// Hiển thị folder riêng của ứng dụng bên trong bucket R2 dùng chung (mỗi app một prefix).
export default function StorageFilesPanel({ appCode }: { appCode: string }) {
  const [files, setFiles] = useState<StorageFile[] | null>(null);
  const [prefix, setPrefix] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notConfigured, setNotConfigured] = useState(false);
  const [loading, setLoading] = useState(false);

  const load = () => {
    setLoading(true);
    setError(null);
    setNotConfigured(false);
    api
      .get<{ prefix: string; files: StorageFile[] }>(`/admin/apps/${appCode}/storage/files`)
      .then((res) => {
        setFiles(res.files);
        setPrefix(res.prefix);
      })
      .catch((err) => {
        if (err instanceof ApiError && err.code === "STORAGE_NOT_CONFIGURED") {
          setNotConfigured(true);
        } else {
          setError(err instanceof ApiError ? err.message : "Không thể tải danh sách file.");
        }
      })
      .finally(() => setLoading(false));
  };

  useEffect(load, [appCode]);

  if (notConfigured) return null;

  return (
    <Card
      title={
        <>
          File Lưu trữ (R2) {prefix && <span className="font-mono text-xs font-normal text-slate-500">{prefix}</span>}
        </>
      }
      actions={
        <Button variant="secondary" disabled={loading} onClick={load}>
          {loading ? "Đang tải..." : "Làm mới"}
        </Button>
      }
    >
      {error && <div className="mb-3 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-400">{error}</div>}
      <div className="overflow-x-auto">
      <table className="w-full min-w-[480px] text-xs">
        <thead>
          <tr className="border-b border-white/5 text-left text-slate-400">
            <th className="py-2 pr-4 font-medium whitespace-nowrap">Tên file (Key)</th>
            <th className="py-2 pr-4 font-medium whitespace-nowrap">Dung lượng</th>
            <th className="py-2 font-medium whitespace-nowrap">Cập nhật lúc</th>
          </tr>
        </thead>
        <tbody>
          {files?.map((f) => (
            <tr key={f.key} className="border-b border-white/5">
              <td className="py-2 pr-4 font-mono">{f.key}</td>
              <td className="py-2 pr-4">{formatBytes(f.size_bytes)}</td>
              <td className="py-2">{new Date(f.last_modified).toLocaleString("vi-VN")}</td>
            </tr>
          ))}
          {files && files.length === 0 && (
            <tr>
              <td colSpan={3} className="py-4 text-center text-slate-500">
                Folder này chưa có file nào.
              </td>
            </tr>
          )}
        </tbody>
      </table>
      </div>
    </Card>
  );
}
