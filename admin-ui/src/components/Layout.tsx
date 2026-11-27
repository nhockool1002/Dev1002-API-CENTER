import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth";

const navItems = [
  { to: "/overview", label: "Tổng quan Hệ thống", code: "SCR-02" },
  { to: "/apps", label: "Danh sách & Tạo App", code: "SCR-03" },
  { to: "/tools/simulator", label: "Signature Simulator", code: "SCR-06" },
  { to: "/logs", label: "Nhật ký & Tra cứu Lỗi", code: "SCR-07" },
];

const superAdminNavItems = [{ to: "/settings/storage", label: "Cấu hình Lưu trữ (R2)", code: "SCR-08" }];

const roleLabel: Record<string, string> = {
  super_admin: "Super Admin",
  app_manager: "App Manager",
  developer: "Developer (Read-Only)",
};

export default function Layout() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();

  return (
    <div className="flex h-screen w-screen overflow-hidden">
      <aside className="flex w-60 shrink-0 flex-col border-r border-slate-200 bg-white">
        <div className="flex h-14 items-center gap-2 border-b border-slate-200 px-4">
          <div className="flex h-7 w-7 items-center justify-center rounded-md bg-brand-600 text-sm font-bold text-white">
            D
          </div>
          <span className="truncate text-sm font-semibold text-slate-800">dev1002-api-center</span>
        </div>
        <nav className="flex-1 space-y-1 overflow-y-auto px-2 py-3">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              className={({ isActive }) =>
                `flex items-center justify-between rounded-md px-3 py-2 text-sm font-medium transition-colors ${
                  isActive ? "bg-brand-50 text-brand-700" : "text-slate-600 hover:bg-slate-100"
                }`
              }
            >
              <span>{item.label}</span>
              <span className="text-[10px] font-mono text-slate-400">{item.code}</span>
            </NavLink>
          ))}
          {user?.role === "super_admin" && (
            <>
              <div className="mt-3 mb-1 px-3 text-[10px] font-semibold uppercase tracking-wide text-slate-400">Hệ thống</div>
              {superAdminNavItems.map((item) => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) =>
                    `flex items-center justify-between rounded-md px-3 py-2 text-sm font-medium transition-colors ${
                      isActive ? "bg-brand-50 text-brand-700" : "text-slate-600 hover:bg-slate-100"
                    }`
                  }
                >
                  <span>{item.label}</span>
                  <span className="text-[10px] font-mono text-slate-400">{item.code}</span>
                </NavLink>
              ))}
            </>
          )}
        </nav>
        <div className="border-t border-slate-200 p-3">
          <div className="truncate text-xs text-slate-500">{user?.email}</div>
          <div className="mb-2 text-[11px] font-medium text-brand-600">{roleLabel[user?.role ?? ""] ?? user?.role}</div>
          <button
            onClick={() => {
              logout();
              navigate("/login");
            }}
            className="w-full rounded-md border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
          >
            Đăng xuất
          </button>
        </div>
      </aside>
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <div className="flex h-14 shrink-0 items-center justify-between border-b border-slate-200 bg-white px-6">
          <div className="text-sm text-slate-500">Control Plane</div>
          <div className="flex items-center gap-2 text-xs text-slate-500">
            <span className="h-2 w-2 rounded-full bg-emerald-500" />
            Hệ thống đang hoạt động
          </div>
        </div>
        <div className="flex-1 overflow-y-auto bg-slate-50 p-6">
          <Outlet />
        </div>
      </main>
    </div>
  );
}
