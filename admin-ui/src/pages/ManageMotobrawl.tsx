import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type { MotobrawlItem, MotobrawlUsersResult, MotobrawlUser } from "../lib/types";
import { Button, Card, ErrorBanner, Field, Input, Modal, Select } from "../components/ui";

// "Quản trị" (CMS) riêng cho app motobrawl: CRUD vật phẩm, điều chỉnh xu, quản lý quyền
// is_admin — xem internal/admin/motobrawl.go. Theo yêu cầu người dùng 2026-12-05.
const ITEM_TYPES = ["bike", "char", "weapon", "gear", "supply", "upgrade", "paint", "suit", "dash"];

type ItemForm = {
  item_code: string;
  type: string;
  name: string;
  price: string;
  sell_price: string;
  stackable: boolean;
  max_level: string;
  stock: string;
  sellable: boolean;
  starter: boolean;
  active: boolean;
  sort_order: string;
  level_prices: string;
};

const emptyForm: ItemForm = {
  item_code: "", type: "bike", name: "", price: "0", sell_price: "0", stackable: false,
  max_level: "0", stock: "", sellable: true, starter: false, active: true, sort_order: "0", level_prices: "",
};

function itemToForm(it: MotobrawlItem): ItemForm {
  return {
    item_code: it.item_code, type: it.type, name: it.name, price: String(it.price), sell_price: String(it.sell_price),
    stackable: it.stackable, max_level: String(it.max_level), stock: it.stock == null ? "" : String(it.stock),
    sellable: it.sellable, starter: it.starter, active: it.active, sort_order: String(it.sort_order),
    level_prices: it.level_prices ? it.level_prices.join(",") : "",
  };
}

export default function ManageMotobrawl() {
  const { appCode = "" } = useParams();
  const { isReadOnly } = useAuth();
  const [tab, setTab] = useState<"items" | "users">("items");

  if (appCode !== "motobrawl") {
    return (
      <Card>
        <p className="text-sm text-slate-400">Màn hình Quản trị hiện chỉ hỗ trợ app motobrawl.</p>
      </Card>
    );
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Quản trị: {appCode}</h1>
        <p className="text-sm text-slate-400">
          CRUD vật phẩm, điều chỉnh xu và quyền quản trị (is_admin) cho người chơi Moto Brawl.
        </p>
      </div>
      <div className="flex gap-2">
        <Button variant={tab === "items" ? "primary" : "secondary"} onClick={() => setTab("items")}>
          Vật phẩm
        </Button>
        <Button variant={tab === "users" ? "primary" : "secondary"} onClick={() => setTab("users")}>
          Người chơi &amp; Xu
        </Button>
      </div>
      {tab === "items" ? <ItemsPanel appCode={appCode} readOnly={isReadOnly} /> : <UsersPanel appCode={appCode} readOnly={isReadOnly} />}
    </div>
  );
}

