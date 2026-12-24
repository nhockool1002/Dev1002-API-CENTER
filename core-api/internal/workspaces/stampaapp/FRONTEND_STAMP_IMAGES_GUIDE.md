# Lấy ảnh con dấu (stamp/badge) cho app Stampa — hướng dẫn Frontend

Áp dụng cho app Stampa (iOS/Android/Web client), gọi vào `core-api` qua `X-App-ID`/`X-App-Secret`
("App Sign"). Tài liệu này trả lời: **ảnh SVG con dấu lấy từ đâu, gọi API nào, và làm sao để
không phải gọi backend lặp lại cho mỗi màn hình.**

## Tóm tắt luồng

1. Lúc app khởi động: gọi `GET /app/config` **một lần**, lưu `stamp_cdn_base` + `catalog_version`.
2. Khi user mở một quốc gia (ví dụ bấm vào Việt Nam trên bản đồ): gọi `GET /catalog/destinations?country=VN`
   **một lần cho quốc gia đó**. Response trả về **toàn bộ** tỉnh/bang của nước đó kèm **toàn bộ**
   đường dẫn ảnh (4 khuôn × 4 biến thể mỗi điểm đến) trong **1 request duy nhất** — không có API
   "lấy ảnh 1 con dấu" riêng lẻ, vì không cần: cứ lấy cả nước 1 lần rồi dùng dần.
3. Lưu kết quả bước 2 vào cache cục bộ (AsyncStorage/IndexedDB/SQLite tùy platform), khóa theo
   `country`. Lần sau mở lại quốc gia đó, gửi kèm `?version=<catalog_version đã lưu>` — nếu danh
   mục (và cả ảnh) chưa đổi, backend trả `{"unchanged": true}` ngay, không query DB, không trả lại
   toàn bộ data — app tiếp tục dùng cache cũ.
4. Dựng URL ảnh thật: `stamp_cdn_base + svg[frame][variant]` (xem công thức bên dưới). Đây là
   **asset công khai** (không cần token/presigned URL) — có thể cache ở tầng network layer (HTTP
   cache / CDN) bình thường.

Không có vòng lặp "N request lấy N ảnh" ở đâu trong luồng này — đây chính là điều cần làm nếu nó
chưa tồn tại; nó **đã tồn tại** theo đúng thiết kế trên, chỉ là `stamp_cdn_base` trước đây là domain
giả (`cdn.stampa.app`, chưa ai trỏ DNS) nên ảnh sẽ không tải được — đã sửa để tự lấy domain CDN/R2
thật đang cấu hình ở Admin > Data Browser > Storage Settings (xem mục "Biết trước khi tích hợp" bên dưới).

## API #1 — `GET /app/config`

```
GET /api/v1/stampaapp/app/config?platform=ios&app_version=1.2.0
```

Trả về (rút gọn):

```json
{
  "stamp_cdn_base": "https://<public-base-url-thật>/stampaapp/badges/",
  "catalog_version": "20261213161445",
  "boundaries_version": "",
  "min_app_version": "1.0.0",
  "...": "feature flags, legal links, map styles — không liên quan ảnh con dấu"
}
```

Gọi 1 lần lúc khởi động app (hoặc mỗi lần app foreground lại sau >1 ngày). Lưu `stamp_cdn_base`
và `catalog_version` vào bộ nhớ/app state, KHÔNG hardcode domain CDN trong code app — domain này
do Admin cấu hình và có thể đổi (ví dụ chuyển sang CDN riêng), app phải luôn dùng giá trị mới nhất
từ response này.

## API #2 — `GET /catalog/destinations?country=<ISO2>`

```
GET /api/v1/stampaapp/catalog/destinations?country=VN
GET /api/v1/stampaapp/catalog/destinations?country=VN&version=20261213161445   // lần gọi lại
```

Trả về TOÀN BỘ tỉnh/bang của 1 quốc gia trong 1 request:

```json
{
  "catalog_version": "20261213161445",
  "country": {
    "iso": "VN", "name": "Vietnam",
    "country_stamp": { "slug": "vn-country", "frame": "C", "svg": { "C": { "primary": "svg/primary/VN/vn-country--tron.svg", "...": "..." } } }
  },
  "destinations": [
    {
      "slug": "ha-noi", "name": "Hà Nội", "recommended_frame": "C",
      "svg": {
        "C": { "primary": "svg/primary/VN/ha-noi--tron.svg",
               "alt":     "svg/alt/VN/ha-noi--tron.svg",
               "dark":    "svg/dark/VN/ha-noi--tron.svg",
               "unvisited": "svg/unvisited/VN/ha-noi--tron.svg" },
        "R": { "...": "4 variant tương tự, khuôn chữ nhật" },
        "O": { "...": "4 variant tương tự, khuôn oval" },
        "G": { "...": "4 variant tương tự, khuôn bát giác" }
      }
    }
  ]
}
```

- Nếu gửi `?version=` trùng `catalog_version` đã lưu → response chỉ còn
  `{"catalog_version": "...", "unchanged": true}` — app giữ nguyên cache, không phải parse lại
  63+ tỉnh/bang mỗi lần mở màn hình bản đồ.
- `GET /catalog/regions` (cây châu lục → vùng → quốc gia) dùng cùng cơ chế `catalog_version` —
  gọi 1 lần, cache theo cùng version, dùng cho bản đồ thế giới/bộ lọc vùng.

## Dựng URL ảnh thật

```
image_url = stamp_cdn_base (từ app/config) + svg[frame][variant] (từ catalog/destinations)
```

