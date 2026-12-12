import { useState } from "react";
import { api, ApiError, triggerDownload } from "../lib/api";
import type { CredentialsMode, ExportFormat } from "../lib/types";
import { Button, ErrorBanner, Field, Input, Modal, Select } from "./ui";
import { useToast } from "./Toast";

// Hộp thoại Tùy chọn Xuất Tài liệu (mục 3.1 tài liệu UI/UX) — "Export API Documents".
export default function ExportModal({
  appCode,
  endpointCode,
  onClose,
}: {
  appCode: string;
  endpointCode?: string;
  onClose: () => void;
}) {
  const [format, setFormat] = useState<ExportFormat>("md");
  const [credentials, setCredentials] = useState<CredentialsMode>("masked");
  const [password, setPassword] = useState("");
  const [otp, setOtp] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toast = useToast();

  const isWorkspace = !endpointCode;
  const path = isWorkspace ? `/admin/apps/${appCode}/export` : `/admin/apps/${appCode}/endpoints/${endpointCode}/export`;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      const { blob, filename } = await api.download(path, { format, credentials, password, otp });
      triggerDownload(blob, filename);
      toast.success(`Đã xuất "${filename}".`);
      onClose();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể xuất tài liệu.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal title={isWorkspace ? "Export Toàn Bộ Workspace" : `Export API Doc — ${endpointCode}`} onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={error} />
        <Field label="Định dạng file xuất ra">
          <Select value={format} onChange={(e) => setFormat(e.target.value as ExportFormat)}>
            <option value="md">Markdown (.md)</option>
            <option value="postman">Postman Collection v2.1 (.json)</option>
            <option value="openapi">OpenAPI 3.1 Spec (.yaml)</option>
          </Select>
        </Field>
        <Field label="Chế độ chèn thông tin xác thực">
          <Select value={credentials} onChange={(e) => setCredentials(e.target.value as CredentialsMode)}>
            <option value="masked">An toàn (Masked Secret) — mặc định</option>
            <option value="full">Tích hợp Trực tiếp (Full Credentials)</option>
          </Select>
        </Field>
        {credentials === "full" && (
          <>
            <p className="mb-2 text-xs text-amber-400">
              Chế độ Full Credentials nhúng trực tiếp X-App-Secret thật vào file — yêu cầu xác thực lại mật khẩu/OTP và sẽ được ghi vào Audit
              Log.
            </p>
            <Field label="Mật khẩu Admin">
              <Input type="password" required value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            <Field label="Mã OTP">
              <Input inputMode="numeric" maxLength={6} required value={otp} onChange={(e) => setOtp(e.target.value)} />
            </Field>
          </>
        )}
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" disabled={loading}>
            {loading ? "Đang xuất..." : "Xuất Tài liệu"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
