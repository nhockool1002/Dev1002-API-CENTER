import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { SecurityInfo } from "../lib/types";
import { Button, Card, ErrorBanner, Field, Input, Modal, Select, StatusBadge } from "../components/ui";
import { CardSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";

// SCR-05: Bảo mật & Chữ ký App — xem/sao chép X-App-ID, xoay vòng X-App-Secret
// (Zero-Downtime Secret Rotation), cấu hình Rate Limit & trạng thái ứng dụng.
export default function Security() {
  const { appCode = "" } = useParams();
  const { user } = useAuth();
  const toast = useToast();
  const [info, setInfo] = useState<SecurityInfo | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [showReveal, setShowReveal] = useState(false);
  const [showRotate, setShowRotate] = useState(false);
  const [revealed, setRevealed] = useState<{ secret: string; expiresIn: number } | null>(null);
  const [rotated, setRotated] = useState<{ secret: string; expiresAt: string } | null>(null);

  const canManageSecret = user?.role === "super_admin" || user?.role === "app_manager";
  const canEditStatus = user?.role !== "developer";

  const load = () => {
    api
      .get<SecurityInfo>(`/admin/apps/${appCode}/security`)
      .then(setInfo)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải thông tin bảo mật."));
  };
  useEffect(load, [appCode]);

  useEffect(() => {
    if (!revealed) return;
    const t = setTimeout(() => setRevealed(null), revealed.expiresIn * 1000);
    return () => clearTimeout(t);
  }, [revealed]);

  if (!info) {
    if (error) return <ErrorBanner message={error} />;
    return (
      <div className="space-y-4">
        <Card title="Thông tin Xác thực">
          <CardSkeleton lines={5} />
        </Card>
        <Card title="Cấu hình Giới hạn & Trạng thái">
          <CardSkeleton lines={3} />
        </Card>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Bảo mật & Chữ ký App — {appCode}</h1>
        <p className="text-sm text-slate-400">Quản lý app_id, xem/xoay vòng app_secret, cấu hình Rate Limit & Store ID.</p>
      </div>

      <ErrorBanner message={error} />

      <Card title="Thông tin Xác thực">
        <dl className="grid grid-cols-1 gap-4 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-xs font-medium text-slate-400">X-App-ID (công khai)</dt>
            <dd className="font-mono text-xs break-all">{info.app_id}</dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-slate-400">Trạng thái</dt>
            <dd>
              <StatusBadge status={info.status} />
            </dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-slate-400">Primary App Secret</dt>
            <dd className="font-mono text-xs">{revealed ? revealed.secret : info.app_secret_masked}</dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-slate-400">Rate Limit</dt>
            <dd>{info.rate_limit_rpm} request/phút/thiết bị</dd>
          </div>
          <div>
            <dt className="text-xs font-medium text-slate-400">Secondary Secret (Grace Period)</dt>
            <dd>{info.secondary_secret_active ? `Còn hiệu lực đến ${info.secondary_secret_expires_at}` : "Không có"}</dd>
          </div>
        </dl>
        {canManageSecret && (
          <div className="mt-4 flex flex-wrap gap-2">
            <Button variant="secondary" onClick={() => setShowReveal(true)}>
              Hiện App Secret (60s)
            </Button>
            <Button variant="secondary" onClick={() => setShowRotate(true)}>
              Rotate Secret Key
            </Button>
          </div>
        )}
      </Card>

      <Card title="Cấu hình Giới hạn & Trạng thái">
        <StatusForm appCode={appCode} info={info} disabled={!canEditStatus} onSaved={load} />
      </Card>

      {showReveal && (
        <RevealModal
          appCode={appCode}
          onClose={() => setShowReveal(false)}
          onRevealed={(secret) => {
            setRevealed({ secret, expiresIn: 60 });
            setShowReveal(false);
            toast.success("Đã xác thực — App Secret sẽ tự ẩn sau 60 giây.");
          }}
        />
      )}

      {showRotate && (
        <RotateModal
          appCode={appCode}
          onClose={() => setShowRotate(false)}
          onRotated={(secret, expiresAt) => {
            setRotated({ secret, expiresAt });
            setShowRotate(false);
            toast.success("Đã xoay vòng App Secret thành công.");
            load();
          }}
        />
      )}

      {rotated && (
        <Modal title="Xoay vòng App Secret thành công" onClose={() => setRotated(null)}>
          <p className="mb-3 text-sm text-rose-400">
            Lưu lại App Secret mới ngay — khóa cũ vẫn hoạt động song song đến {rotated.expiresAt}.
          </p>
          <div className="rounded-xl bg-black/30 p-3 font-mono text-xs break-all text-slate-100">{rotated.secret}</div>
          <div className="mt-4 text-right">
            <Button onClick={() => setRotated(null)}>Đã lưu lại, Đóng</Button>
          </div>
        </Modal>
      )}
    </div>
  );
}

function StatusForm({
  appCode,
  info,
  disabled,
  onSaved,
}: {
  appCode: string;
  info: SecurityInfo;
  disabled: boolean;
  onSaved: () => void;
}) {
  const [status, setStatus] = useState(info.status);
  const [rateLimit, setRateLimit] = useState(info.rate_limit_rpm);
  const [saving, setSaving] = useState(false);
  const toast = useToast();

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      await api.put(`/admin/apps/${appCode}/security/status`, { status, rate_limit_rpm: rateLimit });
      toast.success("Đã lưu cấu hình giới hạn & trạng thái.");
      onSaved();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật cấu hình."));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={submit} className="max-w-sm">
      <Field label="Trạng thái ứng dụng">
        <Select disabled={disabled} value={status} onChange={(e) => setStatus(e.target.value as SecurityInfo["status"])}>
          <option value="ACTIVE">ACTIVE</option>
          <option value="MAINTENANCE">MAINTENANCE</option>
          <option value="SUSPENDED">SUSPENDED</option>
        </Select>
      </Field>
      <Field label="Rate Limit (request/phút/thiết bị)">
        <Input type="number" min={1} disabled={disabled} value={rateLimit} onChange={(e) => setRateLimit(Number(e.target.value))} />
      </Field>
      {!disabled && (
        <Button type="submit" disabled={saving}>
          {saving ? "Đang lưu..." : "Lưu cấu hình"}
        </Button>
      )}
    </form>
  );
}

function RevealModal({ appCode, onClose, onRevealed }: { appCode: string; onClose: () => void; onRevealed: (secret: string) => void }) {
  const [password, setPassword] = useState("");
  const [otp, setOtp] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      const result = await api.post<{ app_secret: string }>(`/admin/apps/${appCode}/security/reveal`, { password, otp });
      onRevealed(result.app_secret);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Xác thực thất bại.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal title="Xác thực lại để hiện App Secret" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={error} />
        <Field label="Mật khẩu Admin">
          <Input type="password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Field label="Mã OTP">
          <Input inputMode="numeric" maxLength={6} required value={otp} onChange={(e) => setOtp(e.target.value)} />
        </Field>
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" disabled={loading}>
            {loading ? "Đang xác thực..." : "Xác thực & Hiện khóa"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

function RotateModal({
  appCode,
  onClose,
  onRotated,
}: {
  appCode: string;
  onClose: () => void;
  onRotated: (secret: string, expiresAt: string) => void;
}) {
  const [graceDays, setGraceDays] = useState(14);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      const result = await api.post<{ app_secret: string; secondary_expires_at: string }>(`/admin/apps/${appCode}/security/rotate`, {
        grace_days: graceDays,
      });
      onRotated(result.app_secret, result.secondary_expires_at);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể xoay vòng khóa.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal title="Rotate Secret Key (Zero-Downtime)" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={error} />
        <p className="mb-3 text-xs text-slate-400">
          Khóa hiện tại sẽ chuyển thành Secondary Secret và vẫn hoạt động trong Grace Period đã chọn, trong khi Primary Secret mới được sinh
          ngay lập tức.
        </p>
        <Field label="Grace Period (ngày)">
          <Select value={graceDays} onChange={(e) => setGraceDays(Number(e.target.value))}>
            <option value={7}>7 ngày</option>
            <option value={14}>14 ngày</option>
            <option value={30}>30 ngày</option>
          </Select>
        </Field>
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" variant="danger" disabled={loading}>
            {loading ? "Đang xoay vòng..." : "Xoay vòng Khóa"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
