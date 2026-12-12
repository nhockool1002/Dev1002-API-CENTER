import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type {
  LicenseKey,
  LicenseKeysResult,
  LicensePlan,
  LicensePlanType,
  LicenseSubscription,
  LicenseSubscriptionsResult,
} from "../lib/types";
import { Button, Card, ErrorBanner, Field, Input, Modal, Select } from "../components/ui";
import { TableSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";

type Tab = "plans" | "keys" | "subscriptions";

const keyStatusStyles: Record<string, string> = {
  unused: "bg-white/10 text-slate-300",
  active: "bg-emerald-500/15 text-emerald-400",
  revoked: "bg-rose-500/15 text-rose-400",
  expired: "bg-amber-500/15 text-amber-400",
};

const subStatusStyles: Record<string, string> = {
  active: "bg-emerald-500/15 text-emerald-400",
  cancelled: "bg-rose-500/15 text-rose-400",
  expired: "bg-amber-500/15 text-amber-400",
};

function Badge({ value, styles }: { value: string; styles: Record<string, string> }) {
  return (
    <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${styles[value] ?? "bg-white/10 text-slate-300"}`}>
      {value}
    </span>
  );
}

function fmtDate(v: string | null): string {
  return v ? new Date(v).toLocaleString("vi-VN") : "—";
}

// Cấp phép & Quyền sử dụng (License/Entitlement) — CMS cross-app: xem/tạo Plan, phát
// hành/thu hồi Key, tạo/gia hạn/hủy Subscription cho 1 ứng dụng (internal/admin/license.go).
// Hạ tầng MỚI, cộng thêm — chưa app nào gọi tới endpoint Verify, nên không ảnh hưởng các
// app đang kết nối.
export default function LicensePanel() {
  const { appCode = "" } = useParams();
  const { isReadOnly } = useAuth();
  const [tab, setTab] = useState<Tab>("plans");
  const [plans, setPlans] = useState<LicensePlan[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  const loadPlans = () => {
    api
      .get<LicensePlan[]>(`/admin/apps/${appCode}/license/plans`)
      .then(setPlans)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách Plan."));
  };

  useEffect(loadPlans, [appCode]);

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Cấp phép & Quyền sử dụng — {appCode}</h1>
        <p className="text-sm text-slate-400">
          Quản lý Plan, phát hành/thu hồi License Key và Subscription. Mọi quyền truy cập được app xác thực qua Entitlement
          Token ký ngắn hạn phía server — không phải cờ phía client.
        </p>
      </div>

      <ErrorBanner message={error} />

      <div className="flex gap-1 border-b border-border text-sm">
        {([
          ["plans", "Plans"],
          ["keys", "License Keys"],
          ["subscriptions", "Subscriptions"],
        ] as [Tab, string][]).map(([t, label]) => (
          <button
            key={t}
            onClick={() => setTab(t)}
            className={`-mb-px border-b-2 px-3 py-2 font-medium transition-colors ${
              tab === t ? "border-brand-600 text-brand-600" : "border-transparent text-slate-400 hover:text-slate-200"
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === "plans" && <PlansTab appCode={appCode} plans={plans} isReadOnly={isReadOnly} reload={loadPlans} />}
      {tab === "keys" && <KeysTab appCode={appCode} plans={plans ?? []} isReadOnly={isReadOnly} />}
      {tab === "subscriptions" && <SubscriptionsTab appCode={appCode} plans={plans ?? []} isReadOnly={isReadOnly} />}
    </div>
  );
}

// ---------- Plans ----------

function PlansTab({
  appCode,
  plans,
  isReadOnly,
  reload,
}: {
  appCode: string;
  plans: LicensePlan[] | null;
  isReadOnly: boolean;
  reload: () => void;
}) {
  const toast = useToast();
  const [showCreate, setShowCreate] = useState(false);

  const toggleActive = async (plan: LicensePlan) => {
    try {
      await api.patch(`/admin/apps/${appCode}/license/plans/${plan.id}`, { is_active: !plan.is_active });
      toast.success(plan.is_active ? `Đã tắt Plan "${plan.plan_code}".` : `Đã bật Plan "${plan.plan_code}".`);
      reload();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật trạng thái Plan."));
    }
  };

  return (
    <Card
      title="Plans"
      actions={
        !isReadOnly && (
          <Button onClick={() => setShowCreate(true)}>+ Tạo Plan</Button>
        )
      }
    >
      {plans === null ? (
        <TableSkeleton rows={4} cols={7} />
      ) : (
      <div className="overflow-x-auto">
        <table className="w-full min-w-[720px] text-sm">
          <thead>
            <tr className="border-b border-white/5 text-left text-xs text-slate-400">
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Plan Code</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Tên</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Loại</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Max Devices</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Thời hạn</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Trạng thái</th>
              <th className="py-2 font-medium" />
            </tr>
          </thead>
          <tbody>
            {plans?.map((p) => (
              <tr key={p.id} className="border-b border-white/5">
                <td className="py-2 pr-4 font-mono text-xs">{p.plan_code}</td>
                <td className="py-2 pr-4">{p.name}</td>
                <td className="py-2 pr-4 text-xs text-slate-400">{p.type}</td>
                <td className="py-2 pr-4 tabular-nums">{p.max_devices}</td>
                <td className="py-2 pr-4 text-xs text-slate-400">
                  {p.duration_days ? `${p.duration_days} ngày` : "Vĩnh viễn"}
                </td>
                <td className="py-2 pr-4">
                  <span
                    className={`rounded-full px-2 py-0.5 text-xs font-medium ${
                      p.is_active ? "bg-emerald-500/15 text-emerald-400" : "bg-white/10 text-slate-300"
                    }`}
                  >
                    {p.is_active ? "Đang hoạt động" : "Đã tắt"}
                  </span>
                </td>
                <td className="py-2 text-right">
                  {!isReadOnly && (
                    <button className="text-xs font-medium text-brand-600 hover:underline" onClick={() => toggleActive(p)}>
                      {p.is_active ? "Tắt" : "Bật"}
                    </button>
                  )}
                </td>
              </tr>
            ))}
            {plans && plans.length === 0 && (
              <tr>
                <td colSpan={7} className="py-6 text-center text-slate-500">
                  Chưa có Plan nào cho ứng dụng này.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      )}

      {showCreate && (
        <CreatePlanModal
          appCode={appCode}
          onClose={() => setShowCreate(false)}
          onCreated={(planCode) => {
            setShowCreate(false);
            toast.success(`Đã tạo Plan "${planCode}".`);
            reload();
          }}
        />
      )}
    </Card>
  );
}

function CreatePlanModal({
  appCode,
  onClose,
  onCreated,
}: {
  appCode: string;
  onClose: () => void;
  onCreated: (planCode: string) => void;
}) {
  const [planCode, setPlanCode] = useState("");
  const [name, setName] = useState("");
  const [type, setType] = useState<LicensePlanType>("one_time_key");
  const [maxDevices, setMaxDevices] = useState(1);
  const [durationDays, setDurationDays] = useState("");
  const [featureFlags, setFeatureFlags] = useState("{}");
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    let flags: Record<string, unknown> = {};
    try {
      flags = featureFlags.trim() ? JSON.parse(featureFlags) : {};
    } catch {
      setFormError("feature_flags phải là JSON hợp lệ.");
      return;
    }
    setSaving(true);
    setFormError(null);
    try {
      await api.post(`/admin/apps/${appCode}/license/plans`, {
        plan_code: planCode,
        name,
        type,
        max_devices: maxDevices,
        duration_days: durationDays ? Number(durationDays) : null,
        feature_flags: flags,
      });
      onCreated(planCode);
    } catch (err) {
      setFormError(err instanceof ApiError ? err.fieldErrors.map((f) => f.reason).join(" — ") || err.message : "Không thể tạo Plan.");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal title="Tạo Plan Mới" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={formError} />
        <Field label="Plan Code">
          <Input required value={planCode} onChange={(e) => setPlanCode(e.target.value)} placeholder="pro_lifetime" />
        </Field>
        <Field label="Tên hiển thị">
          <Input required value={name} onChange={(e) => setName(e.target.value)} placeholder="Pro - Vĩnh viễn" />
        </Field>
        <Field label="Loại">
          <Select value={type} onChange={(e) => setType(e.target.value as LicensePlanType)}>
            <option value="one_time_key">one_time_key (key dùng 1 lần)</option>
            <option value="subscription">subscription (theo thời hạn)</option>
          </Select>
        </Field>
        <Field label="Max Devices (số thiết bị / key hoặc subscription)">
          <Input
            type="number"
            min={1}
            required
            value={maxDevices}
            onChange={(e) => setMaxDevices(Number(e.target.value))}
          />
        </Field>
        <Field label="Thời hạn (số ngày — để trống nếu vĩnh viễn)">
          <Input type="number" min={1} value={durationDays} onChange={(e) => setDurationDays(e.target.value)} placeholder="365" />
        </Field>
        <Field label="Feature Flags (JSON)">
          <textarea
            value={featureFlags}
            onChange={(e) => setFeatureFlags(e.target.value)}
            rows={3}
            className="w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 font-mono text-xs text-slate-100 focus:border-brand-500 focus:outline-none focus:ring-1 focus:ring-brand-500"
          />
        </Field>
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" disabled={saving}>
            {saving ? "Đang tạo..." : "Tạo Plan"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

// ---------- Keys ----------

function KeysTab({
  appCode,
  plans,
  isReadOnly,
}: {
  appCode: string;
  plans: LicensePlan[];
  isReadOnly: boolean;
}) {
  const toast = useToast();
  const [result, setResult] = useState<LicenseKeysResult | null>(null);
  const [status, setStatus] = useState("");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [showIssue, setShowIssue] = useState(false);

  const load = () => {
    const params = new URLSearchParams({ page: String(page), limit: "50" });
    if (status) params.set("status", status);
    if (q) params.set("q", q);
    api
      .get<LicenseKeysResult>(`/admin/apps/${appCode}/license/keys?${params.toString()}`)
      .then(setResult)
      .catch((err) => toast.error(toastMessageFromApiError(err, "Không thể tải danh sách License Key.")));
  };

  useEffect(load, [appCode, status, page]);

  const search = (e: React.FormEvent) => {
    e.preventDefault();
    setPage(1);
    load();
  };

  const revoke = async (keyCode: string) => {
    const reason = window.prompt(`Lý do thu hồi key "${keyCode}" (bắt buộc, lưu vào nhật ký kiểm toán):`);
    if (!reason) return;
    try {
      await api.post(`/admin/apps/${appCode}/license/keys/${keyCode}/revoke`, { reason });
      toast.success(`Đã thu hồi key "${keyCode}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể thu hồi key."));
    }
  };

  return (
    <Card
      title="License Keys"
      actions={!isReadOnly && <Button onClick={() => setShowIssue(true)}>+ Phát hành Key</Button>}
    >
      <form className="mb-3 flex flex-wrap gap-2" onSubmit={search}>
        <Input
          placeholder="Tìm theo key_code hoặc issued_to_user_id..."
          value={q}
          onChange={(e) => setQ(e.target.value)}
          className="max-w-xs"
        />
        <Select value={status} onChange={(e) => setStatus(e.target.value)} className="max-w-[160px]">
          <option value="">Mọi trạng thái</option>
          <option value="unused">unused</option>
          <option value="active">active</option>
          <option value="revoked">revoked</option>
          <option value="expired">expired</option>
        </Select>
        <Button type="submit" variant="secondary">
          Tìm
        </Button>
      </form>

      {result === null ? (
        <TableSkeleton rows={5} cols={6} />
      ) : (
      <div className="overflow-x-auto">
        <table className="w-full min-w-[900px] text-sm">
          <thead>
            <tr className="border-b border-white/5 text-left text-xs text-slate-400">
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Key Code</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Trạng thái</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Kích hoạt</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Issued To</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Hết hạn</th>
              <th className="py-2 font-medium" />
            </tr>
          </thead>
          <tbody>
            {result?.keys.map((k: LicenseKey) => (
              <tr key={k.id} className="border-b border-white/5">
                <td className="py-2 pr-4 font-mono text-xs">{k.key_code}</td>
                <td className="py-2 pr-4">
                  <Badge value={k.status} styles={keyStatusStyles} />
                </td>
                <td className="py-2 pr-4 tabular-nums text-xs text-slate-400">
                  {k.active_activations} / {k.max_activations}
                </td>
                <td className="py-2 pr-4 font-mono text-xs text-slate-400">{k.issued_to_user_id ?? "—"}</td>
                <td className="py-2 pr-4 text-xs text-slate-400">{fmtDate(k.expires_at)}</td>
                <td className="py-2 text-right">
                  {!isReadOnly && k.status !== "revoked" && (
                    <button className="text-xs font-medium text-rose-400 hover:underline" onClick={() => revoke(k.key_code)}>
                      Thu hồi
                    </button>
                  )}
                </td>
              </tr>
            ))}
            {result && result.keys.length === 0 && (
              <tr>
                <td colSpan={6} className="py-6 text-center text-slate-500">
                  Chưa có License Key nào.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      )}

      {result && (
        <div className="mt-3 flex items-center justify-between text-xs text-slate-400">
          <span>
            Tổng {result.total} key — trang {result.page}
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
      )}

      {showIssue && (
        <IssueKeysModal
          appCode={appCode}
          plans={plans}
          onClose={() => setShowIssue(false)}
          onIssued={() => {
            setShowIssue(false);
            load();
          }}
        />
      )}
    </Card>
  );
}

function IssueKeysModal({
  appCode,
  plans,
  onClose,
  onIssued,
}: {
  appCode: string;
  plans: LicensePlan[];
  onClose: () => void;
  onIssued: () => void;
}) {
  const [planID, setPlanID] = useState(plans[0]?.id ?? "");
  const [count, setCount] = useState(1);
  const [maxActivations, setMaxActivations] = useState(0);
  const [issuedTo, setIssuedTo] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [issuedCodes, setIssuedCodes] = useState<string[] | null>(null);
  const toast = useToast();

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!planID) {
      setFormError("Chọn 1 Plan trước.");
      return;
    }
    setSaving(true);
    setFormError(null);
    try {
      const keys = await api.post<{ key_code: string }[]>(`/admin/apps/${appCode}/license/keys/issue`, {
        plan_id: planID,
        count,
        max_activations: maxActivations || undefined,
        issued_to_user_id: issuedTo || undefined,
      });
      setIssuedCodes(keys.map((k) => k.key_code));
      toast.success(`Đã phát hành ${keys.length} key.`);
    } catch (err) {
      setFormError(err instanceof ApiError ? err.fieldErrors.map((f) => f.reason).join(" — ") || err.message : "Không thể phát hành key.");
    } finally {
      setSaving(false);
    }
  };

  if (issuedCodes) {
    return (
      <Modal title={`Đã phát hành ${issuedCodes.length} key`} onClose={onIssued}>
        <textarea
          readOnly
          value={issuedCodes.join("\n")}
          rows={Math.min(issuedCodes.length, 12)}
          className="w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 font-mono text-xs text-slate-100"
        />
        <div className="mt-4 text-right">
          <Button onClick={onIssued}>Đóng</Button>
        </div>
      </Modal>
    );
  }

  return (
    <Modal title="Phát hành License Key" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={formError} />
        <Field label="Plan">
          <Select required value={planID} onChange={(e) => setPlanID(e.target.value)}>
            {plans.length === 0 && <option value="">(Chưa có Plan nào)</option>}
            {plans.map((p) => (
              <option key={p.id} value={p.id}>
                {p.plan_code} — {p.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Số lượng key (batch)">
          <Input type="number" min={1} max={1000} required value={count} onChange={(e) => setCount(Number(e.target.value))} />
        </Field>
        <Field label="Max Activations / key (để trống = theo max_devices của Plan)">
          <Input
            type="number"
            min={1}
            value={maxActivations || ""}
            onChange={(e) => setMaxActivations(Number(e.target.value))}
          />
        </Field>
        <Field label="Issued To User ID (tùy chọn)">
          <Input value={issuedTo} onChange={(e) => setIssuedTo(e.target.value)} placeholder="user_123" />
        </Field>
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" disabled={saving}>
            {saving ? "Đang phát hành..." : "Phát hành"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

// ---------- Subscriptions ----------

function SubscriptionsTab({
  appCode,
  plans,
  isReadOnly,
}: {
  appCode: string;
  plans: LicensePlan[];
  isReadOnly: boolean;
}) {
  const toast = useToast();
  const [result, setResult] = useState<LicenseSubscriptionsResult | null>(null);
  const [userID, setUserID] = useState("");
  const [status, setStatus] = useState("");
  const [page, setPage] = useState(1);
  const [showCreate, setShowCreate] = useState(false);

  const load = () => {
    const params = new URLSearchParams({ page: String(page), limit: "50" });
    if (status) params.set("status", status);
    if (userID) params.set("user_id", userID);
    api
      .get<LicenseSubscriptionsResult>(`/admin/apps/${appCode}/license/subscriptions?${params.toString()}`)
      .then(setResult)
      .catch((err) => toast.error(toastMessageFromApiError(err, "Không thể tải danh sách Subscription.")));
  };

  useEffect(load, [appCode, status, page]);

  const search = (e: React.FormEvent) => {
    e.preventDefault();
    setPage(1);
    load();
  };

  const extend = async (sub: LicenseSubscription) => {
    const raw = window.prompt(`Gia hạn thêm bao nhiêu ngày cho subscription của "${sub.user_id}"?`, "30");
    if (!raw) return;
    const days = Number(raw);
    if (!Number.isFinite(days) || days < 1) return;
    try {
      await api.post(`/admin/apps/${appCode}/license/subscriptions/${sub.id}/extend`, { extra_days: days });
      toast.success(`Đã gia hạn ${days} ngày cho "${sub.user_id}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể gia hạn Subscription."));
    }
  };

  const revoke = async (sub: LicenseSubscription) => {
    const reason = window.prompt(`Lý do hủy subscription của "${sub.user_id}" (bắt buộc, lưu vào nhật ký kiểm toán):`);
    if (!reason) return;
    try {
      await api.post(`/admin/apps/${appCode}/license/subscriptions/${sub.id}/revoke`, { reason });
      toast.success(`Đã hủy subscription của "${sub.user_id}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể hủy Subscription."));
    }
  };

  return (
    <Card
      title="Subscriptions"
      actions={!isReadOnly && <Button onClick={() => setShowCreate(true)}>+ Tạo Subscription</Button>}
    >
      <form className="mb-3 flex flex-wrap gap-2" onSubmit={search}>
        <Input placeholder="Tìm theo user_id..." value={userID} onChange={(e) => setUserID(e.target.value)} className="max-w-xs" />
        <Select value={status} onChange={(e) => setStatus(e.target.value)} className="max-w-[160px]">
          <option value="">Mọi trạng thái</option>
          <option value="active">active</option>
          <option value="expired">expired</option>
          <option value="cancelled">cancelled</option>
        </Select>
        <Button type="submit" variant="secondary">
          Tìm
        </Button>
      </form>

      {result === null ? (
        <TableSkeleton rows={5} cols={6} />
      ) : (
      <div className="overflow-x-auto">
        <table className="w-full min-w-[800px] text-sm">
          <thead>
            <tr className="border-b border-white/5 text-left text-xs text-slate-400">
              <th className="py-2 pr-4 font-medium whitespace-nowrap">User ID</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Trạng thái</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Bắt đầu</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Hết hạn</th>
              <th className="py-2 pr-4 font-medium whitespace-nowrap">Auto Renew</th>
              <th className="py-2 font-medium" />
            </tr>
          </thead>
          <tbody>
            {result?.subscriptions.map((sub) => (
              <tr key={sub.id} className="border-b border-white/5">
                <td className="py-2 pr-4 font-mono text-xs">{sub.user_id}</td>
                <td className="py-2 pr-4">
                  <Badge value={sub.status} styles={subStatusStyles} />
                </td>
                <td className="py-2 pr-4 text-xs text-slate-400">{fmtDate(sub.started_at)}</td>
                <td className="py-2 pr-4 text-xs text-slate-400">{fmtDate(sub.expires_at)}</td>
                <td className="py-2 pr-4 text-xs text-slate-400">{sub.auto_renew ? "Có" : "Không"}</td>
                <td className="py-2 text-right">
                  {!isReadOnly && sub.status === "active" && (
                    <div className="flex justify-end gap-3 text-xs font-medium">
                      <button className="text-brand-600 hover:underline" onClick={() => extend(sub)}>
                        Gia hạn
                      </button>
                      <button className="text-rose-400 hover:underline" onClick={() => revoke(sub)}>
                        Hủy
                      </button>
                    </div>
                  )}
                </td>
              </tr>
            ))}
            {result && result.subscriptions.length === 0 && (
              <tr>
                <td colSpan={6} className="py-6 text-center text-slate-500">
                  Chưa có Subscription nào.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      )}

      {result && (
        <div className="mt-3 flex items-center justify-between text-xs text-slate-400">
          <span>
            Tổng {result.total} subscription — trang {result.page}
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
      )}

      {showCreate && (
        <CreateSubscriptionModal
          appCode={appCode}
          plans={plans}
          onClose={() => setShowCreate(false)}
          onCreated={(userId) => {
            setShowCreate(false);
            toast.success(`Đã tạo Subscription cho "${userId}".`);
            load();
          }}
        />
      )}
    </Card>
  );
}

function CreateSubscriptionModal({
  appCode,
  plans,
  onClose,
  onCreated,
}: {
  appCode: string;
  plans: LicensePlan[];
  onClose: () => void;
  onCreated: (userId: string) => void;
}) {
  const [userID, setUserID] = useState("");
  const [planID, setPlanID] = useState(plans[0]?.id ?? "");
  const [extraDays, setExtraDays] = useState(30);
  const [autoRenew, setAutoRenew] = useState(false);
  const [source, setSource] = useState("manual");
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!planID) {
      setFormError("Chọn 1 Plan trước.");
      return;
    }
    setSaving(true);
    setFormError(null);
    try {
      await api.post(`/admin/apps/${appCode}/license/subscriptions`, {
        user_id: userID,
        plan_id: planID,
        extra_days: extraDays,
        auto_renew: autoRenew,
        source,
      });
      onCreated(userID);
    } catch (err) {
      setFormError(err instanceof ApiError ? err.fieldErrors.map((f) => f.reason).join(" — ") || err.message : "Không thể tạo Subscription.");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal title="Tạo Subscription" onClose={onClose}>
      <form onSubmit={submit}>
        <ErrorBanner message={formError} />
        <Field label="User ID">
          <Input required value={userID} onChange={(e) => setUserID(e.target.value)} placeholder="user_123" />
        </Field>
        <Field label="Plan">
          <Select required value={planID} onChange={(e) => setPlanID(e.target.value)}>
            {plans.length === 0 && <option value="">(Chưa có Plan nào)</option>}
            {plans.map((p) => (
              <option key={p.id} value={p.id}>
                {p.plan_code} — {p.name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Hiệu lực (số ngày kể từ bây giờ — 0 = vĩnh viễn)">
          <Input type="number" min={0} value={extraDays} onChange={(e) => setExtraDays(Number(e.target.value))} />
        </Field>
        <Field label="Nguồn (source)">
          <Input value={source} onChange={(e) => setSource(e.target.value)} placeholder="manual / promo / store_iap" />
        </Field>
        <label className="mb-3 flex items-center gap-2 text-sm text-slate-300">
          <input type="checkbox" checked={autoRenew} onChange={(e) => setAutoRenew(e.target.checked)} />
          Auto Renew
        </label>
        <div className="mt-4 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onClose}>
            Hủy
          </Button>
          <Button type="submit" disabled={saving}>
            {saving ? "Đang tạo..." : "Tạo Subscription"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
