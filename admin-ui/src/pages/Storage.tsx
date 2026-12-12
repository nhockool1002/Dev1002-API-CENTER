import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import { Button, Card, ErrorBanner, Field, Input } from "../components/ui";
import { CardSkeleton, Skeleton } from "../components/Skeleton";
import { useToast } from "../components/Toast";

interface StorageSettings {
  configured: boolean;
  provider?: string;
  account_id?: string;
  access_key_id?: string;
  secret_configured?: boolean;
  bucket?: string;
  public_base_url?: string;
  endpoint?: string;
  updated_by?: string;
  updated_at?: string;
}

// SCR-08: Cấu hình Lưu trữ (Cloudflare R2) — 1 bucket dùng chung cho toàn hệ thống,
// mỗi ứng dụng sở hữu 1 folder/prefix riêng bên trong bucket đó.
export default function Storage() {
  const [settings, setSettings] = useState<StorageSettings | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = () => {
    api
      .get<StorageSettings>("/admin/storage/settings")
      .then(setSettings)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải cấu hình lưu trữ."));
  };
  useEffect(load, []);

  if (!settings) {
    if (error) return <ErrorBanner message={error} />;
    return (
      <div className="space-y-4">
        <div>
          <Skeleton className="h-5 w-56" />
          <Skeleton className="mt-2 h-3.5 w-96" />
        </div>
        <Card title="Kết nối Bucket R2">
          <CardSkeleton lines={4} />
        </Card>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Cấu hình Lưu trữ (Cloudflare R2)</h1>
        <p className="text-sm text-slate-400">
          Một bucket dùng chung cho toàn hệ thống — mỗi ứng dụng tự động có 1 folder riêng (<code>app_code/</code>) bên trong bucket.
        </p>
      </div>

      <ErrorBanner message={error} />

      {settings.configured && (
        <Card title="Trạng thái hiện tại">
          <dl className="grid grid-cols-1 gap-4 text-sm sm:grid-cols-2">
            <div>
              <dt className="text-xs font-medium text-slate-400">Account ID</dt>
              <dd className="font-mono text-xs">{settings.account_id}</dd>
            </div>
            <div>
              <dt className="text-xs font-medium text-slate-400">Bucket</dt>
              <dd className="font-mono text-xs">{settings.bucket}</dd>
            </div>
            <div>
              <dt className="text-xs font-medium text-slate-400">Endpoint</dt>
              <dd className="font-mono text-xs break-all">{settings.endpoint}</dd>
            </div>
            <div>
              <dt className="text-xs font-medium text-slate-400">Cập nhật lần cuối</dt>
              <dd className="text-xs">
                {settings.updated_at ? new Date(settings.updated_at).toLocaleString("vi-VN") : "—"} bởi {settings.updated_by || "—"}
              </dd>
            </div>
          </dl>
        </Card>
      )}

      <Card title={settings.configured ? "Cập nhật cấu hình" : "Kết nối Bucket R2"}>
        <StorageForm initial={settings} onSaved={load} />
      </Card>
    </div>
  );
}

function StorageForm({ initial, onSaved }: { initial: StorageSettings; onSaved: () => void }) {
  const [accountId, setAccountId] = useState(initial.account_id ?? "");
  const [accessKeyId, setAccessKeyId] = useState(initial.access_key_id ?? "");
  const [secretAccessKey, setSecretAccessKey] = useState("");
  const [bucket, setBucket] = useState(initial.bucket ?? "dev1002-api-center");
  const [publicBaseUrl, setPublicBaseUrl] = useState(initial.public_base_url ?? "");
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const toast = useToast();

  const currentPayload = () => ({
    account_id: accountId,
    access_key_id: accessKeyId,
    secret_access_key: secretAccessKey,
    bucket,
    public_base_url: publicBaseUrl,
  });

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      await api.put("/admin/storage/settings", currentPayload());
      setSecretAccessKey("");
      toast.success("Đã lưu cấu hình lưu trữ.");
      onSaved();
    } catch (err) {
      setError(err instanceof ApiError ? err.fieldErrors.map((f) => f.reason).join(" — ") || err.message : "Không thể lưu cấu hình.");
    } finally {
      setSaving(false);
    }
  };

  const testConnection = async () => {
    setTesting(true);
    setError(null);
    try {
      await api.post("/admin/storage/test", currentPayload());
      toast.success("Kết nối R2 thành công — bucket truy cập được với khóa đã nhập.");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể kiểm tra kết nối.");
    } finally {
      setTesting(false);
    }
  };

  return (
    <form onSubmit={save}>
      <ErrorBanner message={error} />

      <Field label="Cloudflare Account ID">
        <Input required value={accountId} onChange={(e) => setAccountId(e.target.value)} placeholder="a1b2c3d4e5f6..." />
      </Field>
      <Field label="Access Key ID">
        <Input required value={accessKeyId} onChange={(e) => setAccessKeyId(e.target.value)} placeholder="R2 Access Key ID" />
      </Field>
      <Field label={initial.secret_configured ? "Secret Access Key (để trống nếu giữ nguyên khóa cũ)" : "Secret Access Key"}>
        <Input
          type="password"
          required={!initial.secret_configured}
          value={secretAccessKey}
          onChange={(e) => setSecretAccessKey(e.target.value)}
          placeholder={initial.secret_configured ? "••••••••••••" : "R2 Secret Access Key"}
        />
      </Field>
      <Field label="Tên Bucket">
        <Input required value={bucket} onChange={(e) => setBucket(e.target.value)} placeholder="dev1002-api-center" />
      </Field>
      <Field label="Public Base URL (tùy chọn — custom domain hoặc r2.dev)">
        <Input value={publicBaseUrl} onChange={(e) => setPublicBaseUrl(e.target.value)} placeholder="https://files.yourdomain.com" />
      </Field>

      <div className="mt-4 flex flex-wrap gap-2">
        <Button type="button" variant="secondary" disabled={testing} onClick={testConnection}>
          {testing ? "Đang kiểm tra..." : "Kiểm tra kết nối"}
        </Button>
        <Button type="submit" disabled={saving}>
          {saving ? "Đang lưu..." : "Lưu cấu hình"}
        </Button>
      </div>
    </form>
  );
}