Ví dụ: `https://pub-xxxx.r2.dev/stampaapp/badges/` + `svg/primary/VN/ha-noi--tron.svg`
→ `https://pub-xxxx.r2.dev/stampaapp/badges/svg/primary/VN/ha-noi--tron.svg`

**Lưu ý:** `svg[frame][variant]` trong response là đường dẫn TƯƠNG ĐỐI, bắt đầu bằng
`svg/<variant>/<ISO>/...` — KHÔNG có tiền tố `stampaapp/badges/` (tiền tố đó đã nằm sẵn trong
`stamp_cdn_base`). Trước ngày 2026-12-24, backend trả nhầm `svg[frame][variant]` kèm cả tiền tố
này, khiến nối với `stamp_cdn_base` bị lặp và 404 (issue #4 mục 7) — đã sửa; chỉ cần nối thẳng
2 giá trị lại, không thêm `/` thừa, không tự bớt/suy luận lại cấu trúc path.

## Chọn đúng `frame`/`variant` — đây là lựa chọn của CLIENT, không phải backend

- **`frame`** (khuôn: `C` tròn / `R` chữ nhật bo góc / `O` oval / `G` bát giác): mặc định dùng
  `recommended_frame` của điểm đến đó. Nếu user đã đóng dấu điểm đến này, ưu tiên `frame` trả về
  trong `LIST_MY_STAMPS`/`GET_STAMP_DETAIL`/`CLAIM_STAMP` (user có thể đổi khuôn qua
  `UPDATE_STAMP_STYLE`) thay vì `recommended_frame`.
- **`variant`** (biến thể màu): backend KHÔNG tự chọn — các API hộ chiếu (`LIST_MY_STAMPS`,
  `GET_STAMP_DETAIL`, `CLAIM_STAMP`) hiện trả `variant: "primary"` chỉ mang tính thông tin mặc
  định. Client tự chọn 1 trong 4:
  - `unvisited` — điểm đến user CHƯA đóng dấu (hiện mờ/khoá trên bản đồ/hộ chiếu).
  - `primary` — đã đóng dấu, theme sáng (light mode).
  - `dark` — đã đóng dấu, theme tối (dark mode) — đổi theo `prefers-color-scheme`/cài đặt theme
    của app, KHÔNG phải thuộc tính của riêng con dấu đó.
  - `alt` — màu phụ, dùng khi muốn 1 biến thể khác với primary cho cùng ngữ cảnh (ví dụ thẻ nổi
    bật/chia sẻ mạng xã hội) — tuỳ UI, không có quy tắc bắt buộc từ backend.

  Vậy: `has_visited = (slug nằm trong LIST_MY_STAMPS) ? (dark_mode ? "dark" : "primary") : "unvisited"`,
  rồi override bằng `"alt"` nếu màn hình đó cố tình muốn màu phụ.

## Chiến lược cache đề xuất (client-side)

| Dữ liệu | Khi nào fetch lại | Lưu ở đâu |
|---|---|---|
| `stamp_cdn_base` (từ `app/config`) | App khởi động / foreground sau >1 ngày | App state / Keychain-SharedPreferences |
| `catalog/regions` (cây vùng) | `catalog_version` đổi | Local DB (SQLite/Realm) hoặc AsyncStorage JSON |
| `catalog/destinations?country=X` | `catalog_version` đổi, HOẶC quốc gia đó chưa từng cache | Local DB, khoá theo `country` |
| File SVG ảnh dấu | Dùng HTTP cache mặc định của platform (ảnh public, ít đổi) — không cần tự quản lý | Disk image cache (ví dụ `SDWebImage`/`Coil`/trình duyệt) |

Vì mỗi quốc gia chỉ cần gọi `catalog/destinations` ĐÚNG 1 LẦN (rồi dùng `version` để kiểm tra lại
rẻ hơn nhiều so với tải lại), và vì ảnh SVG là asset công khai có thể cache ở tầng HTTP bình
thường, không có lý do gì để app gọi lại backend mỗi lần render 1 con dấu.

## Biết trước khi tích hợp (đọc kỹ trước khi debug "ảnh không hiện")

- **`stamp_cdn_base` chỉ đúng khi Admin đã cấu hình `public_base_url` thật cho R2** (Admin
  Dashboard > Data Browser > `storage_settings`). Trên **DEV container hiện tại**, giá trị này
  đang là placeholder không hợp lệ (`r2.dev`, thiếu `https://` + subdomain `pub-xxxx` thật của
  Cloudflare R2, hoặc domain CDN riêng nếu có) — `stamp_cdn_base` trả về sẽ không tải được ảnh
  thật cho tới khi ai đó điền giá trị đúng. Việc này KHÔNG liên quan tới code — chỉ cần sửa 1
  dòng cấu hình, không cần deploy lại.
- 59.152 file SVG đã được upload thật lên R2 dưới `stampaapp/badges/svg/<variant>/<ISO>/<slug>--<frame-name>.svg`
  (bucket dùng chung dev/production theo xác nhận của user). `destination_stamp_files.storage_key`
  trong DB đã khớp đúng path này.
- Ảnh dấu là asset CÔNG KHAI theo thiết kế (không presign, không cần Bearer token) — khác với ảnh
  do user upload (media/trip photos), vẫn cần presigned URL/private, không liên quan guide này.
- R2 trả `Content-Type: image/svg+xml` cho toàn bộ 59.152 file (trước ngày 2026-12-24 R2 trả
  `application/octet-stream` do upload không khai Content-Type, khiến một số trình duyệt/thư viện
  ảnh tải file thay vì render SVG trực tiếp — đã sửa, không cần đổi gì phía app).