function ItemsPanel({ appCode, readOnly }: { appCode: string; readOnly: boolean }) {
  const [items, setItems] = useState<MotobrawlItem[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [editing, setEditing] = useState<ItemForm | null>(null);
  const [isNew, setIsNew] = useState(false);
  const [deleting, setDeleting] = useState<string | null>(null);

  const load = () => {
    api
      .get<{ items: MotobrawlItem[] }>(`/admin/apps/${appCode}/motobrawl/items`)
      .then((r) => setItems(r.items))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh mục vật phẩm."));
  };
  useEffect(load, [appCode]);

  const filtered = (items ?? []).filter(
    (it) => it.item_code.toLowerCase().includes(search.toLowerCase()) || it.name.toLowerCase().includes(search.toLowerCase()),
  );

  const save = async () => {
    if (!editing) return;
    const payload = {
      item_code: editing.item_code,
      type: editing.type,
      name: editing.name,
      price: Number(editing.price) || 0,
      sell_price: Number(editing.sell_price) || 0,
      stackable: editing.stackable,
      max_level: Number(editing.max_level) || 0,
      stock: editing.stock === "" ? null : Number(editing.stock),
      sellable: editing.sellable,
      starter: editing.starter,
      active: editing.active,
      sort_order: Number(editing.sort_order) || 0,
      level_prices: editing.level_prices.trim()
        ? editing.level_prices.split(",").map((s) => Number(s.trim())).filter((n) => !Number.isNaN(n))
        : null,
    };
    try {
      if (isNew) {
        await api.post(`/admin/apps/${appCode}/motobrawl/items`, payload);
      } else {
        await api.patch(`/admin/apps/${appCode}/motobrawl/items/${editing.item_code}`, payload);
      }
      setEditing(null);
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể lưu vật phẩm.");
    }
  };

  const remove = async (itemCode: string) => {
    try {
      await api.del(`/admin/apps/${appCode}/motobrawl/items/${itemCode}`);
      setDeleting(null);
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể xoá vật phẩm.");
      setDeleting(null);
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card
        actions={
          !readOnly && (
            <Button
              onClick={() => {
                setIsNew(true);
                setEditing(emptyForm);
              }}
            >
              + Thêm vật phẩm
            </Button>
          )
        }
      >
        <div className="mb-3">
          <Input placeholder="Tìm theo mã hoặc tên..." value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[820px] border-separate border-spacing-0 text-sm">
            <thead>
              <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                <th className="border-b border-border py-2.5 pr-3">Mã</th>
                <th className="border-b border-border py-2.5 pr-3">Loại</th>
                <th className="border-b border-border py-2.5 pr-3">Tên</th>
                <th className="border-b border-border py-2.5 pr-3">Giá</th>
                <th className="border-b border-border py-2.5 pr-3">Giá bán lại</th>
                <th className="border-b border-border py-2.5 pr-3">Kích hoạt</th>
                <th className="border-b border-border py-2.5"></th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((it) => (
                <tr key={it.item_code} className="hover:bg-white/5">
                  <td className="border-b border-white/5 py-2 pr-3 font-mono text-xs text-slate-100">{it.item_code}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{it.type}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-slate-200">{it.name}</td>
                  <td className="border-b border-white/5 py-2 pr-3 tabular-nums text-slate-300">{it.price.toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 pr-3 tabular-nums text-slate-300">{it.sell_price.toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 pr-3">{it.active ? "✓" : "—"}</td>
                  <td className="border-b border-white/5 py-2 text-right">
                    <div className="flex justify-end gap-3 text-xs font-medium">
                      <button className="text-brand-600 hover:underline" onClick={() => { setIsNew(false); setEditing(itemToForm(it)); }}>
                        Sửa
                      </button>
                      {!readOnly && (
                        <button className="text-rose-400 hover:underline" onClick={() => setDeleting(it.item_code)}>
                          Xoá
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>

      {editing && (
        <Modal title={isNew ? "Thêm vật phẩm" : `Sửa vật phẩm: ${editing.item_code}`} onClose={() => setEditing(null)} wide>
          <div className="grid grid-cols-2 gap-x-4">
            <Field label="Mã vật phẩm (item_code)">
              <Input value={editing.item_code} disabled={!isNew} onChange={(e) => setEditing({ ...editing, item_code: e.target.value })} />
            </Field>
            <Field label="Loại (type)">
              <Select value={editing.type} onChange={(e) => setEditing({ ...editing, type: e.target.value })}>
                {ITEM_TYPES.map((t) => (
                  <option key={t} value={t}>{t}</option>
                ))}
              </Select>
            </Field>
            <Field label="Tên hiển thị">
              <Input value={editing.name} onChange={(e) => setEditing({ ...editing, name: e.target.value })} />
            </Field>
            <Field label="Thứ tự hiển thị (sort_order)">
              <Input type="number" value={editing.sort_order} onChange={(e) => setEditing({ ...editing, sort_order: e.target.value })} />
            </Field>
            <Field label="Giá (xu)">
              <Input type="number" value={editing.price} onChange={(e) => setEditing({ ...editing, price: e.target.value })} />
            </Field>
            <Field label="Giá bán lại (xu)">
              <Input type="number" value={editing.sell_price} onChange={(e) => setEditing({ ...editing, sell_price: e.target.value })} />
            </Field>
            <Field label="Số lượng kho (stock) — để trống = không giới hạn">
              <Input type="number" value={editing.stock} onChange={(e) => setEditing({ ...editing, stock: e.target.value })} />
            </Field>
            <Field label="Cấp tối đa (max_level, chỉ dùng cho upgrade)">
              <Input type="number" value={editing.max_level} onChange={(e) => setEditing({ ...editing, max_level: e.target.value })} />
            </Field>
            <Field label="Giá từng cấp (level_prices, phân tách bởi dấu phẩy)">
              <Input placeholder="500,1200,2400,4000,6000,9000" value={editing.level_prices} onChange={(e) => setEditing({ ...editing, level_prices: e.target.value })} />
            </Field>
            <div className="mb-3 flex flex-wrap items-center gap-4 pt-5 text-sm text-slate-200">
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.stackable} onChange={(e) => setEditing({ ...editing, stackable: e.target.checked })} />
                Dùng nhiều lần (stackable)
              </label>
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.sellable} onChange={(e) => setEditing({ ...editing, sellable: e.target.checked })} />
                Bán lại được
              </label>
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.starter} onChange={(e) => setEditing({ ...editing, starter: e.target.checked })} />
                Khởi đầu (cấp sẵn lúc đăng ký)
              </label>
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.active} onChange={(e) => setEditing({ ...editing, active: e.target.checked })} />
                Kích hoạt (hiện trong GET_CATALOG)
              </label>
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setEditing(null)}>Hủy</Button>
            <Button onClick={save} disabled={readOnly || !editing.item_code || !editing.name}>Lưu</Button>
          </div>
        </Modal>
      )}

      {deleting && (
        <Modal title="Xoá vật phẩm?" onClose={() => setDeleting(null)}>
          <p className="mb-4 text-sm text-slate-300">
            Xoá vĩnh viễn vật phẩm <span className="font-mono text-slate-100">{deleting}</span>? Không thể hoàn tác. Nếu
            vật phẩm đang được người chơi sở hữu/trang bị, hệ thống sẽ từ chối — hãy đặt "Kích hoạt" = tắt thay vì xoá.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setDeleting(null)}>Hủy</Button>
            <Button variant="danger" onClick={() => remove(deleting)}>Xoá vĩnh viễn</Button>
          </div>
        </Modal>
      )}
    </>
  );
}

function UsersPanel({ appCode, readOnly }: { appCode: string; readOnly: boolean }) {
  const [result, setResult] = useState<MotobrawlUsersResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [adjusting, setAdjusting] = useState<MotobrawlUser | null>(null);
  const [delta, setDelta] = useState("0");

  const load = () => {
    api
      .get<MotobrawlUsersResult>(`/admin/apps/${appCode}/motobrawl/users?q=${encodeURIComponent(q)}`)
      .then(setResult)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách người chơi."));
  };
  useEffect(load, [appCode, q]);

  const toggleAdmin = async (u: MotobrawlUser) => {
    try {
      await api.patch(`/admin/apps/${appCode}/motobrawl/users/${u.id}/permissions`, { is_admin: !u.is_admin });
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể cập nhật quyền.");
    }
  };

  const submitAdjust = async () => {
    if (!adjusting) return;
    const d = Number(delta);
    if (!d) return;
    try {
      await api.post(`/admin/apps/${appCode}/motobrawl/users/${adjusting.id}/coins`, { delta: d });
      setAdjusting(null);
      setDelta("0");
      load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể điều chỉnh xu.");
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card>
        <div className="mb-3">
          <Input placeholder="Tìm theo username/email..." value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[760px] border-separate border-spacing-0 text-sm">
            <thead>
              <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                <th className="border-b border-border py-2.5 pr-3">Username</th>
                <th className="border-b border-border py-2.5 pr-3">Email</th>
                <th className="border-b border-border py-2.5 pr-3">Xu</th>
                <th className="border-b border-border py-2.5 pr-3">Admin</th>
                <th className="border-b border-border py-2.5 pr-3">Khoá</th>
                <th className="border-b border-border py-2.5"></th>
              </tr>
            </thead>
            <tbody>
              {(result?.users ?? []).map((u) => (
                <tr key={u.id} className="hover:bg-white/5">
                  <td className="border-b border-white/5 py-2 pr-3 text-slate-100">{u.username}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{u.email}</td>
                  <td className="border-b border-white/5 py-2 pr-3 tabular-nums text-slate-300">{u.coins.toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 pr-3">{u.is_admin ? "✓" : "—"}</td>
                  <td className="border-b border-white/5 py-2 pr-3">{u.locked_at ? "🔒" : "—"}</td>
                  <td className="border-b border-white/5 py-2 text-right">
                    {!readOnly && (
                      <div className="flex justify-end gap-3 text-xs font-medium">
                        <button className="text-brand-600 hover:underline" onClick={() => setAdjusting(u)}>
                          Điều chỉnh xu
                        </button>
                        <button className="text-brand-600 hover:underline" onClick={() => toggleAdmin(u)}>
                          {u.is_admin ? "Bỏ admin" : "Cấp admin"}
                        </button>
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {result && <p className="mt-2 text-xs text-slate-500">Tổng {result.total} người chơi.</p>}
      </Card>

      {adjusting && (
        <Modal title={`Điều chỉnh xu: ${adjusting.username}`} onClose={() => setAdjusting(null)}>
          <p className="mb-3 text-sm text-slate-400">Số xu hiện tại: {adjusting.coins.toLocaleString()}</p>
          <Field label="Số xu cộng/trừ (số âm để trừ)">
            <Input type="number" value={delta} onChange={(e) => setDelta(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setAdjusting(null)}>Hủy</Button>
            <Button onClick={submitAdjust}>Xác nhận</Button>
          </div>
        </Modal>
      )}
    </>
  );
}
