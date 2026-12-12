import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { ApiError } from "../lib/api";
import { useAuth } from "../lib/auth";
import { Button, ErrorBanner, Input } from "../components/ui";
import { useToast } from "../components/Toast";

// SCR-01: Đăng nhập & Xác thực 2FA — Email + Mật khẩu + mã OTP 6 số (Google Authenticator).
export default function Login() {
  const { login } = useAuth();
  const navigate = useNavigate();
  const toast = useToast();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [otp, setOtp] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      await login(email, password, otp);
      toast.success("Đăng nhập thành công.");
      navigate("/overview", { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.code === "ADMIN_IP_LOCKED" ? "IP của bạn đã bị tạm khóa do nhập sai quá nhiều lần. Thử lại sau 15 phút." : err.message);
      } else {
        setError("Không thể kết nối tới máy chủ.");
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="app-backdrop flex h-screen w-screen items-center justify-center px-4">
      <form
        onSubmit={onSubmit}
        className="glass w-full max-w-sm rounded-2xl border border-border bg-surface/90 p-6 shadow-2xl shadow-black/40"
      >
        <div className="mb-6 text-center">
          <div className="mx-auto mb-2 flex h-9 w-9 items-center justify-center rounded-xl bg-brand-600 text-sm font-bold text-slate-900 shadow-[0_0_20px_rgba(57,255,20,0.35)]">
            D
          </div>
          <h1 className="text-base font-semibold text-slate-100">dev1002-api-center</h1>
          <p className="text-xs text-slate-400">Admin Dashboard — Đăng nhập Bảo mật</p>
        </div>

        <ErrorBanner message={error} />

        <label className="mb-3 block">
          <span className="mb-1 block text-xs font-medium text-slate-300">Email</span>
          <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="admin@dev1002.local" />
        </label>
        <label className="mb-3 block">
          <span className="mb-1 block text-xs font-medium text-slate-300">Mật khẩu</span>
          <Input type="password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <label className="mb-5 block">
          <span className="mb-1 block text-xs font-medium text-slate-300">Mã OTP (Google Authenticator, 6 số)</span>
          <Input
            inputMode="numeric"
            pattern="[0-9]{6}"
            maxLength={6}
            required
            value={otp}
            onChange={(e) => setOtp(e.target.value)}
            placeholder="123456"
          />
        </label>

        <Button type="submit" disabled={loading} className="w-full justify-center">
          {loading ? "Đang đăng nhập..." : "Đăng nhập"}
        </Button>
      </form>
    </div>
  );
}
