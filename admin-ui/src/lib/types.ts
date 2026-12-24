export type Role = "super_admin" | "app_manager" | "developer";

export interface AdminUser {
  email: string;
  full_name: string;
  role: Role;
  assigned_apps: string[] | null;
}

export interface LoginResponse {
  access_token: string;
  token_type: string;
  expires_in: number;
  user: AdminUser;
}

export interface AppSummary {
  app_code: string;
  app_name: string;
  schema_name: string;
  android_package: string;
  ios_bundle_id: string;
  status: "ACTIVE" | "MAINTENANCE" | "SUSPENDED";
  endpoint_count: number;
}

export interface CreateAppResult {
  app_code: string;
  schema_name: string;
  app_id: string;
  app_secret: string;
  warning: string;
}

export interface ParamSpec {
  name: string;
  in: "body" | "query" | "path" | "";
  type: "string" | "number" | "boolean" | "object";
  required: boolean;
  enum?: string[];
  min_length?: number;
  max_length?: number;
  description?: string;
}

export interface BusinessError {
  code: string;
  http_status: number;
  message: string;
}

export interface ChangelogEntry {
  version: string;
  date: string;
  note: string;
}

export interface EndpointRow {
  endpoint_code: string;
  http_method: string;
  route_path: string;
  description: string;
  auth_level: "APP_SIGN" | "APP_SIGN_USER_JWT";
  require_user_jwt: boolean;
  is_enabled: boolean;
  maintenance: boolean;
  raw_body: boolean;
  raw_response: boolean;
}

export interface EndpointDetail extends EndpointRow {
  request_schema: ParamSpec[];
  success_sample: unknown;
  business_errors: BusinessError[];
  changelog: ChangelogEntry[];
}

export interface SecurityInfo {
  app_id: string;
  app_secret_masked: string;
  status: "ACTIVE" | "MAINTENANCE" | "SUSPENDED";
  rate_limit_rpm: number;
  secondary_secret_active: boolean;
  secondary_secret_expires_at: string | null;
}

export interface HourlyErrorBucket {
  hour: string;
  error_count: number;
}

export interface ErrorCodeCount {
  error_code: string;
  count: number;
}

export interface AppErrorCount {
  app_code: string;
  error_count: number;
}

export interface OverviewData {
  requests_24h: {
    total: number;
    failed: number;
    success_rate: number;
    avg_latency_ms: number;
    p95_latency_ms: number;
  };
  apps: { total: number; active: number };
  schemas: {
    app_code: string;
    app_name: string;
    schema_name: string;
    status: string;
    size_bytes: number;
  }[];
  redis_used_memory: string;
  hourly_errors: HourlyErrorBucket[];
  top_error_codes: ErrorCodeCount[];
  errors_by_app_24h: AppErrorCount[];
}

export interface RequestLogRow {
  id: number;
  request_id: string;
  app_code: string;
  endpoint_code: string;
  http_method: string;
  route_path: string;
  http_status: number;
  error_code: string;
  message: string;
  client_ip: string;
  created_at: string;
}

export interface AuditLogRow {
  id: number;
  admin_email: string;
  action: string;
  target_app_code: string;
  payload: Record<string, unknown>;
  created_at: string;
}

export interface SimulateResult {
  request_headers: Record<string, string>;
  debugger: {
    body_sha256_hex: string;
    canonical_string: string;
    signature: string;
  };
  live_response?: {
    http_status?: number;
    request_id?: string;
    body?: unknown;
    error?: string;
  };
}

export type ExportFormat = "md" | "postman" | "openapi";
export type CredentialsMode = "masked" | "full";

export interface DataColumn {
  name: string;
  data_type: string;
  sensitive: boolean;
}

export interface DataTable {
  table: string;
  row_count: number;
  pk_column: string;
  row_actions_supported: boolean;
  has_sensitive_columns: boolean;
  columns: DataColumn[];
}

export interface DataRowsResult {
  pk_column: string;
  columns: DataColumn[];
  rows: Record<string, unknown>[];
  total: number;
  page: number;
  limit: number;
}

export interface DataRowDetail {
  pk_column: string;
  row: Record<string, unknown>;
}

