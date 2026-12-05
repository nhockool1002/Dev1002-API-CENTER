import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";

export function Card({ title, actions, children }: { title?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="glass rounded-2xl border border-border bg-surface/80 shadow-lg shadow-black/20">
      {(title || actions) && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-white/5 px-4 py-3">
          <h2 className="font-heading text-sm font-semibold text-slate-100">{title}</h2>
          <div className="flex flex-wrap gap-2">{actions}</div>
        </div>
      )}
      <div className="p-4">{children}</div>
    </div>
  );
}

const statusStyles: Record<string, string> = {
  ACTIVE: "bg-emerald-500/15 text-emerald-400",
  MAINTENANCE: "bg-amber-500/15 text-amber-400",
  SUSPENDED: "bg-rose-500/15 text-rose-400",
};

export function StatusBadge({ status }: { status: string }) {
  return (
    <span className={`rounded-full px-2 py-0.5 text-xs font-medium ${statusStyles[status] ?? "bg-white/10 text-slate-300"}`}>
      {status}
    </span>
  );
}

export function ErrorBanner({ message }: { message: string | null }) {
  if (!message) return null;
  return (
    <div className="mb-4 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-400">{message}</div>
  );
}

export function Button({
  children,
  variant = "primary",
  className = "",
  ...rest
}: React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" | "danger" }) {
  const styles = {
    primary: "bg-brand-600 text-slate-900 hover:bg-brand-700 disabled:bg-slate-700 disabled:text-slate-500",
    secondary: "border border-border text-slate-100 hover:bg-white/5 disabled:text-slate-600",
    danger: "bg-rose-600 text-white hover:bg-rose-700 disabled:bg-slate-700 disabled:text-slate-500",
  }[variant];
  return (
    <button
      className={`inline-flex cursor-pointer items-center gap-1.5 rounded-xl px-3 py-1.5 text-sm font-medium transition-colors [touch-action:manipulation] disabled:cursor-not-allowed ${styles} ${className}`}
      {...rest}
    >
      {children}
    </button>
  );
}

export function Input(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      {...props}
      className={`w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 text-sm text-slate-100 placeholder:text-slate-500 focus:border-brand-500 focus:outline-none focus:ring-1 focus:ring-brand-500 disabled:text-slate-500 ${props.className ?? ""}`}
    />
  );
}

export function Select(props: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select
      {...props}
      className={`w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 text-sm text-slate-100 focus:border-brand-500 focus:outline-none focus:ring-1 focus:ring-brand-500 ${props.className ?? ""}`}
    />
  );
}

export interface ComboboxOption {
  value: string;
  label: string;
  sublabel?: string;
}
export interface ComboboxGroup {
  label: string;
  options: ComboboxOption[];
}

// Combobox: select gộp theo nhóm (section) + gõ để lọc nhanh (autocomplete), theo yêu cầu
// người dùng 2026-12-06 cho dropdown chọn vật phẩm trong modal "Tặng vật phẩm" — danh mục
// ~80 món, select phẳng khó tìm.
export function Combobox({
  groups,
  value,
  onChange,
  placeholder = "Tìm kiếm...",
  className = "",
}: {
  groups: ComboboxGroup[];
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);

  const selected = useMemo(() => {
    for (const g of groups) {
      const found = g.options.find((o) => o.value === value);
      if (found) return found;
    }
    return null;
  }, [groups, value]);

  useEffect(() => {
    if (!open) setQuery(selected ? selected.label : "");
  }, [selected, open]);

  useEffect(() => {
    if (!open) return;
    function onDocClick(e: MouseEvent) {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, [open]);

  const q = query.trim().toLowerCase();
  const filteredGroups = groups
    .map((g) => ({
      label: g.label,
      options: !q
        ? g.options
        : g.options.filter(
            (o) =>
              o.label.toLowerCase().includes(q) ||
              o.value.toLowerCase().includes(q) ||
              (o.sublabel ?? "").toLowerCase().includes(q),
          ),
    }))
    .filter((g) => g.options.length > 0);

  return (
    <div ref={rootRef} className={`relative ${className}`}>
      <input
        value={open ? query : selected ? selected.label : ""}
        onChange={(e) => setQuery(e.target.value)}
        onFocus={() => {
          setOpen(true);
          setQuery("");
        }}
        placeholder={placeholder}
        className="w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 text-sm text-slate-100 placeholder:text-slate-500 focus:border-brand-500 focus:outline-none focus:ring-1 focus:ring-brand-500"
      />
      {open && (
        <div className="absolute z-20 mt-1 max-h-64 w-full overflow-y-auto rounded-xl border border-border bg-surface shadow-xl shadow-black/40">
          {value && (
            <button
              type="button"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                onChange("");
                setQuery("");
                setOpen(false);
              }}
              className="block w-full px-3 py-1.5 text-left text-xs text-slate-500 hover:bg-white/5"
            >
              -- Bỏ chọn --
            </button>
          )}
          {filteredGroups.length === 0 && <div className="px-3 py-2 text-xs text-slate-500">Không tìm thấy.</div>}
          {filteredGroups.map((g) => (
            <div key={g.label}>
              <div className="sticky top-0 bg-surface px-3 py-1 text-[11px] font-semibold uppercase tracking-wide text-slate-500">
                {g.label}
              </div>
              {g.options.map((o) => (
                <button
                  type="button"
                  key={o.value}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    onChange(o.value);
                    setQuery(o.label);
                    setOpen(false);
                  }}
                  className={`block w-full px-3 py-1.5 text-left text-sm hover:bg-brand-500/10 ${
                    o.value === value ? "bg-brand-500/15 text-brand-400" : "text-slate-200"
                  }`}
                >
                  {o.label}
                  {o.sublabel && <span className="ml-1 text-xs text-slate-500">— {o.sublabel}</span>}
                </button>
              ))}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function Modal({ title, onClose, children, wide }: { title: string; onClose: () => void; children: ReactNode; wide?: boolean }) {
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div
        className={`glass max-h-[90vh] w-full overflow-y-auto rounded-2xl border border-border bg-surface/95 shadow-2xl shadow-black/40 ${wide ? "max-w-3xl" : "max-w-lg"}`}
      >
        <div className="flex items-center justify-between border-b border-white/5 px-5 py-3">
          <h3 className="text-sm font-semibold text-slate-100">{title}</h3>
          <button onClick={onClose} className="text-slate-500 hover:text-slate-300">
            ✕
          </button>
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="mb-3 block">
      <span className="mb-1 block text-xs font-medium text-slate-300">{label}</span>
      {children}
    </label>
  );
}

export function CodeBlock({ children }: { children: string }) {
  return (
    <pre className="max-h-96 overflow-auto rounded-xl border border-white/5 bg-black/30 p-3 text-xs text-slate-100">
      <code>{children}</code>
    </pre>
  );
}
