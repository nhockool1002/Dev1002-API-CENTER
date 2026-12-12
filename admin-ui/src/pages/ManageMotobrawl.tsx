import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import type {
  MotobrawlItem, MotobrawlUsersResult, MotobrawlUser, MotobrawlUserDetail,
  MotobrawlTask, MotobrawlTournament, MotobrawlEvent,
} from "../lib/types";
import { Button, Card, Combobox, ErrorBanner, Field, Input, Modal, Select, type ComboboxGroup } from "../components/ui";
import { CardSkeleton, TableSkeleton } from "../components/Skeleton";
import { toastMessageFromApiError, useToast } from "../components/Toast";

function Textarea(props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      {...props}
      className={`w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 font-mono text-xs text-slate-100 placeholder:text-slate-500 focus:border-brand-500 focus:outline-none focus:ring-1 focus:ring-brand-500 ${props.className ?? ""}`}
    />
  );
}

// "Quản trị" (CMS) riêng cho app motobrawl: CRUD vật phẩm, điều chỉnh xu, quản lý quyền
// is_admin — xem internal/admin/motobrawl.go. Theo yêu cầu người dùng 2026-12-05.
const ITEM_TYPES = ["bike", "char", "weapon", "gear", "supply", "upgrade", "paint", "suit", "dash"];

// Nhãn tiếng Việt theo đúng tên tab/cột "Loại" trong Sheet nguồn (xem seed-data SQL) — dùng để
// gom nhóm (section) vật phẩm trong Combobox chọn vật phẩm, theo yêu cầu người dùng 2026-12-06.
const TYPE_LABELS: Record<string, string> = {
  bike: "Xe", char: "Nhân vật", weapon: "Vũ khí", gear: "Phụ kiện", supply: "Vật phẩm tiêu hao",
  upgrade: "Nâng cấp", paint: "Màu sơn xe", suit: "Màu áo nhân vật", dash: "Kiểu đồng hồ",
};

// Phân lớp vật phẩm theo loại hình sản phẩm để duyệt/lọc trong CMS — chỉ là cách gom nhóm
// các `type` có sẵn ở tầng UI (không có cột "category" riêng trong DB). Theo yêu cầu người
// dùng 2026-12-05.
const ITEM_CATEGORIES: { key: string; label: string; types: string[] }[] = [
  { key: "character", label: "Nhân vật", types: ["char", "suit"] },
  { key: "vehicle", label: "Xe", types: ["bike", "paint", "dash"] },
  { key: "support", label: "Vật phẩm hỗ trợ", types: ["weapon", "gear", "supply", "upgrade"] },
];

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
  purchasable: boolean;
  sort_order: string;
  level_prices: string;
};

const emptyForm: ItemForm = {
  item_code: "", type: "bike", name: "", price: "0", sell_price: "0", stackable: false,
  max_level: "0", stock: "", sellable: true, starter: false, active: true, purchasable: true, sort_order: "0", level_prices: "",
};

function itemToForm(it: MotobrawlItem): ItemForm {
  return {
    item_code: it.item_code, type: it.type, name: it.name, price: String(it.price), sell_price: String(it.sell_price),
    stackable: it.stackable, max_level: String(it.max_level), stock: it.stock == null ? "" : String(it.stock),
    sellable: it.sellable, starter: it.starter, active: it.active, purchasable: it.purchasable, sort_order: String(it.sort_order),
    level_prices: it.level_prices ? it.level_prices.join(",") : "",
  };
}

type SectionKey = "items" | "users" | "tasks" | "tournaments" | "events" | "mail";

function MenuItem({ active, onClick, children }: { active: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      onClick={onClick}
      className={`block w-full cursor-pointer rounded-lg border-l-2 px-3 py-2 text-left text-sm font-medium transition-colors ${
        active
          ? "border-brand-600 bg-brand-50 text-brand-600"
          : "border-transparent text-slate-300 hover:bg-white/5 hover:text-slate-100"
      }`}
    >
      {children}
    </button>
  );
}

function SubMenuItem({ active, onClick, children }: { active: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      onClick={onClick}
      className={`block w-full cursor-pointer rounded-md px-2.5 py-1.5 text-left text-xs font-medium transition-colors ${
        active ? "bg-brand-50 text-brand-600" : "text-slate-400 hover:bg-white/5 hover:text-slate-200"
      }`}
    >
      {children}
    </button>
  );
}

export default function ManageMotobrawl() {
  const { appCode = "" } = useParams();
  const { isReadOnly } = useAuth();
  const [section, setSection] = useState<SectionKey>("items");
  const [category, setCategory] = useState<string>("all");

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
      <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
        <nav className="w-full shrink-0 space-y-1 lg:w-56">
          <MenuItem active={section === "items"} onClick={() => setSection("items")}>
            Vật phẩm
          </MenuItem>
          {section === "items" && (
            <div className="ml-2 space-y-0.5 border-l border-border pl-2">
              <SubMenuItem active={category === "all"} onClick={() => setCategory("all")}>
                Tất cả
              </SubMenuItem>
              {ITEM_CATEGORIES.map((c) => (
                <SubMenuItem key={c.key} active={category === c.key} onClick={() => setCategory(c.key)}>
                  {c.label}
                </SubMenuItem>
              ))}
            </div>
          )}
          <MenuItem active={section === "users"} onClick={() => setSection("users")}>
            Người chơi &amp; Xu
          </MenuItem>
          <MenuItem active={section === "tasks"} onClick={() => setSection("tasks")}>
            Nhiệm vụ
          </MenuItem>
          <MenuItem active={section === "tournaments"} onClick={() => setSection("tournaments")}>
            Giải đấu
          </MenuItem>
          <MenuItem active={section === "events"} onClick={() => setSection("events")}>
            Sự kiện
          </MenuItem>
          <MenuItem active={section === "mail"} onClick={() => setSection("mail")}>
            Gửi thư
          </MenuItem>
        </nav>
        <div className="min-w-0 flex-1">
          {section === "items" && <ItemsPanel appCode={appCode} readOnly={isReadOnly} category={category} />}
          {section === "users" && <UsersPanel appCode={appCode} readOnly={isReadOnly} />}
          {section === "tasks" && <TasksPanel appCode={appCode} readOnly={isReadOnly} />}
          {section === "tournaments" && <TournamentsPanel appCode={appCode} readOnly={isReadOnly} />}
          {section === "events" && <EventsPanel appCode={appCode} readOnly={isReadOnly} />}
          {section === "mail" && <MailPanel appCode={appCode} readOnly={isReadOnly} />}
        </div>
      </div>
    </div>
  );
}

