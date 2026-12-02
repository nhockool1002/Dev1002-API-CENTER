// Lớp gọi API mỏng cho toàn bộ Admin Dashboard: tự gắn Bearer token, tự ném lỗi
// có cấu trúc (ApiError) đúng theo envelope chuẩn (success/code/message/errors).
const TOKEN_KEY = "dev1002_admin_token";
export const SESSION_EXPIRED_EVENT = "dev1002:session-expired";

export function getToken(): string | null {
  return localStorage.getItem(TOKEN_KEY);
}

export function setToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
}

export class ApiError extends Error {
  code: string;
  fieldErrors: { field: string; reason: string }[];
  status: number;

  constructor(status: number, code: string, message: string, fieldErrors: { field: string; reason: string }[]) {
    super(message);
    this.status = status;
    this.code = code;
    this.fieldErrors = fieldErrors;
  }
}

interface Envelope<T> {
  success: boolean;
  code: string;
  message: string;
  request_id: string;
  timestamp: number;
  data?: T;
  errors?: { field: string; reason: string }[];
}

async function request<T>(method: string, path: string, body?: unknown, opts?: { blob?: boolean }): Promise<T> {
  const headers: Record<string, string> = {};
  const token = getToken();
  if (token) headers["Authorization"] = `Bearer ${token}`;
  if (body !== undefined) headers["Content-Type"] = "application/json";

  const res = await fetch(path, {
    method,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });

  if (opts?.blob) {
    if (!res.ok) {
      const envelope = (await res.json().catch(() => null)) as Envelope<T> | null;
      throw new ApiError(res.status, envelope?.code ?? "UNKNOWN", envelope?.message ?? res.statusText, envelope?.errors ?? []);
    }
    const disposition = res.headers.get("Content-Disposition") ?? "";
    const match = /filename="([^"]+)"/.exec(disposition);
    const filename = match?.[1] ?? "export.txt";
    const blob = await res.blob();
    return { blob, filename } as unknown as T;
  }

  const envelope = (await res.json()) as Envelope<T>;
  if (!res.ok || !envelope.success) {
    if (envelope.code === "ADMIN_UNAUTHORIZED") {
      clearToken();
      window.dispatchEvent(new Event(SESSION_EXPIRED_EVENT));
    }
    throw new ApiError(res.status, envelope.code, envelope.message, envelope.errors ?? []);
  }
  return envelope.data as T;
}

async function uploadRaw<T>(path: string, file: File): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": file.type || "application/octet-stream" };
  const token = getToken();
  if (token) headers["Authorization"] = `Bearer ${token}`;

  const res = await fetch(path, { method: "POST", headers, body: file });
  const envelope = (await res.json()) as Envelope<T>;
  if (!res.ok || !envelope.success) {
    if (envelope.code === "ADMIN_UNAUTHORIZED") {
      clearToken();
      window.dispatchEvent(new Event(SESSION_EXPIRED_EVENT));
    }
    throw new ApiError(res.status, envelope.code, envelope.message, envelope.errors ?? []);
  }
  return envelope.data as T;
}

export const api = {
  get: <T>(path: string) => request<T>("GET", path),
  post: <T>(path: string, body?: unknown) => request<T>("POST", path, body ?? {}),
  put: <T>(path: string, body?: unknown) => request<T>("PUT", path, body ?? {}),
  patch: <T>(path: string, body?: unknown) => request<T>("PATCH", path, body ?? {}),
  del: <T>(path: string) => request<T>("DELETE", path),
  download: (path: string, body?: unknown) => request<{ blob: Blob; filename: string }>("POST", path, body ?? {}, { blob: true }),
  downloadGet: (path: string) => request<{ blob: Blob; filename: string }>("GET", path, undefined, { blob: true }),
  uploadRaw,
};

export function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}
