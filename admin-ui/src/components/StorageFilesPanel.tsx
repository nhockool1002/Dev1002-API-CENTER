import { useEffect, useRef, useState } from "react";
import { api, ApiError, triggerDownload } from "../lib/api";
import { Button, Card, ErrorBanner, Modal } from "./ui";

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
  const [files, setFiles] = useState<StorageFile[] | null>(null);
  const [prefix, setPrefix] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notConfigured, setNotConfigured] = useState(false);
  const [loading, setLoading] = useState(false);
  const [previewing, setPreviewing] = useState<StorageFile | null>(null);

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
          {files?.map((f) => (
            <tr key={f.key} className="border-b border-white/5">
              <td className="py-2 pr-4 font-mono">{f.key}</td>
              <td className="py-2 pr-4">{formatBytes(f.size_bytes)}</td>
              <td className="py-2 pr-4">{new Date(f.last_modified).toLocaleString("vi-VN")}</td>
              <td className="py-2 text-right">
                <button className="font-sans font-medium text-brand-600 hover:underline" onClick={() => setPreviewing(f)}>
                  Xem
                </button>
              </td>
            </tr>
          ))}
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

      {previewing && <FilePreviewModal appCode={appCode} file={previewing} onClose={() => setPreviewing(null)} />}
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
      {loading && <div className="mb-3 text-sm text-slate-400">Đang tải file...</div>}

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