// "Quản trị" (CMS) riêng cho app motobrawl — xem internal/admin/motobrawl.go.
export interface MotobrawlItem {
  item_code: string;
  type: string;
  name: string;
  price: number;
  level_prices: number[] | null;
  sell_price: number;
  stackable: boolean;
  max_level: number;
  stock: number | null;
  sellable: boolean;
  starter: boolean;
  active: boolean;
  purchasable: boolean;
  sort_order: number;
  meta: Record<string, unknown> | null;
}

export interface MotobrawlUser {
  id: string;
  username: string;
  email: string;
  display_name: string;
  is_admin: boolean;
  status: "active" | "locked";
  locked_at: string | null;
  created_at: string;
  last_login_at: string | null;
  coins: number;
}

export interface MotobrawlUserDetail {
  user: { id: string; username: string; email: string; display_name: string; status: string };
  coins: number;
  items: { item_code: string; type: string; qty: number; level: number }[];
  equipped: Record<string, string>;
  stats: Record<string, number>;
  transactions: { id: number; delta: number; balance_after: number; reason: string; ref: string | null; created_at: string }[];
}

export interface MotobrawlTask {
  task_code: string;
  type: string;
  title: string;
  metric: string;
  target: number;
  map_id: string | null;
  reward: { coins: number; items: { item_code: string; qty: number }[] };
  active: boolean;
}

export interface MotobrawlTournament {
  tournament_id: string;
  name: string;
  starts_at: string;
  ends_at: string;
  entry_fee: number;
  stages: { stage: number; map_id: string; laps: number }[];
  rewards: { rank_from: number; rank_to: number; coins: number; items: { item_code: string; qty: number }[] }[];
  allow_retry: boolean;
  active: boolean;
}

export interface MotobrawlEvent {
  event_id: string;
  name: string;
  type: string;
  starts_at: string;
  ends_at: string;
  banner: string | null;
  effects: { coin_multiplier?: number; shop_discount_pct?: number; featured_map?: string };
  milestones: { points: number; coins: number; items: { item_code: string; qty: number }[] }[];
  active: boolean;
}

export interface MotobrawlUsersResult {
  users: MotobrawlUser[];
  total: number;
  page: number;
  limit: number;
}

// Cấp phép & Quyền sử dụng (License/Entitlement) — CMS cross-app (internal/admin/license.go).
export type LicensePlanType = "one_time_key" | "subscription";

export interface LicensePlan {
  id: string;
  app_code: string;
  plan_code: string;
  name: string;
  type: LicensePlanType;
  max_devices: number;
  duration_days: number | null;
  feature_flags: Record<string, unknown>;
  is_active: boolean;
  created_at: string;
}

export type LicenseKeyStatus = "unused" | "active" | "revoked" | "expired";

export interface LicenseKey {
  id: string;
  plan_id: string;
  app_code: string;
  key_code: string;
  status: LicenseKeyStatus;
  max_activations: number;
  active_activations: number;
  issued_to_user_id: string | null;
  created_at: string;
  activated_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
  revoked_reason: string | null;
}

export interface LicenseKeysResult {
  keys: LicenseKey[];
  total: number;
  page: number;
  limit: number;
}

export type LicenseSubscriptionStatus = "active" | "expired" | "cancelled";

export interface LicenseSubscription {
  id: string;
  app_code: string;
  user_id: string;
  plan_id: string;
  status: LicenseSubscriptionStatus;
  started_at: string;
  expires_at: string | null;
  auto_renew: boolean;
  source: string;
  created_at: string;
}

export interface LicenseSubscriptionsResult {
  subscriptions: LicenseSubscription[];
  total: number;
  page: number;
  limit: number;
}

// "Quản trị" (CMS) riêng cho app gamecongthanh (internal/admin/gamecongthanh.go) — API 14
// ADMIN_GRANT_KIM_NGAN: tìm người chơi, xem số dư + lịch sử quà, cấp quà Kim Ngân.
export interface GameCongThanhPlayer {
  id: string;
  username: string;
  email: string;
  display_name: string;
  status: "active" | "locked";
  created_at: string;
  kim_ngan: number;
}

export interface GameCongThanhPlayersResult {
  players: GameCongThanhPlayer[];
  total: number;
  page: number;
  limit: number;
}

export interface GameCongThanhGrant {
  id: string;
  kim_ngan: number;
  reason: string;
  source: "topup" | "event" | "admin";
  status: "pending" | "claimed";
  created_at: string;
  claimed_at: string | null;
}

export interface GameCongThanhPlayerDetail {
  kim_ngan: number;
  grants: GameCongThanhGrant[];
}
