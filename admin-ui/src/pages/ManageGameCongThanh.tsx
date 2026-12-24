import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import type { GameCongThanhPlayer, GameCongThanhPlayerDetail, GameCongThanhPlayersResult } from "../lib/types";
import { Button, Card, ErrorBanner, Field, Input, Modal, Select } from "../components/ui";
import { TableSkeleton, CardSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";
import { useAuth } from "../lib/auth";

// "Quản trị" (CMS) riêng cho app gamecongthanh — API 14 ADMIN_GRANT_KIM_NGAN (CMS-only, không
// gọi được từ game client): tìm người chơi, xem số dư + lịch sử quà, cấp quà Kim Ngân (người
// chơi tự CLAIM_GRANT trong game để nhận vào số dư). Xem internal/admin/gamecongthanh.go.
const GRANT_SOURCES = ["topup", "event", "admin"] as const;

export default function ManageGameCongThanh() {
  const { appCode = "" } = useParams();
  const { isReadOnly } = useAuth();
  const toast = useToast();
  const [result, setResult] = useState<GameCongThanhPlayersResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [granting, setGranting] = useState<GameCongThanhPlayer | null>(null);
  const [detail, setDetail] = useState<GameCongThanhPlayer | null>(null);

  if (appCode !== "gamecongthanh") {
    return (
      <Card>
        <p className="text-sm text-slate-400">Màn hình Quản trị hiện chỉ hỗ trợ app gamecongthanh.</p>
      </Card>
    );
  }

  const load = () => {
    const params = new URLSearchParams({ q });
    api
      .get<GameCongThanhPlayersResult>(`/admin/apps/${appCode}/gamecongthanh/players?${params.toString()}`)
      .then(setResult)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách người chơi."));
  };
  useEffect(load, [appCode, q]);

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Quản trị: {appCode}</h1>
        <p className="text-sm text-slate-400">Tìm người chơi, xem số dư + lịch sử quà Kim Ngân, cấp quà mới.</p>
      </div>
      <ErrorBanner message={error} />
      <Card>
        <div className="mb-3">
          <Input placeholder="Tìm theo username/email/tên hiển thị..." value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        {result === null ? (
          <TableSkeleton rows={6} cols={5} />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[720px] border-separate border-spacing-0 text-sm">
              <thead>
                <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                  <th className="border-b border-border py-2.5 pr-3">Username</th>
                  <th className="border-b border-border py-2.5 pr-3">Email</th>
                  <th className="border-b border-border py-2.5 pr-3">Kim Ngân</th>
                  <th className="border-b border-border py-2.5 pr-3">Trạng thái</th>
                  <th className="border-b border-border py-2.5"></th>
                </tr>
              </thead>
              <tbody>
                {(result?.players ?? []).map((p) => (
                  <tr key={p.id} className="hover:bg-white/5">
                    <td className="border-b border-white/5 py-2 pr-3 text-slate-100">{p.username}</td>
                    <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{p.email}</td>
                    <td className="border-b border-white/5 py-2 pr-3 tabular-nums text-slate-300">{p.kim_ngan.toLocaleString()}</td>
                    <td className="border-b border-white/5 py-2 pr-3">{p.status === "locked" ? "🔒 Đã khoá" : "Hoạt động"}</td>
                    <td className="border-b border-white/5 py-2 text-right">
                      <div className="flex justify-end gap-3 text-xs font-medium">
                        <button className="text-brand-600 hover:underline" onClick={() => setDetail(p)}>
                          Chi tiết
                        </button>
                        {!isReadOnly && (
                          <button className="text-brand-600 hover:underline" onClick={() => setGranting(p)}>
                            Cấp quà
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
                {result && result.players.length === 0 && (
                  <tr>
                    <td colSpan={5} className="py-6 text-center text-slate-500">
                      Không tìm thấy người chơi nào.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
        {result && <p className="mt-2 text-xs text-slate-500">Tổng {result.total} người chơi.</p>}
      </Card>

      {granting && (
        <GrantModal
          appCode={appCode}
          player={granting}
          onClose={() => setGranting(null)}
          onDone={() => {
            load();
            toast.success(`Đã cấp quà Kim Ngân cho "${granting.username}".`);
          }}
        />
      )}
      {detail && <PlayerDetailModal appCode={appCode} player={detail} onClose={() => setDetail(null)} />}
    </div>
  );
}

function GrantModal({
  appCode, player, onClose, onDone,
}: { appCode: string; player: GameCongThanhPlayer; onClose: () => void; onDone: () => void }) {
  const [kimNgan, setKimNgan] = useState("100");
  const [reason, setReason] = useState("");
  const [source, setSource] = useState<(typeof GRANT_SOURCES)[number]>("admin");
  const [error, setError] = useState<string | null>(null);

  const valid = Number(kimNgan) >= 1 && Number(kimNgan) <= 100000 && reason.trim().length >= 1 && reason.trim().length <= 120;

  const submit = async () => {
    if (!valid) return;
    try {
      await api.post(`/admin/apps/${appCode}/gamecongthanh/players/grant`, {
        user_id: player.id, kim_ngan: Number(kimNgan), reason: reason.trim(), source,
      });
      onClose();
      onDone();
    } catch (err) {
      setError(toastMessageFromApiError(err, "Không thể cấp quà Kim Ngân."));
    }
  };

  return (
    <Modal title={`Cấp quà Kim Ngân: ${player.username}`} onClose={onClose}>
      <ErrorBanner message={error} />
      <p className="mb-3 text-xs text-slate-500">
        Quà sẽ ở trạng thái "chờ nhận" — người chơi tự nhận (CLAIM_GRANT) trong game để cộng vào số dư.
      </p>
      <Field label="Số Kim Ngân (1-100,000)">
        <Input type="number" value={kimNgan} onChange={(e) => setKimNgan(e.target.value)} />
      </Field>
      <Field label="Lý do (bắt buộc, tối đa 120 ký tự)">
        <Input value={reason} onChange={(e) => setReason(e.target.value)} />
      </Field>
      <Field label="Nguồn">
        <Select value={source} onChange={(e) => setSource(e.target.value as (typeof GRANT_SOURCES)[number])}>
          {GRANT_SOURCES.map((s) => (
            <option key={s} value={s}>{s}</option>
          ))}
        </Select>
      </Field>
      <div className="flex justify-end gap-2 pt-2">
        <Button variant="secondary" onClick={onClose}>Hủy</Button>
        <Button onClick={submit} disabled={!valid}>Cấp quà</Button>
      </div>
    </Modal>
  );
}

function PlayerDetailModal({
  appCode, player, onClose,
}: { appCode: string; player: GameCongThanhPlayer; onClose: () => void }) {
  const [detail, setDetail] = useState<GameCongThanhPlayerDetail | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api
      .get<GameCongThanhPlayerDetail>(`/admin/apps/${appCode}/gamecongthanh/players/detail?user_id=${player.id}`)
      .then(setDetail)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải hồ sơ người chơi."));
  }, [appCode, player.id]);

  return (
    <Modal title={`Hồ sơ: ${player.username}`} onClose={onClose} wide>
      <ErrorBanner message={error} />
      {!detail ? (
        <CardSkeleton lines={6} />
      ) : (
        <div className="space-y-4 text-sm">
          <p className="text-slate-300">
            Kim Ngân hiện có: <span className="tabular-nums text-slate-100">{detail.kim_ngan.toLocaleString()}</span>
          </p>
          <div>
            <h4 className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">
              Lịch sử quà ({detail.grants.length})
            </h4>
            <div className="max-h-64 overflow-y-auto">
              <table className="w-full border-separate border-spacing-0 text-xs">
                <thead>
                  <tr className="text-left text-slate-500">
                    <th className="border-b border-white/5 py-1.5 pr-2">Kim Ngân</th>
                    <th className="border-b border-white/5 py-1.5 pr-2">Lý do</th>
                    <th className="border-b border-white/5 py-1.5 pr-2">Nguồn</th>
                    <th className="border-b border-white/5 py-1.5 pr-2">Trạng thái</th>
                  </tr>
                </thead>
                <tbody>
                  {detail.grants.map((g) => (
                    <tr key={g.id}>
                      <td className="border-b border-white/5 py-1.5 pr-2 tabular-nums text-slate-200">{g.kim_ngan.toLocaleString()}</td>
                      <td className="border-b border-white/5 py-1.5 pr-2 text-slate-300">{g.reason}</td>
                      <td className="border-b border-white/5 py-1.5 pr-2 text-slate-500">{g.source}</td>
                      <td className="border-b border-white/5 py-1.5 pr-2">
                        {g.status === "claimed" ? "Đã nhận" : "Chờ nhận"}
                      </td>
                    </tr>
                  ))}
                  {detail.grants.length === 0 && (
                    <tr><td colSpan={4} className="py-3 text-center text-slate-500">Chưa có quà nào.</td></tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      )}
    </Modal>
  );
}
