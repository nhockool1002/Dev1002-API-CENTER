import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from "react";

type ToastKind = "success" | "error" | "info";

interface ToastItem {
  id: number;
  kind: ToastKind;
  message: string;
  leaving: boolean;
}

interface ToastContextValue {
  success: (message: string) => void;
  error: (message: string) => void;
  info: (message: string) => void;
}

const ToastContext = createContext<ToastContextValue | null>(null);

const KIND_STYLES: Record<ToastKind, string> = {
  success: "border-emerald-500/30 bg-emerald-500/10 text-emerald-400",
  error: "border-rose-500/30 bg-rose-500/10 text-rose-400",
  info: "border-sky-500/30 bg-sky-500/10 text-sky-400",
};

const KIND_ICON: Record<ToastKind, string> = { success: "✓", error: "✕", info: "ℹ" };

const AUTO_DISMISS_MS = 4000;
const EXIT_ANIMATION_MS = 160;

// ToastProvider: thông báo ngắn, không chặn luồng (khác ErrorBanner/success banner cố định
// trong form) — dùng cho kết quả của 1 hành động (tạo/lưu/xoá/thu hồi...) ở MỌI trang, thay
// cho việc im lặng reload danh sách hoặc chỉ hiện banner cứng trong Card.
export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const idRef = useRef(0);

  const remove = useCallback((id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const startExit = useCallback(
    (id: number) => {
      setToasts((prev) => prev.map((t) => (t.id === id ? { ...t, leaving: true } : t)));
      window.setTimeout(() => remove(id), EXIT_ANIMATION_MS);
    },
    [remove],
  );

  const push = useCallback(
    (kind: ToastKind, message: string) => {
      const id = ++idRef.current;
      setToasts((prev) => [...prev, { id, kind, message, leaving: false }]);
      window.setTimeout(() => startExit(id), AUTO_DISMISS_MS);
    },
    [startExit],
  );

  const value: ToastContextValue = {
    success: (m) => push("success", m),
    error: (m) => push("error", m),
    info: (m) => push("info", m),
  };

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div className="pointer-events-none fixed inset-x-0 top-4 z-[100] flex flex-col items-center gap-2 px-4 sm:inset-x-auto sm:right-4 sm:items-end">
        {toasts.map((t) => (
          <div
            key={t.id}
            role="status"
            className={`glass pointer-events-auto flex w-full max-w-sm items-start gap-2 rounded-xl border px-3 py-2.5 text-sm shadow-xl shadow-black/30 ${
              t.leaving ? "toast-exit" : "toast-enter"
            } ${KIND_STYLES[t.kind]}`}
          >
            <span className="mt-0.5 shrink-0 font-bold">{KIND_ICON[t.kind]}</span>
            <span className="min-w-0 flex-1 text-slate-100">{t.message}</span>
            <button
              onClick={() => startExit(t.id)}
              className="shrink-0 text-slate-400 transition-colors hover:text-slate-200"
              aria-label="Đóng thông báo"
            >
              ✕
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast() {
  const ctx = useContext(ToastContext);
  if (!ctx) throw new Error("useToast must be used within ToastProvider");
  return ctx;
}

// toastMessageFromError: rút thông báo lỗi theo cùng quy ước đã lặp lại ở mọi trang
// (ApiError -> field errors hoặc message; lỗi khác -> fallback truyền vào).
export function toastMessageFromApiError(err: unknown, fallback: string): string {
  if (err instanceof Error && "fieldErrors" in err) {
    const fe = (err as { fieldErrors: { reason: string }[] }).fieldErrors;
    const joined = fe?.map((f) => f.reason).join(" — ");
    return joined || err.message || fallback;
  }
  if (err instanceof Error && err.message) return err.message;
  return fallback;
}
