import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import type { AppSummary, SimulateResult } from "../lib/types";
import { Button, Card, CodeBlock, ErrorBanner, Field, Input, Select } from "../components/ui";
import { CardSkeleton } from "../components/Skeleton";

// SCR-06: Signature Simulator & API Tester — Input Builder, Signature Debugger,
// Live Response (gọi thẳng Gateway nội bộ).
export default function Simulator() {
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [appCode, setAppCode] = useState("");
  const [method, setMethod] = useState("POST");
  const [path, setPath] = useState("/aaa");
  const [queryRaw, setQueryRaw] = useState("");
  const [bodyRaw, setBodyRaw] = useState("{}");
  const [accessToken, setAccessToken] = useState("");
  const [result, setResult] = useState<SimulateResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    api
      .get<AppSummary[]>("/admin/apps")
      .then((list) => {
        setApps(list);
        if (list.length > 0) setAppCode(list[0].app_code);
      })
      .catch(() => undefined);
  }, []);

  const parseQuery = (raw: string): Record<string, string> => {
    const out: Record<string, string> = {};
    raw
      .split("&")
      .map((s) => s.trim())
      .filter(Boolean)
      .forEach((pair) => {
        const [k, v] = pair.split("=");
        if (k) out[k] = v ?? "";
      });
    return out;
  };

  const run = async (execute: boolean) => {
    setLoading(true);
    setError(null);
    let body: unknown = {};
    try {
      body = bodyRaw.trim() ? JSON.parse(bodyRaw) : {};
    } catch {
      setError("JSON Body không hợp lệ.");
      setLoading(false);
      return;
    }
    try {
      const res = await api.post<SimulateResult>("/admin/tools/simulate", {
        app_code: appCode,
        method,
        path,
        query: parseQuery(queryRaw),
        body,
        execute,
        access_token: accessToken || undefined,
      });
      setResult(res);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Không thể tính toán chữ ký.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold text-slate-100">Signature Simulator & API Tester</h1>
        <p className="text-sm text-slate-400">Giả lập tạo Canonical String, sinh mã X-Signature và gọi thử API trực tiếp.</p>
      </div>

      <ErrorBanner message={error} />

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
        <Card title="Input Builder">
          <Field label="Workspace (Ứng dụng)">
            <Select value={appCode} onChange={(e) => setAppCode(e.target.value)}>
              {apps.map((a) => (
                <option key={a.app_code} value={a.app_code}>
                  {a.app_name} ({a.app_code})
                </option>
              ))}
            </Select>
          </Field>
          <div className="flex gap-2">
            <div className="w-28 shrink-0">
              <Field label="Method">
                <Select value={method} onChange={(e) => setMethod(e.target.value)}>
                  {["GET", "POST", "PUT", "DELETE", "PATCH"].map((m) => (
                    <option key={m}>{m}</option>
                  ))}
                </Select>
              </Field>
            </div>
            <div className="flex-1">
              <Field label="Endpoint Path">
                <Input value={path} onChange={(e) => setPath(e.target.value)} placeholder="/aaa" />
              </Field>
            </div>
          </div>
          <Field label="Query Params (a=1&b=2)">
            <Input value={queryRaw} onChange={(e) => setQueryRaw(e.target.value)} placeholder="a=1&b=2" />
          </Field>
          <Field label="JSON Body">
            <textarea
              className="h-32 w-full rounded-xl border border-border bg-white/5 px-3 py-1.5 font-mono text-xs text-slate-100"
              value={bodyRaw}
              onChange={(e) => setBodyRaw(e.target.value)}
            />
          </Field>
          <Field label="Access Token (User JWT — chỉ cần khi test endpoint App Sign + User JWT, lấy từ response API Login)">
            <Input value={accessToken} onChange={(e) => setAccessToken(e.target.value)} placeholder="eyJhbGciOi..." />
          </Field>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" disabled={loading} onClick={() => run(false)}>
              Tự động điền Timestamp & Nonce
            </Button>
            <Button disabled={loading} onClick={() => run(true)}>
              Gửi Request Thử Nghiệm
            </Button>
          </div>
        </Card>

        <Card title="Signature Debugger">
          {loading ? (
            <CardSkeleton lines={4} />
          ) : result ? (
            <div className="space-y-3 text-xs">
              <div>
                <div className="mb-1 font-medium text-slate-300">1. SHA-256 của Body</div>
                <CodeBlock>{result.debugger.body_sha256_hex}</CodeBlock>
              </div>
              <div>
                <div className="mb-1 font-medium text-slate-300">2. Canonical String (6 dòng)</div>
                <CodeBlock>{result.debugger.canonical_string}</CodeBlock>
              </div>
              <div>
                <div className="mb-1 font-medium text-slate-300">3. X-Signature</div>
                <CodeBlock>{result.debugger.signature}</CodeBlock>
              </div>
              <div>
                <div className="mb-1 font-medium text-slate-300">Headers đầy đủ</div>
                <CodeBlock>{JSON.stringify(result.request_headers, null, 2)}</CodeBlock>
              </div>
            </div>
          ) : (
            <div className="text-xs text-slate-500">Chạy thử để xem kết quả.</div>
          )}
        </Card>

        <Card title="Live Response">
          {loading ? (
            <CardSkeleton lines={3} />
          ) : result?.live_response ? (
            <div className="space-y-2 text-xs">
              <div>
                HTTP Status: <span className="font-mono font-semibold">{result.live_response.http_status}</span>
              </div>
              <div>
                X-Request-ID: <span className="font-mono">{result.live_response.request_id}</span>
              </div>
              <CodeBlock>{JSON.stringify(result.live_response.body ?? result.live_response.error, null, 2)}</CodeBlock>
            </div>
          ) : (
            <div className="text-xs text-slate-500">Nhấn "Gửi Request Thử Nghiệm" để gọi trực tiếp Gateway.</div>
          )}
        </Card>
      </div>
    </div>
  );
}