function ItemsPanel({ appCode, readOnly, category }: { appCode: string; readOnly: boolean; category: string }) {
  const toast = useToast();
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

  const activeCategory = ITEM_CATEGORIES.find((c) => c.key === category);
  const filtered = (items ?? []).filter(
    (it) =>
      (!activeCategory || activeCategory.types.includes(it.type)) &&
      (it.item_code.toLowerCase().includes(search.toLowerCase()) || it.name.toLowerCase().includes(search.toLowerCase())),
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
      purchasable: editing.purchasable,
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
      toast.success(isNew ? `Đã thêm vật phẩm "${editing.item_code}".` : `Đã lưu vật phẩm "${editing.item_code}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể lưu vật phẩm."));
    }
  };

  const remove = async (itemCode: string) => {
    try {
      await api.del(`/admin/apps/${appCode}/motobrawl/items/${itemCode}`);
      setDeleting(null);
      toast.success(`Đã xoá vật phẩm "${itemCode}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể xoá vật phẩm."));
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
        <div className="mb-3 flex items-center justify-between gap-3">
          <h2 className="text-sm font-semibold text-slate-200">{activeCategory ? activeCategory.label : "Tất cả vật phẩm"}</h2>
          <span className="text-xs text-slate-500">{filtered.length} vật phẩm</span>
        </div>
        <div className="mb-3">
          <Input placeholder="Tìm theo mã hoặc tên..." value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        {items === null ? (
          <TableSkeleton rows={6} cols={8} />
        ) : (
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
                <th className="border-b border-border py-2.5 pr-3">Mua được</th>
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
                  <td className="border-b border-white/5 py-2 pr-3">{it.purchasable ? "✓" : "—"}</td>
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
              {filtered.length === 0 && (
                <tr>
                  <td colSpan={8} className="py-6 text-center text-slate-500">
                    Không có vật phẩm nào trong nhóm này.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        )}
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
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.purchasable} onChange={(e) => setEditing({ ...editing, purchasable: e.target.checked })} />
                Mua được bằng xu (tắt = chỉ tặng qua quà/sự kiện)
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
  const toast = useToast();
  const [result, setResult] = useState<MotobrawlUsersResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("");
  const [adjusting, setAdjusting] = useState<MotobrawlUser | null>(null);
  const [delta, setDelta] = useState("0");
  const [adjustNote, setAdjustNote] = useState("");
  const [giving, setGiving] = useState<MotobrawlUser | null>(null);
  const [detail, setDetail] = useState<MotobrawlUser | null>(null);
  const [locking, setLocking] = useState<MotobrawlUser | null>(null);
  const [lockReason, setLockReason] = useState("");

  const load = () => {
    const params = new URLSearchParams({ q, ...(status ? { status } : {}) });
    api
      .get<MotobrawlUsersResult>(`/admin/apps/${appCode}/motobrawl/users?${params.toString()}`)
      .then(setResult)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách người chơi."));
  };
  useEffect(load, [appCode, q, status]);

  const toggleAdmin = async (u: MotobrawlUser) => {
    try {
      await api.patch(`/admin/apps/${appCode}/motobrawl/users/${u.id}/permissions`, { is_admin: !u.is_admin });
      toast.success(u.is_admin ? `Đã bỏ quyền admin của "${u.username}".` : `Đã cấp quyền admin cho "${u.username}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật quyền."));
    }
  };

  const submitAdjust = async () => {
    if (!adjusting) return;
    const d = Number(delta);
    if (!d || adjustNote.trim().length < 3) return;
    try {
      await api.post(`/admin/apps/${appCode}/motobrawl/users/${adjusting.id}/coins`, { delta: d, note: adjustNote.trim() });
      setAdjusting(null);
      setDelta("0");
      setAdjustNote("");
      toast.success(`Đã điều chỉnh ${d > 0 ? "+" : ""}${d.toLocaleString()} xu cho "${adjusting.username}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể điều chỉnh xu."));
    }
  };

  const submitLock = async () => {
    if (!locking) return;
    try {
      if (locking.status === "locked") {
        await api.post(`/admin/apps/${appCode}/users/${locking.id}/unlock`);
        toast.success(`Đã mở khoá tài khoản "${locking.username}".`);
      } else {
        if (lockReason.trim().length < 3) return;
        await api.post(`/admin/apps/${appCode}/users/${locking.id}/lock`, { reason: lockReason.trim() });
        toast.success(`Đã khoá tài khoản "${locking.username}".`);
      }
      setLocking(null);
      setLockReason("");
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể cập nhật trạng thái khoá."));
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card>
        <div className="mb-3 flex flex-wrap gap-2">
          <div className="min-w-[220px] flex-1">
            <Input placeholder="Tìm theo username/email/tên hiển thị..." value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
          <Select className="w-40" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">Mọi trạng thái</option>
            <option value="active">Hoạt động</option>
            <option value="locked">Đã khoá</option>
          </Select>
        </div>
        {result === null ? (
          <TableSkeleton rows={6} cols={6} />
        ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[820px] border-separate border-spacing-0 text-sm">
            <thead>
              <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                <th className="border-b border-border py-2.5 pr-3">Username</th>
                <th className="border-b border-border py-2.5 pr-3">Email</th>
                <th className="border-b border-border py-2.5 pr-3">Xu</th>
                <th className="border-b border-border py-2.5 pr-3">Admin</th>
                <th className="border-b border-border py-2.5 pr-3">Trạng thái</th>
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
                  <td className="border-b border-white/5 py-2 pr-3">{u.status === "locked" ? "🔒 Đã khoá" : "Hoạt động"}</td>
                  <td className="border-b border-white/5 py-2 text-right">
                    <div className="flex flex-wrap justify-end gap-3 text-xs font-medium">
                      <button className="text-brand-600 hover:underline" onClick={() => setDetail(u)}>
                        Chi tiết
                      </button>
                      {!readOnly && (
                        <>
                          <button className="text-brand-600 hover:underline" onClick={() => setGiving(u)}>
                            Tặng vật phẩm
                          </button>
                          <button className="text-brand-600 hover:underline" onClick={() => { setAdjusting(u); setAdjustNote(""); setDelta("0"); }}>
                            Điều chỉnh xu
                          </button>
                          <button className="text-brand-600 hover:underline" onClick={() => toggleAdmin(u)}>
                            {u.is_admin ? "Bỏ admin" : "Cấp admin"}
                          </button>
                          <button className="text-rose-400 hover:underline" onClick={() => { setLocking(u); setLockReason(""); }}>
                            {u.status === "locked" ? "Mở khoá" : "Khoá"}
                          </button>
                        </>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        )}
        {result && <p className="mt-2 text-xs text-slate-500">Tổng {result.total} người chơi.</p>}
      </Card>

      {adjusting && (
        <Modal title={`Điều chỉnh xu: ${adjusting.username}`} onClose={() => setAdjusting(null)}>
          <p className="mb-3 text-sm text-slate-400">Số xu hiện tại: {adjusting.coins.toLocaleString()}</p>
          <Field label="Số xu cộng/trừ (số âm để trừ)">
            <Input type="number" value={delta} onChange={(e) => setDelta(e.target.value)} />
          </Field>
          <Field label="Lý do (bắt buộc, 3-200 ký tự — ghi vào nhật ký quản trị)">
            <Input value={adjustNote} onChange={(e) => setAdjustNote(e.target.value)} />
          </Field>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setAdjusting(null)}>Hủy</Button>
            <Button onClick={submitAdjust} disabled={!Number(delta) || adjustNote.trim().length < 3}>Xác nhận</Button>
          </div>
        </Modal>
      )}

      {locking && (
        <Modal title={locking.status === "locked" ? `Mở khoá: ${locking.username}` : `Khoá tài khoản: ${locking.username}`} onClose={() => setLocking(null)}>
          {locking.status === "locked" ? (
            <p className="text-sm text-slate-300">Mở khoá tài khoản này? Người chơi có thể đăng nhập lại bình thường.</p>
          ) : (
            <>
              <p className="mb-3 text-sm text-slate-300">
                Khoá sẽ huỷ mọi phiên đăng nhập hiện tại; người chơi đăng nhập lại sẽ nhận lỗi tài khoản bị khoá.
              </p>
              <Field label="Lý do khoá (bắt buộc)">
                <Input value={lockReason} onChange={(e) => setLockReason(e.target.value)} />
              </Field>
            </>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setLocking(null)}>Hủy</Button>
            <Button variant={locking.status === "locked" ? "primary" : "danger"} onClick={submitLock} disabled={locking.status !== "locked" && lockReason.trim().length < 3}>
              {locking.status === "locked" ? "Mở khoá" : "Khoá tài khoản"}
            </Button>
          </div>
        </Modal>
      )}

      {giving && <GiveItemModal appCode={appCode} user={giving} onClose={() => setGiving(null)} onDone={load} setError={setError} />}
      {detail && <UserDetailModal appCode={appCode} user={detail} readOnly={readOnly} onClose={() => setDetail(null)} onChanged={load} setError={setError} />}
    </>
  );
}

function GiveItemModal({
  appCode, user, onClose, onDone, setError,
}: { appCode: string; user: MotobrawlUser; onClose: () => void; onDone: () => void; setError: (m: string | null) => void }) {
  const toast = useToast();
  const [catalog, setCatalog] = useState<MotobrawlItem[] | null>(null);
  const [items, setItems] = useState<{ item_code: string; qty: string }[]>([{ item_code: "", qty: "1" }]);
  const [coins, setCoins] = useState("0");
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [note, setNote] = useState("");

  useEffect(() => {
    api
      .get<{ items: MotobrawlItem[] }>(`/admin/apps/${appCode}/motobrawl/items`)
      .then((r) => setCatalog(r.items))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh mục vật phẩm."));
  }, [appCode]);

  const itemGroups: ComboboxGroup[] = useMemo(() => {
    if (!catalog) return [];
    return ITEM_TYPES
      .map((t) => ({
        label: TYPE_LABELS[t] ?? t,
        options: catalog
          .filter((ci) => ci.type === t)
          .map((ci) => ({ value: ci.item_code, label: ci.name, sublabel: ci.item_code })),
      }))
      .filter((g) => g.options.length > 0);
  }, [catalog]);

  const submit = async () => {
    const payloadItems = items
      .filter((it) => it.item_code.trim())
      .map((it) => ({ item_code: it.item_code.trim(), qty: Number(it.qty) || 1 }));
    if (payloadItems.length === 0 || title.trim().length < 1 || note.trim().length < 3) return;
    try {
      await api.post(`/admin/apps/${appCode}/motobrawl/users/give-item`, {
        user_id: user.id, items: payloadItems, coins: Number(coins) || 0, title: title.trim(),
        body: body.trim() || undefined, note: note.trim(),
      });
      onClose();
      toast.success(`Đã tặng vật phẩm cho "${user.username}".`);
      onDone();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể tặng vật phẩm.");
    }
  };

  return (
    <Modal title={`Tặng vật phẩm: ${user.username}`} onClose={onClose} wide>
      <p className="mb-3 text-xs text-slate-500">
        Vật phẩm được gửi qua hộp thư — người chơi mở hộp thư trong game để nhận (CLAIM_MAIL).
      </p>
      {items.map((it, idx) => (
        <div key={idx} className="mb-2 flex gap-2">
          <Combobox
            className="min-w-0 flex-1"
            groups={itemGroups}
            value={it.item_code}
            onChange={(v) => setItems(items.map((x, i) => (i === idx ? { ...x, item_code: v } : x)))}
            placeholder="Tìm vật phẩm theo tên hoặc mã..."
          />
          {/* Bọc trong div width cố định thay vì truyền className="w-24" thẳng vào Input: class
              nền "w-full" có sẵn trong Input (ui.tsx) luôn thắng "w-24" do thứ tự utility width
              trong CSS Tailwind đã build (không theo thứ tự xuất hiện trong className) — bọc 1
              lớp div width cố định thì Input vẫn "w-full" nhưng là 100% CỦA div đó, không còn
              2 class width cùng đè lên 1 phần tử nên hết xung đột. */}
          <div className="w-24 shrink-0">
            <Input
              type="number"
              placeholder="qty"
              value={it.qty}
              onChange={(e) => setItems(items.map((x, i) => (i === idx ? { ...x, qty: e.target.value } : x)))}
            />
          </div>
          <Button variant="secondary" className="shrink-0" onClick={() => setItems(items.filter((_, i) => i !== idx))} disabled={items.length <= 1}>
            Xoá
          </Button>
        </div>
      ))}
      <Button variant="secondary" onClick={() => setItems([...items, { item_code: "", qty: "1" }])}>
        + Thêm vật phẩm
      </Button>
      <div className="mt-4 grid grid-cols-2 gap-x-4">
        <Field label="Xu đính kèm">
          <Input type="number" value={coins} onChange={(e) => setCoins(e.target.value)} />
        </Field>
        <Field label="Tiêu đề thư (bắt buộc)">
          <Input value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
      </div>
      <Field label="Nội dung thư (không bắt buộc)">
        <Input value={body} onChange={(e) => setBody(e.target.value)} />
      </Field>
      <Field label="Lý do nội bộ (bắt buộc, chỉ ghi vào nhật ký quản trị)">
        <Input value={note} onChange={(e) => setNote(e.target.value)} />
      </Field>
      <div className="flex justify-end gap-2 pt-2">
        <Button variant="secondary" onClick={onClose}>Hủy</Button>
        <Button onClick={submit}>Gửi quà</Button>
      </div>
    </Modal>
  );
}

function UserDetailModal({
  appCode, user, readOnly, onClose, onChanged, setError,
}: { appCode: string; user: MotobrawlUser; readOnly: boolean; onClose: () => void; onChanged: () => void; setError: (m: string | null) => void }) {
  const toast = useToast();
  const [detail, setDetail] = useState<MotobrawlUserDetail | null>(null);
  const [taking, setTaking] = useState<{ item_code: string; max: number } | null>(null);
  const [takeQty, setTakeQty] = useState("");
  const [takeNote, setTakeNote] = useState("");

  const load = () => {
    api
      .get<MotobrawlUserDetail>(`/admin/apps/${appCode}/motobrawl/users/detail?user_id=${user.id}`)
      .then(setDetail)
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải hồ sơ người chơi."));
  };
  useEffect(load, [appCode, user.id]);

  const submitTake = async () => {
    if (!taking || takeNote.trim().length < 3) return;
    try {
      await api.post(`/admin/apps/${appCode}/motobrawl/users/take-item`, {
        user_id: user.id, item_code: taking.item_code, qty: Number(takeQty) || undefined, note: takeNote.trim(),
      });
      setTaking(null);
      setTakeNote("");
      toast.success("Đã thu hồi vật phẩm.");
      load();
      onChanged();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể thu hồi vật phẩm.");
    }
  };

  return (
    <Modal title={`Hồ sơ: ${user.username}`} onClose={onClose} wide>
      {!detail ? (
        <CardSkeleton lines={6} />
      ) : (
        <div className="space-y-4 text-sm">
          <div className="flex gap-6 text-slate-300">
            <span>Xu: <span className="tabular-nums text-slate-100">{detail.coins.toLocaleString()}</span></span>
            <span>Trạng thái: {detail.user.status === "locked" ? "🔒 Đã khoá" : "Hoạt động"}</span>
          </div>

          <div>
            <h4 className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">Đang trang bị</h4>
            <div className="flex flex-wrap gap-2 text-xs text-slate-300">
              {Object.entries(detail.equipped).map(([slot, code]) => (
                <span key={slot} className="rounded-full bg-white/5 px-2 py-1">{slot}: <span className="font-mono">{code}</span></span>
              ))}
              {Object.keys(detail.equipped).length === 0 && <span className="text-slate-500">Chưa trang bị gì.</span>}
            </div>
          </div>

          <div>
            <h4 className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">Kho đồ ({detail.items.length})</h4>
            <div className="max-h-48 overflow-y-auto">
              <table className="w-full border-separate border-spacing-0 text-xs">
                <tbody>
                  {detail.items.map((it) => (
                    <tr key={it.item_code} className="hover:bg-white/5">
                      <td className="border-b border-white/5 py-1.5 pr-2 font-mono text-slate-200">{it.item_code}</td>
                      <td className="border-b border-white/5 py-1.5 pr-2 text-slate-500">{it.type}</td>
                      <td className="border-b border-white/5 py-1.5 pr-2 tabular-nums text-slate-300">x{it.qty}</td>
                      <td className="border-b border-white/5 py-1.5 pr-2 text-right">
                        {!readOnly && (
                          <button
                            className="text-rose-400 hover:underline"
                            onClick={() => { setTaking({ item_code: it.item_code, max: it.qty }); setTakeQty(String(it.qty)); setTakeNote(""); }}
                          >
                            Thu hồi
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                  {detail.items.length === 0 && (
                    <tr><td colSpan={4} className="py-3 text-center text-slate-500">Kho đồ trống.</td></tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>

          <div>
            <h4 className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">Thống kê</h4>
            <div className="flex flex-wrap gap-3 text-xs text-slate-300">
              {Object.entries(detail.stats).map(([k, v]) => (
                <span key={k} className="rounded-full bg-white/5 px-2 py-1">{k}: {v}</span>
              ))}
            </div>
          </div>

          <div>
            <h4 className="mb-1.5 text-xs font-semibold uppercase tracking-wide text-slate-500">20 giao dịch xu gần nhất</h4>
            <div className="max-h-40 overflow-y-auto">
              <table className="w-full border-separate border-spacing-0 text-xs">
                <tbody>
                  {detail.transactions.map((t) => (
                    <tr key={t.id}>
                      <td className="border-b border-white/5 py-1 pr-2 text-slate-500">{t.reason}{t.ref ? `/${t.ref}` : ""}</td>
                      <td className={`border-b border-white/5 py-1 pr-2 text-right tabular-nums ${t.delta >= 0 ? "text-emerald-400" : "text-rose-400"}`}>
                        {t.delta >= 0 ? "+" : ""}{t.delta.toLocaleString()}
                      </td>
                      <td className="border-b border-white/5 py-1 text-right tabular-nums text-slate-400">{t.balance_after.toLocaleString()}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      )}

      {taking && (
        <div className="mt-4 rounded-xl border border-rose-500/30 bg-rose-500/5 p-3">
          <p className="mb-2 text-xs text-slate-300">Thu hồi <span className="font-mono">{taking.item_code}</span> (tối đa {taking.max}):</p>
          <div className="mb-2 flex gap-2">
            <Input className="w-24" type="number" value={takeQty} onChange={(e) => setTakeQty(e.target.value)} />
            <Input placeholder="Lý do (bắt buộc)" value={takeNote} onChange={(e) => setTakeNote(e.target.value)} />
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setTaking(null)}>Hủy</Button>
            <Button variant="danger" onClick={submitTake} disabled={takeNote.trim().length < 3}>Thu hồi</Button>
          </div>
        </div>
      )}
    </Modal>
  );
}

const TASK_TYPES = ["daily", "weekly", "achievement"];
const TASK_METRICS = ["races", "wins", "kos", "distance_km", "wheelie_s", "police_escapes", "top3", "map_wins"];

type TaskForm = {
  task_code: string; type: string; title: string; metric: string; target: string; map_id: string;
  reward_coins: string; reward_items: string; active: boolean;
};
const emptyTaskForm: TaskForm = {
  task_code: "", type: "daily", title: "", metric: "races", target: "1", map_id: "",
  reward_coins: "0", reward_items: "[]", active: true,
};
function taskToForm(t: MotobrawlTask): TaskForm {
  return {
    task_code: t.task_code, type: t.type, title: t.title, metric: t.metric, target: String(t.target),
    map_id: t.map_id ?? "", reward_coins: String(t.reward?.coins ?? 0),
    reward_items: JSON.stringify(t.reward?.items ?? [], null, 2), active: t.active,
  };
}

function TasksPanel({ appCode, readOnly }: { appCode: string; readOnly: boolean }) {
  const toast = useToast();
  const [tasks, setTasks] = useState<MotobrawlTask[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<TaskForm | null>(null);
  const [isNew, setIsNew] = useState(false);

  const load = () => {
    api
      .get<{ tasks: MotobrawlTask[] }>(`/admin/apps/${appCode}/motobrawl/tasks`)
      .then((r) => setTasks(r.tasks))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách nhiệm vụ."));
  };
  useEffect(load, [appCode]);

  const save = async () => {
    if (!editing) return;
    let items: unknown;
    try {
      items = JSON.parse(editing.reward_items || "[]");
    } catch {
      setError("Danh sách vật phẩm thưởng (JSON) không hợp lệ.");
      return;
    }
    try {
      await api.put(`/admin/apps/${appCode}/motobrawl/tasks`, {
        task_code: editing.task_code, type: editing.type, title: editing.title, metric: editing.metric,
        target: Number(editing.target) || 1, map_id: editing.map_id || undefined,
        reward: { coins: Number(editing.reward_coins) || 0, items }, active: editing.active,
      });
      setEditing(null);
      toast.success(`Đã lưu nhiệm vụ "${editing.task_code}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể lưu nhiệm vụ."));
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card
        actions={
          !readOnly && (
            <Button onClick={() => { setIsNew(true); setEditing(emptyTaskForm); }}>+ Thêm nhiệm vụ</Button>
          )
        }
      >
        {tasks === null ? (
          <TableSkeleton rows={5} cols={6} />
        ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[720px] border-separate border-spacing-0 text-sm">
            <thead>
              <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                <th className="border-b border-border py-2.5 pr-3">Mã</th>
                <th className="border-b border-border py-2.5 pr-3">Loại</th>
                <th className="border-b border-border py-2.5 pr-3">Tên</th>
                <th className="border-b border-border py-2.5 pr-3">Chỉ số / Mục tiêu</th>
                <th className="border-b border-border py-2.5 pr-3">Bật</th>
                <th className="border-b border-border py-2.5"></th>
              </tr>
            </thead>
            <tbody>
              {(tasks ?? []).map((t) => (
                <tr key={t.task_code} className="hover:bg-white/5">
                  <td className="border-b border-white/5 py-2 pr-3 font-mono text-xs text-slate-100">{t.task_code}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{t.type}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-slate-200">{t.title}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{t.metric} / {t.target}</td>
                  <td className="border-b border-white/5 py-2 pr-3">{t.active ? "✓" : "—"}</td>
                  <td className="border-b border-white/5 py-2 text-right">
                    <button className="text-brand-600 hover:underline text-xs font-medium" onClick={() => { setIsNew(false); setEditing(taskToForm(t)); }}>
                      Sửa
                    </button>
                  </td>
                </tr>
              ))}
              {tasks && tasks.length === 0 && (
                <tr><td colSpan={6} className="py-6 text-center text-slate-500">Chưa có nhiệm vụ nào.</td></tr>
              )}
            </tbody>
          </table>
        </div>
        )}
      </Card>

      {editing && (
        <Modal title={isNew ? "Thêm nhiệm vụ" : `Sửa nhiệm vụ: ${editing.task_code}`} onClose={() => setEditing(null)} wide>
          <div className="grid grid-cols-2 gap-x-4">
            <Field label="Mã nhiệm vụ (task_code)">
              <Input value={editing.task_code} disabled={!isNew} onChange={(e) => setEditing({ ...editing, task_code: e.target.value })} />
            </Field>
            <Field label="Loại (type)">
              <Select value={editing.type} onChange={(e) => setEditing({ ...editing, type: e.target.value })}>
                {TASK_TYPES.map((t) => <option key={t} value={t}>{t}</option>)}
              </Select>
            </Field>
            <Field label="Tên hiển thị">
              <Input value={editing.title} onChange={(e) => setEditing({ ...editing, title: e.target.value })} />
            </Field>
            <Field label="Map (không bắt buộc — chỉ tính trên map này)">
              <Input value={editing.map_id} onChange={(e) => setEditing({ ...editing, map_id: e.target.value })} />
            </Field>
            <Field label="Chỉ số theo dõi (metric)">
              <Select value={editing.metric} onChange={(e) => setEditing({ ...editing, metric: e.target.value })}>
                {TASK_METRICS.map((m) => <option key={m} value={m}>{m}</option>)}
              </Select>
            </Field>
            <Field label="Mục tiêu (target)">
              <Input type="number" value={editing.target} onChange={(e) => setEditing({ ...editing, target: e.target.value })} />
            </Field>
            <Field label="Xu thưởng">
              <Input type="number" value={editing.reward_coins} onChange={(e) => setEditing({ ...editing, reward_coins: e.target.value })} />
            </Field>
            <div className="flex items-center pt-5">
              <label className="flex items-center gap-1.5 text-sm text-slate-200">
                <input type="checkbox" checked={editing.active} onChange={(e) => setEditing({ ...editing, active: e.target.checked })} />
                Bật nhiệm vụ
              </label>
            </div>
          </div>
          <Field label='Vật phẩm thưởng (JSON, ví dụ: [{"item_code":"sayain","qty":1}])'>
            <Textarea rows={3} value={editing.reward_items} onChange={(e) => setEditing({ ...editing, reward_items: e.target.value })} />
          </Field>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setEditing(null)}>Hủy</Button>
            <Button onClick={save} disabled={readOnly || !editing.task_code || !editing.title}>Lưu</Button>
          </div>
        </Modal>
      )}
    </>
  );
}

function toLocalInput(iso: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
function fromLocalInput(local: string): string | undefined {
  if (!local) return undefined;
  const d = new Date(local);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

type TournamentForm = {
  tournament_id: string; name: string; starts_at: string; ends_at: string; entry_fee: string;
  stages: string; rewards: string; allow_retry: boolean; active: boolean;
};
const emptyTournamentForm: TournamentForm = {
  tournament_id: "", name: "", starts_at: "", ends_at: "", entry_fee: "0",
  stages: "[\n  {\"stage\": 1, \"map_id\": \"hem\", \"laps\": 6}\n]",
  rewards: "[\n  {\"rank_from\": 1, \"rank_to\": 1, \"coins\": 20000, \"items\": []}\n]",
  allow_retry: false, active: true,
};
function tournamentToForm(t: MotobrawlTournament): TournamentForm {
  return {
    tournament_id: t.tournament_id, name: t.name, starts_at: toLocalInput(t.starts_at), ends_at: toLocalInput(t.ends_at),
    entry_fee: String(t.entry_fee), stages: JSON.stringify(t.stages, null, 2), rewards: JSON.stringify(t.rewards, null, 2),
    allow_retry: t.allow_retry, active: t.active,
  };
}

function TournamentsPanel({ appCode, readOnly }: { appCode: string; readOnly: boolean }) {
  const toast = useToast();
  const [tournaments, setTournaments] = useState<MotobrawlTournament[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<TournamentForm | null>(null);
  const [isNew, setIsNew] = useState(false);

  const load = () => {
    api
      .get<{ tournaments: MotobrawlTournament[] }>(`/admin/apps/${appCode}/motobrawl/tournaments`)
      .then((r) => setTournaments(r.tournaments))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách giải đấu."));
  };
  useEffect(load, [appCode]);

  const save = async () => {
    if (!editing) return;
    let stages: unknown, rewards: unknown;
    try {
      stages = JSON.parse(editing.stages || "[]");
      rewards = JSON.parse(editing.rewards || "[]");
    } catch {
      setError("Chặng đấu / phần thưởng (JSON) không hợp lệ.");
      return;
    }
    try {
      await api.put(`/admin/apps/${appCode}/motobrawl/tournaments`, {
        tournament_id: editing.tournament_id || undefined, name: editing.name,
        starts_at: fromLocalInput(editing.starts_at), ends_at: fromLocalInput(editing.ends_at),
        entry_fee: Number(editing.entry_fee) || 0, stages, rewards, allow_retry: editing.allow_retry, active: editing.active,
      });
      setEditing(null);
      toast.success(`Đã lưu giải đấu "${editing.name}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể lưu giải đấu."));
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card
        actions={
          !readOnly && (
            <Button onClick={() => { setIsNew(true); setEditing(emptyTournamentForm); }}>+ Thêm giải đấu</Button>
          )
        }
      >
        {tournaments === null ? (
          <TableSkeleton rows={4} cols={6} />
        ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[720px] border-separate border-spacing-0 text-sm">
            <thead>
              <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                <th className="border-b border-border py-2.5 pr-3">Mã</th>
                <th className="border-b border-border py-2.5 pr-3">Tên</th>
                <th className="border-b border-border py-2.5 pr-3">Bắt đầu</th>
                <th className="border-b border-border py-2.5 pr-3">Kết thúc</th>
                <th className="border-b border-border py-2.5 pr-3">Phí</th>
                <th className="border-b border-border py-2.5"></th>
              </tr>
            </thead>
            <tbody>
              {(tournaments ?? []).map((t) => (
                <tr key={t.tournament_id} className="hover:bg-white/5">
                  <td className="border-b border-white/5 py-2 pr-3 font-mono text-xs text-slate-100">{t.tournament_id}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-slate-200">{t.name}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{new Date(t.starts_at).toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{new Date(t.ends_at).toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 pr-3 tabular-nums text-slate-300">{t.entry_fee.toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 text-right">
                    <button className="text-brand-600 hover:underline text-xs font-medium" onClick={() => { setIsNew(false); setEditing(tournamentToForm(t)); }}>
                      Sửa
                    </button>
                  </td>
                </tr>
              ))}
              {tournaments && tournaments.length === 0 && (
                <tr><td colSpan={6} className="py-6 text-center text-slate-500">Chưa có giải đấu nào.</td></tr>
              )}
            </tbody>
          </table>
        </div>
        )}
      </Card>

      {editing && (
        <Modal title={isNew ? "Thêm giải đấu" : `Sửa giải đấu: ${editing.tournament_id}`} onClose={() => setEditing(null)} wide>
          <div className="grid grid-cols-2 gap-x-4">
            <Field label="Tên giải">
              <Input value={editing.name} onChange={(e) => setEditing({ ...editing, name: e.target.value })} />
            </Field>
            <Field label="Phí vào giải (xu)">
              <Input type="number" value={editing.entry_fee} onChange={(e) => setEditing({ ...editing, entry_fee: e.target.value })} />
            </Field>
            <Field label="Bắt đầu">
              <Input type="datetime-local" value={editing.starts_at} onChange={(e) => setEditing({ ...editing, starts_at: e.target.value })} />
            </Field>
            <Field label="Kết thúc">
              <Input type="datetime-local" value={editing.ends_at} onChange={(e) => setEditing({ ...editing, ends_at: e.target.value })} />
            </Field>
            <div className="mb-3 flex items-center gap-4 pt-5 text-sm text-slate-200">
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.allow_retry} onChange={(e) => setEditing({ ...editing, allow_retry: e.target.checked })} />
                Cho đua lại chặng (lấy kết quả tốt nhất)
              </label>
              <label className="flex items-center gap-1.5">
                <input type="checkbox" checked={editing.active} onChange={(e) => setEditing({ ...editing, active: e.target.checked })} />
                Bật
              </label>
            </div>
          </div>
          <Field label='Các chặng (JSON — mảng {"stage","map_id","laps"})'>
            <Textarea rows={4} value={editing.stages} onChange={(e) => setEditing({ ...editing, stages: e.target.value })} />
          </Field>
          <Field label='Thưởng theo hạng (JSON — mảng {"rank_from","rank_to","coins","items"})'>
            <Textarea rows={4} value={editing.rewards} onChange={(e) => setEditing({ ...editing, rewards: e.target.value })} />
          </Field>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setEditing(null)}>Hủy</Button>
            <Button onClick={save} disabled={readOnly}>Lưu</Button>
          </div>
        </Modal>
      )}
    </>
  );
}

const EVENT_TYPES = ["multiplier", "discount", "points"];

type EventForm = {
  event_id: string; name: string; type: string; starts_at: string; ends_at: string; banner: string;
  coin_multiplier: string; shop_discount_pct: string; featured_map: string; milestones: string; active: boolean;
};
const emptyEventForm: EventForm = {
  event_id: "", name: "", type: "points", starts_at: "", ends_at: "", banner: "",
  coin_multiplier: "1", shop_discount_pct: "0", featured_map: "",
  milestones: "[\n  {\"points\": 100, \"coins\": 500, \"items\": []}\n]", active: true,
};
function eventToForm(e: MotobrawlEvent): EventForm {
  return {
    event_id: e.event_id, name: e.name, type: e.type, starts_at: toLocalInput(e.starts_at), ends_at: toLocalInput(e.ends_at),
    banner: e.banner ?? "", coin_multiplier: String(e.effects?.coin_multiplier ?? 1),
    shop_discount_pct: String(e.effects?.shop_discount_pct ?? 0), featured_map: e.effects?.featured_map ?? "",
    milestones: JSON.stringify(e.milestones ?? [], null, 2), active: e.active,
  };
}

function EventsPanel({ appCode, readOnly }: { appCode: string; readOnly: boolean }) {
  const toast = useToast();
  const [events, setEvents] = useState<MotobrawlEvent[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<EventForm | null>(null);
  const [isNew, setIsNew] = useState(false);

  const load = () => {
    api
      .get<{ events: MotobrawlEvent[] }>(`/admin/apps/${appCode}/motobrawl/events`)
      .then((r) => setEvents(r.events))
      .catch((err) => setError(err instanceof ApiError ? err.message : "Không thể tải danh sách sự kiện."));
  };
  useEffect(load, [appCode]);

  const save = async () => {
    if (!editing) return;
    let milestones: unknown;
    try {
      milestones = JSON.parse(editing.milestones || "[]");
    } catch {
      setError("Mốc quà (JSON) không hợp lệ.");
      return;
    }
    try {
      await api.put(`/admin/apps/${appCode}/motobrawl/events`, {
        event_id: editing.event_id || undefined, name: editing.name, type: editing.type,
        starts_at: fromLocalInput(editing.starts_at), ends_at: fromLocalInput(editing.ends_at),
        banner: editing.banner || undefined,
        effects: {
          coin_multiplier: Number(editing.coin_multiplier) || 1,
          shop_discount_pct: Number(editing.shop_discount_pct) || 0,
          featured_map: editing.featured_map || undefined,
        },
        milestones, active: editing.active,
      });
      setEditing(null);
      toast.success(`Đã lưu sự kiện "${editing.name}".`);
      load();
    } catch (err) {
      toast.error(toastMessageFromApiError(err, "Không thể lưu sự kiện."));
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card
        actions={
          !readOnly && (
            <Button onClick={() => { setIsNew(true); setEditing(emptyEventForm); }}>+ Thêm sự kiện</Button>
          )
        }
      >
        {events === null ? (
          <TableSkeleton rows={4} cols={6} />
        ) : (
        <div className="overflow-x-auto">
          <table className="w-full min-w-[720px] border-separate border-spacing-0 text-sm">
            <thead>
              <tr className="text-left text-xs font-medium uppercase tracking-wide text-slate-500">
                <th className="border-b border-border py-2.5 pr-3">Mã</th>
                <th className="border-b border-border py-2.5 pr-3">Tên</th>
                <th className="border-b border-border py-2.5 pr-3">Loại</th>
                <th className="border-b border-border py-2.5 pr-3">Bắt đầu</th>
                <th className="border-b border-border py-2.5 pr-3">Kết thúc</th>
                <th className="border-b border-border py-2.5"></th>
              </tr>
            </thead>
            <tbody>
              {(events ?? []).map((e) => (
                <tr key={e.event_id} className="hover:bg-white/5">
                  <td className="border-b border-white/5 py-2 pr-3 font-mono text-xs text-slate-100">{e.event_id}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-slate-200">{e.name}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{e.type}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{new Date(e.starts_at).toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 pr-3 text-xs text-slate-400">{new Date(e.ends_at).toLocaleString()}</td>
                  <td className="border-b border-white/5 py-2 text-right">
                    <button className="text-brand-600 hover:underline text-xs font-medium" onClick={() => { setIsNew(false); setEditing(eventToForm(e)); }}>
                      Sửa
                    </button>
                  </td>
                </tr>
              ))}
              {events && events.length === 0 && (
                <tr><td colSpan={6} className="py-6 text-center text-slate-500">Chưa có sự kiện nào.</td></tr>
              )}
            </tbody>
          </table>
        </div>
        )}
      </Card>

      {editing && (
        <Modal title={isNew ? "Thêm sự kiện" : `Sửa sự kiện: ${editing.event_id}`} onClose={() => setEditing(null)} wide>
          <div className="grid grid-cols-2 gap-x-4">
            <Field label="Tên sự kiện">
              <Input value={editing.name} onChange={(e) => setEditing({ ...editing, name: e.target.value })} />
            </Field>
            <Field label="Loại (type)">
              <Select value={editing.type} onChange={(e) => setEditing({ ...editing, type: e.target.value })}>
                {EVENT_TYPES.map((t) => <option key={t} value={t}>{t}</option>)}
              </Select>
            </Field>
            <Field label="Bắt đầu">
              <Input type="datetime-local" value={editing.starts_at} onChange={(e) => setEditing({ ...editing, starts_at: e.target.value })} />
            </Field>
            <Field label="Kết thúc">
              <Input type="datetime-local" value={editing.ends_at} onChange={(e) => setEditing({ ...editing, ends_at: e.target.value })} />
            </Field>
            <Field label="Băng thông báo (banner)">
              <Input value={editing.banner} onChange={(e) => setEditing({ ...editing, banner: e.target.value })} />
            </Field>
            <Field label="Map nổi bật (featured_map)">
              <Input value={editing.featured_map} onChange={(e) => setEditing({ ...editing, featured_map: e.target.value })} />
            </Field>
            <Field label="Nhân xu (coin_multiplier, 1-5)">
              <Input type="number" value={editing.coin_multiplier} onChange={(e) => setEditing({ ...editing, coin_multiplier: e.target.value })} />
            </Field>
            <Field label="Giảm giá cửa hàng % (shop_discount_pct, 0-90)">
              <Input type="number" value={editing.shop_discount_pct} onChange={(e) => setEditing({ ...editing, shop_discount_pct: e.target.value })} />
            </Field>
            <div className="flex items-center pt-5">
              <label className="flex items-center gap-1.5 text-sm text-slate-200">
                <input type="checkbox" checked={editing.active} onChange={(e) => setEditing({ ...editing, active: e.target.checked })} />
                Bật
              </label>
            </div>
          </div>
          <Field label='Mốc quà — chỉ áp dụng cho loại "points" (JSON — mảng {"points","coins","items"})'>
            <Textarea rows={4} value={editing.milestones} onChange={(e) => setEditing({ ...editing, milestones: e.target.value })} />
          </Field>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="secondary" onClick={() => setEditing(null)}>Hủy</Button>
            <Button onClick={save} disabled={readOnly || !editing.name}>Lưu</Button>
          </div>
        </Modal>
      )}
    </>
  );
}

function MailPanel({ appCode, readOnly }: { appCode: string; readOnly: boolean }) {
  const toast = useToast();
  const [to, setTo] = useState("all");
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [coins, setCoins] = useState("0");
  const [items, setItems] = useState("[]");
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<{ mail_batch_id: string; recipients: number } | null>(null);
  const [confirming, setConfirming] = useState(false);

  const submit = async () => {
    let parsedItems: unknown;
    try {
      parsedItems = JSON.parse(items || "[]");
    } catch {
      setError("Danh sách vật phẩm (JSON) không hợp lệ.");
      return;
    }
    try {
      const r = await api.post<{ mail_batch_id: string; recipients: number }>(`/admin/apps/${appCode}/motobrawl/mail`, {
        to: to.trim(), title: title.trim(), body: body.trim() || undefined, coins: Number(coins) || 0, items: parsedItems,
      });
      setResult(r);
      setConfirming(false);
      toast.success(`Đã gửi thư cho ${r.recipients} người chơi.`);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể gửi thư.");
      setConfirming(false);
    }
  };

  return (
    <>
      <ErrorBanner message={error} />
      <Card title="Gửi thư hàng loạt">
        <p className="mb-3 text-xs text-slate-500">
          Gửi thư kèm xu/vật phẩm cho một người, một danh sách người (phân tách bởi dấu phẩy), hoặc toàn bộ người chơi.
          Tặng cho một người thì dùng nút "Tặng vật phẩm" ở tab Người chơi &amp; Xu.
        </p>
        <div className="grid grid-cols-2 gap-x-4">
          <Field label='Người nhận ("all" hoặc danh sách username cách nhau bởi dấu phẩy)'>
            <Input value={to} onChange={(e) => setTo(e.target.value)} />
          </Field>
          <Field label="Xu đính kèm">
            <Input type="number" value={coins} onChange={(e) => setCoins(e.target.value)} />
          </Field>
          <Field label="Tiêu đề">
            <Input value={title} onChange={(e) => setTitle(e.target.value)} />
          </Field>
        </div>
        <Field label="Nội dung">
          <Input value={body} onChange={(e) => setBody(e.target.value)} />
        </Field>
        <Field label='Vật phẩm đính kèm (JSON — mảng {"item_code","qty"})'>
          <Textarea rows={3} value={items} onChange={(e) => setItems(e.target.value)} />
        </Field>
        <div className="flex justify-end gap-2 pt-2">
          <Button onClick={() => setConfirming(true)} disabled={readOnly || !to.trim() || !title.trim()}>Gửi thư</Button>
        </div>
        {result && (
          <p className="mt-3 text-sm text-emerald-400">
            Đã gửi thư (mã lô {result.mail_batch_id}) cho {result.recipients} người chơi.
          </p>
        )}
      </Card>

      {confirming && (
        <Modal title="Xác nhận gửi thư" onClose={() => setConfirming(false)}>
          <p className="mb-4 text-sm text-slate-300">
            Gửi thư "{title}" tới <span className="font-mono">{to}</span>
            {to.trim() === "all" ? " — TOÀN BỘ người chơi hiện có" : ""}? Không thể hoàn tác.
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setConfirming(false)}>Hủy</Button>
            <Button onClick={submit}>Xác nhận gửi</Button>
          </div>
        </Modal>
      )}
    </>
  );
}
