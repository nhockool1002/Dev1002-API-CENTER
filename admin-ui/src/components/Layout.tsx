import { useState, type ReactNode } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth";

// Một bộ icon tối giản, cùng stroke-width (1.75), dùng chung cho mọi mục điều hướng —
// giữ nhất quán 1 "icon family" thay vì trộn nhiều phong cách.
function IconOverview() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <path d="M3 13.5h4v7H3zM10 7h4v13.5h-4zM17 10h4v10.5h-4z" />
    </svg>
  );
}
function IconApps() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <rect x="3.5" y="3.5" width="7" height="7" rx="1.5" />
      <rect x="13.5" y="3.5" width="7" height="7" rx="1.5" />
      <rect x="3.5" y="13.5" width="7" height="7" rx="1.5" />
      <rect x="13.5" y="13.5" width="7" height="7" rx="1.5" />
    </svg>
  );
}
function IconSimulator() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M7 9l3 3-3 3M13 15h4" />
    </svg>
  );
}
function IconLogs() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <path d="M6 3.5h9l4.5 4.5V20a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V4.5a1 1 0 0 1 1-1Z" />
      <path d="M8.5 12h7M8.5 15.5h7M8.5 8.5h4" />
    </svg>
  );
}
function IconStorage() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <path d="M7 18a4.5 4.5 0 0 1-.7-8.94 5.5 5.5 0 0 1 10.6-1.56A4 4 0 0 1 17 18H7Z" />
    </svg>
  );
}
function IconLogout() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <path d="M9 21H5a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h4M16 17l5-5-5-5M21 12H9" />
    </svg>
  );
}
function IconMenu() {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4 6h16M4 12h16M4 18h16" />
    </svg>
  );
}

const navItems = [
  { to: "/overview", label: "Tổng quan", icon: IconOverview },
  { to: "/apps", label: "Ứng dụng", icon: IconApps },
  { to: "/tools/simulator", label: "Simulator", icon: IconSimulator },
  { to: "/logs", label: "Nhật ký", icon: IconLogs },
];

const superAdminNavItems = [{ to: "/settings/storage", label: "Lưu trữ (R2)", icon: IconStorage }];

const roleLabel: Record<string, string> = {
  super_admin: "Super Admin",
  app_manager: "App Manager",
  developer: "Developer (Read-Only)",
};

function NavItem({
  to,
  label,
  icon: Icon,
  onNavigate,
}: {
  to: string;
  label: string;
  icon: () => ReactNode;
  onNavigate?: () => void;
}) {
  return (
    <NavLink
      to={to}
      onClick={onNavigate}
      className={({ isActive }) =>
        `group flex items-center gap-2.5 rounded-xl border-l-2 px-2.5 py-2 text-sm font-medium transition-colors ${
          isActive
            ? "border-brand-600 bg-brand-50 text-brand-600"
            : "border-transparent text-slate-300 hover:bg-white/5 hover:text-slate-100"
        }`
      }
    >
      {({ isActive }) => (
        <>
          <span className={`h-4.5 w-4.5 shrink-0 ${isActive ? "text-brand-600" : "text-slate-500 group-hover:text-slate-300"}`}>
            <Icon />
          </span>
          <span className="min-w-0 flex-1 truncate">{label}</span>
        </>
      )}
    </NavLink>
  );
}

export default function Layout() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const [navOpen, setNavOpen] = useState(false);
  const closeNav = () => setNavOpen(false);

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-base">
      {navOpen && (
        <div className="fixed inset-0 z-30 bg-black/60 lg:hidden" onClick={closeNav} aria-hidden="true" />
      )}
      <aside
        className={`glass fixed inset-y-0 left-0 z-40 flex w-64 shrink-0 -translate-x-full flex-col border-r border-border bg-surface/95 transition-transform duration-200 lg:static lg:z-auto lg:translate-x-0 lg:bg-surface/90 ${
          navOpen ? "translate-x-0" : ""
        }`}
      >
        <div className="flex h-14 items-center gap-2.5 border-b border-border px-4">
          <div className="flex h-8 w-8 items-center justify-center rounded-xl bg-brand-600 text-sm font-bold text-slate-900 shadow-[0_0_20px_rgba(57,255,20,0.35)]">
            D
          </div>
          <span className="truncate font-heading text-sm font-semibold text-slate-100">dev1002-api-center</span>
        </div>
        <nav className="flex-1 space-y-1 overflow-y-auto px-2.5 py-3">
          {navItems.map((item) => (
            <NavItem key={item.to} {...item} onNavigate={closeNav} />
          ))}
          {user?.role === "super_admin" && (
            <>
              <div className="mt-3 mb-1 px-3 text-[10px] font-semibold tracking-wide text-slate-500 uppercase">Hệ thống</div>
              {superAdminNavItems.map((item) => (
                <NavItem key={item.to} {...item} onNavigate={closeNav} />
              ))}
            </>
          )}
        </nav>
        <div className="border-t border-border p-3">
          <div className="truncate text-xs text-slate-400">{user?.email}</div>
          <div className="mb-2 text-[11px] font-medium text-brand-600">{roleLabel[user?.role ?? ""] ?? user?.role}</div>
          <button
            onClick={() => {
              logout();
              navigate("/login");
            }}
            className="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-xl border border-border px-3 py-1.5 text-xs font-medium text-slate-300 hover:bg-white/5 hover:text-slate-100"
          >
            <span className="h-3.5 w-3.5">
              <IconLogout />
            </span>
            Đăng xuất
          </button>
        </div>
      </aside>
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <div className="glass flex h-14 shrink-0 items-center justify-between gap-3 border-b border-border bg-surface/80 px-4 sm:px-6">
          <div className="flex min-w-0 items-center gap-3">
            <button
              onClick={() => setNavOpen(true)}
              className="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-slate-300 hover:bg-white/5 hover:text-slate-100 lg:hidden"
              aria-label="Mở menu điều hướng"
            >
              <span className="h-5 w-5">
                <IconMenu />
              </span>
            </button>
            <div className="truncate text-sm text-slate-400">Control Plane</div>
          </div>
          <div className="hidden shrink-0 items-center gap-2 text-xs text-slate-400 sm:flex">
            <span className="h-2 w-2 rounded-full bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.8)]" />
            Hệ thống đang hoạt động
          </div>
        </div>
        <div className="app-backdrop flex-1 overflow-y-auto p-4 sm:p-6">
          <Outlet />
        </div>
      </main>
    </div>
  );
}
