import { useEffect, useRef, useState } from "react";
import { api, ApiError, triggerDownload } from "../lib/api";
import { useAuth } from "../lib/auth";
import { Button, Card, ErrorBanner, Input, Modal } from "./ui";
import { Skeleton, TableSkeleton } from "./Skeleton";
import { toastMessageFromApiError, useToast } from "./Toast";

interface StorageFile {
  key: string;
  title: string;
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

function formatUSD(amount: number) {
  if (amount === 0) return "$0.00";
  if (amount < 0.01) return "<$0.01";
  return `$${amount.toFixed(2)}`;
}

function baseName(key: string) {
  return key.split("/").pop() || key;
}

type PreviewKind = "image" | "pdf" | "word" | "unsupported";

const imageExts = new Set(["png", "jpg", "jpeg", "gif", "webp", "svg", "bmp"]);

function previewKind(key: string): PreviewKind {
  const ext = key.split(".").pop()?.toLowerCase() ?? "";
  if (imageExts.has(ext)) return "image";
  if (ext === "pdf") return "pdf";
  if (ext === "docx") return "word";
  return "unsupported";
}

// Hiển thị folder riêng của ứng dụng bên trong bucket R2 dùng chung (mỗi app một prefix).
export default function StorageFilesPanel({ appCode }: { appCode: string }) {
  const { isReadOnly } = useAuth();
  const toast = useToast();
  const [files, setFiles] = useState<StorageFile[] | null>(null);
  const [prefix, setPrefix] = useState("");
  const [totalSizeBytes, setTotalSizeBytes] = useState(0);
  const [objectCount, setObjectCount] = useState(0);
  const [monthlyCostUsd, setMonthlyCostUsd] = useState(0);
  const [search, setSearch] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notConfigured, setNotConfigured] = useState(false);
  const [loading, setLoading] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [previewing, setPreviewing] = useState<StorageFile | null>(null);
  const [deleting, setDeleting] = useState<StorageFile | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const load = () => {
    setLoading(true);
    setError(null);
    setNotConfigured(false);
    api
      .get<{
        prefix: string;
        files: StorageFile[];
        total_size_bytes: number;
        object_count: number;
        estimated_monthly_cost_usd: number;
      }>(`/admin/apps/${appCode}/storage/files`)
      .then((res) => {
        setFiles(res.files);
        setPrefix(res.prefix);
        setTotalSizeBytes(res.total_size_bytes);
        setObjectCount(res.object_count);
        setMonthlyCostUsd(res.estimated_monthly_cost_usd);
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

  const pickFile = () => fileInputRef.current?.click();

  const onFileSelected = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    setUploading(true);
    setError(null);
    try {
      const key = `${prefix}${file.name}`;
      await api.uploadRaw(`/admin/apps/${appCode}/storage/files/content?key=${encodeURIComponent(key)}`, file);
      toast.success(`Đã tải lên "${file.name}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể tải file lên."));
    } finally {
      setUploading(false);
    }
  };

  const confirmDelete = async () => {
    if (!deleting) return;
    setError(null);
    try {
      await api.del(`/admin/apps/${appCode}/storage/files/content?key=${encodeURIComponent(deleting.key)}`);
      toast.success(`Đã xoá "${baseName(deleting.key)}".`);
      setDeleting(null);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể xoá file."));
    }
  };

  if (notConfigured) return null;

  const filtered = (files ?? []).filter((f) => {
    const q = search.toLowerCase();
    return f.key.toLowerCase().includes(q) || f.title.toLowerCase().includes(q);
  });

  return (
    <Card
      title={
        <>
          File Lưu trữ (R2) {prefix && <span className="font-mono text-xs font-normal text-slate-500">{prefix}</span>}
        </>
      }
      actions={
        <>
          {!isReadOnly && (
            <>
              <input ref={fileInputRef} type="file" className="hidden" onChange={onFileSelected} />
              <Button variant="secondary" disabled={uploading || loading} onClick={pickFile}>
                {uploading ? "Đang tải lên..." : "Tải lên"}
              </Button>
            </>
          )}
          <Button variant="secondary" disabled={loading} onClick={load}>
            {loading ? "Đang tải..." : "Làm mới"}
          </Button>
        </>
      }
    >
      {error && <div className="mb-3 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-400">{error}</div>}
      {files && (
        <div className="mb-3 flex flex-wrap gap-4 rounded-xl border border-white/5 bg-white/[0.02] px-3 py-2 text-xs text-slate-400">
          <span>
            Tổng dung lượng: <span className="font-mono text-slate-200">{formatBytes(totalSizeBytes)}</span> ({objectCount} file)
          </span>
          <span>
            Chi phí R2 ước tính/tháng: <span className="font-mono text-slate-200">{formatUSD(monthlyCostUsd)}</span>{" "}
            <span className="text-slate-500">($0.015/GB/tháng, chưa tính hạn mức miễn phí chung của bucket)</span>
          </span>
        </div>
      )}
      {files && files.length > 0 && (
        <div className="mb-3">
          <Input placeholder="Tìm theo tên file hoặc tiêu đề..." value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
      )}
      {files === null ? (
        <TableSkeleton rows={4} cols={4} />
      ) : (
      <div className="overflow-x-auto">
      <table className="w-full min-w-[560px] text-xs">
        <thead>
          <tr className="border-b border-white/5 text-left text-slate-400">
            <th className="py-2 pr-4 font-medium whitespace-nowrap">Tên file (Key)</th>
            <th className="py-2 pr-4 font-medium whitespace-nowrap">Dung lượng</th>
            <th className="py-2 pr-4 font-medium whitespace-nowrap">Cập nhật lúc</th>
            <th className="py-2 font-medium whitespace-nowrap" />
          </tr>
        </thead>
        <tbody>
          {filtered.map((f) => (
            <tr key={f.key} className="border-b border-white/5">
              <td className="py-2 pr-4">
                {f.title && <div className="text-slate-100">{f.title}</div>}
                <div className="font-mono text-slate-500">{f.key}</div>
              </td>
              <td className="py-2 pr-4">{formatBytes(f.size_bytes)}</td>
              <td className="py-2 pr-4">{new Date(f.last_modified).toLocaleString("vi-VN")}</td>
              <td className="py-2 text-right">
                <div className="flex justify-end gap-3">
                  <button className="font-sans font-medium text-brand-600 hover:underline" onClick={() => setPreviewing(f)}>
                    Xem
                  </button>
                  {!isReadOnly && (
                    <button className="font-sans font-medium text-rose-400 hover:underline" onClick={() => setDeleting(f)}>
                      Xoá
                    </button>
                  )}
                </div>
              </td>
            </tr>
          ))}
          {files && files.length > 0 && filtered.length === 0 && (
            <tr>
              <td colSpan={4} className="py-4 text-center text-slate-500">
                Không tìm thấy file phù hợp.
              </td>
            </tr>
          )}
          {files && files.length === 0 && (
            <tr>
              <td colSpan={4} className="py-4 text-center text-slate-500">
                Folder này chưa có file nào.
              </td>
            </tr>
          )}
        </tbody>
      </table>
      </div>
      )}

      {previewing && <FilePreviewModal appCode={appCode} file={previewing} onClose={() => setPreviewing(null)} />}

      {deleting && (
        <Modal title="Xoá file" onClose={() => setDeleting(null)}>
          <p className="text-sm text-slate-300">
            Xoá vĩnh viễn <span className="font-mono text-slate-100">{baseName(deleting.key)}</span> khỏi R2? Thao tác này{" "}
            <span className="font-semibold text-rose-400">không thể hoàn tác</span>.
          </p>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setDeleting(null)}>
              Huỷ
            </Button>
            <Button variant="danger" onClick={confirmDelete}>
              Xoá vĩnh viễn
            </Button>
          </div>
        </Modal>
      )}
    </Card>
  );
}

function FilePreviewModal({ appCode, file, onClose }: { appCode: string; file: StorageFile; onClose: () => void }) {
  const kind = previewKind(file.key);
  const [blob, setBlob] = useState<Blob | null>(null);
  const [imageUrl, setImageUrl] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const wordContainerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    let cancelled = false;
    let objectUrl: string | null = null;
    setLoading(true);
    setError(null);
    setBlob(null);
    setImageUrl(null);

    api
      .downloadGet(`/admin/apps/${appCode}/storage/files/content?key=${encodeURIComponent(file.key)}`)
      .then(async ({ blob: fetched }) => {
        if (cancelled) return;
        setBlob(fetched);
        if (kind === "image" || kind === "pdf") {
          objectUrl = URL.createObjectURL(fetched);
          setImageUrl(objectUrl);
        } else if (kind === "word" && wordContainerRef.current) {
          try {
            const { renderAsync } = await import("docx-preview");
            if (cancelled || !wordContainerRef.current) return;
            wordContainerRef.current.innerHTML = "";
            await renderAsync(fetched, wordContainerRef.current, wordContainerRef.current, { inWrapper: true, ignoreWidth: true });
          } catch {
            if (!cancelled) setError("Không thể xem trước file Word này (chỉ hỗ trợ .docx).");
          }
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof ApiError ? err.message : "Không thể tải file.");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [appCode, file.key]);

  const download = () => {
    if (blob) triggerDownload(blob, baseName(file.key));
  };

  return (
    <Modal title={`Xem trước — ${baseName(file.key)}`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      {loading && <Skeleton className="mb-3 h-56 w-full" />}

      {kind === "image" && imageUrl && (
        <div className="flex justify-center rounded-xl border border-border bg-black/20 p-2">
          <img src={imageUrl} alt={file.key} className="max-h-[65vh] max-w-full rounded-lg object-contain" />
        </div>
      )}

      {kind === "pdf" && imageUrl && (
        <iframe src={imageUrl} title={file.key} className="h-[65vh] w-full rounded-xl border border-border bg-white" />
      )}

      {kind === "word" && (
        <div
          ref={wordContainerRef}
          className="max-h-[65vh] overflow-auto rounded-xl border border-border bg-white p-4 text-sm text-slate-900"
        />
      )}

      {!loading && kind === "unsupported" && (
        <div className="text-sm text-slate-400">Định dạng file này chưa hỗ trợ xem trước — tải xuống để mở bằng ứng dụng phù hợp.</div>
      )}

      <div className="mt-4 flex justify-end gap-2">
        <Button variant="secondary" onClick={onClose}>
          Đóng
        </Button>
        <Button disabled={!blob} onClick={download}>
          Tải xuống
        </Button>
      </div>
    </Modal>
  );
}
