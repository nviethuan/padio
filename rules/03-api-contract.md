# 03 — Hợp đồng API và WebSocket

API JSON dùng tiền tố `/api/v1`; ngoài ra có `/healthz` (text) và `/` (frontend tĩnh).
JSON dùng camelCase, lỗi có dạng `{"error":"..."}`.
API JSON trả `Cache-Control: no-store`; `/api/v1/stream` và file audio có header cache riêng.

Route được đăng ký trong `radio/http/handler.go`, `download/http/handler.go`,
`auth/http/handler.go` và `server/server.go` (WebSocket, `/healthz`, `/`).

## Xác thực

- Đăng nhập bằng cookie `radio_session` (HttpOnly, SameSite=Lax, hạn 7 ngày).
- Các route cần đăng nhập trả `401 {"error":"cần đăng nhập"}` nếu thiếu/hết phiên.
- `POST /api/v1/downloads` ngoài cookie còn nhận header `X-Token` nếu server chạy `-token`.
- Phiên lưu trong bộ nhớ: restart server làm mất phiên (người dùng đăng nhập lại).

## Endpoint

| Method | Path | Auth | Thành công | Ghi chú |
| --- | --- | --- | --- | --- |
| GET | `/healthz` | không | `200 ok` (text) | dùng cho deploy check |
| GET | `/` | không | `200` file tĩnh của frontend (index.html cho `/`) | file tĩnh khác trong `dist`; thiếu file thì 404; `/api/...` lạ trả 404 |
| POST | `/api/v1/auth/login` | không | `200 {"ok":true}` + Set-Cookie | body `{"username","password"}`; 400 body sai; 401 sai thông tin; 503 thiếu `.env` |
| POST | `/api/v1/auth/logout` | không | `200 {"ok":true}` | xoá phiên + cookie |
| GET | `/api/v1/auth/me` | không | `200 {"loggedIn":bool}` | |
| GET | `/api/v1/status` | không | `200 {track,position,duration,listeners,running}` | `position` tính bằng giây |
| GET | `/api/v1/tracks` | không | `200 string[]` | tên file `.mp3`, đã sắp xếp; `[]` nếu chưa có bài |
| POST | `/api/v1/tracks` | cookie | `201 {"name":"..."}` | multipart field `file`, tối đa 300MB, form tối đa 32MB; 400 form/tên/file không hợp lệ hoặc không phải MP3; 409 trùng tên; 507 đầy đĩa |
| PUT | `/api/v1/tracks/{name}` | cookie | `200 {"name":"..."}` | body `{"name":"tên mới"}`; 400 tên/body sai; 404 không có bài; 409 trùng tên |
| DELETE | `/api/v1/tracks/{name}` | cookie | `200 {"ok":true}` | 400 tên sai; 404 nếu không có |
| GET | `/api/v1/tracks/{name}/audio` | không | `200`/`206` audio/mpeg | hỗ trợ Range để seek; 404 nếu tên sai hoặc không có file |
| GET | `/api/v1/library` | không | `200 {tracks:string[], disk:{free,total,pct,minfree}}` | ảnh chụp danh sách + ổ đĩa; `disk.minfree` tính bằng byte |
| POST | `/api/v1/radio/start` | cookie | `200 {"running":true}` | |
| POST | `/api/v1/radio/stop` | cookie | `200 {"running":false}` | ngắt mọi stream |
| POST | `/api/v1/radio/next` | cookie | `200 {"ok":true}` | 409 nếu radio đang dừng |
| POST | `/api/v1/radio/prev` | cookie | `200 {"ok":true}` | 409 nếu radio đang dừng |
| POST | `/api/v1/radio/play` | cookie | `200 {"ok":true}` | body `{"name":"..."}`; 409 nếu radio đang dừng; 400 tên/body sai; 404 nếu không có bài |
| POST | `/api/v1/downloads` | cookie hoặc `X-Token` | `202 Job` | body `{"url":"..."}`; 503 thiếu yt-dlp/ffmpeg; 507 đầy đĩa; 429 hàng đợi đầy; 400 body/URL sai |
| GET | `/api/v1/downloads` | không | `200 Job[]` | mới nhất trước, `[]` nếu chưa có; `Job = {id,url,status,progress,title?,error?}` |
| GET | `/api/v1/stream` | không | `200 audio/mpeg` | luồng live, không có Content-Length |

Mã lỗi chuẩn: 400 body/tên/URL sai, 401 chưa đăng nhập, 404 không tìm thấy, 409 xung đột/đang dừng,
429 hàng đợi đầy, 507 hết chỗ, 500 lỗi nội bộ, 503 thiếu cấu hình/công cụ.

**Sai method không trả 405:** route `/` (frontend tĩnh) bắt mọi request còn lại, nên một path
API đúng nhưng sai method (ví dụ `GET /api/v1/auth/login`) trả `404` dạng text `404 page not found`,
giống path `/api/v1/...` không tồn tại. Client phải dùng đúng method trong bảng trên.

## WebSocket

Ba kênh, đều ở `/api/v1/ws/...`:

| Kênh | Bản tin đầu tiên và khi đổi | Khi client gửi tin |
| --- | --- | --- |
| `/api/v1/ws/status` | `{track,position,duration,listeners,running}` | trả `{...status, "pong":true}` |
| `/api/v1/ws/library` | `{tracks, disk}` | trả lại ảnh chụp `{tracks, disk}` |
| `/api/v1/ws/jobs` | `Job[]` (mới nhất trước) | trả lại `Job[]` |

- Server đẩy ngay bản tin hiện tại khi client mới nối.
- Client gửi chuỗi bất kỳ (hiện dùng `"ping"`) để yêu cầu bản tin mới; riêng `/status`
  dùng `pong:true` để client đo RTT. Client phải khớp ping/pong theo thứ tự FIFO.
- `/library` được đẩy lại sau mỗi thay đổi danh sách bài (upload, đổi tên, xoá, tải xong)
  và định kỳ 10 giây để thấy file sửa ngoài app.
- `/jobs` bị gộp (throttle) 200ms.
- Mỗi client có đệm 4 bản tin; đầy thì bỏ bản cũ để luôn gửi bản mới nhất.
- Server ping WebSocket mỗi 25 giây, đọc timeout 60 giây, giới hạn tin nhắn 4KB.
- Origin: cho phép mọi origin (`CheckOrigin` luôn true), giống bản cũ.

## CORS (chỉ khi chạy dev frontend riêng)

- Cờ `-cors <origin>` (ví dụ `-cors http://localhost:3000`) thêm `Access-Control-Allow-Origin`
  đúng origin đó, `Access-Control-Allow-Credentials: true`, `Vary: Origin`,
  methods `GET, POST, PUT, DELETE, OPTIONS`, headers `Content-Type, X-Token`; `OPTIONS` trả `204`.
- Không đặt `-cors` thì không có header CORS cho API JSON (browser khác origin sẽ bị chặn).
- Riêng `/api/v1/stream` và `/api/v1/status` luôn trả `Access-Control-Allow-Origin: *`
  (giống `/stream` và `/now` của bản cũ).

## Quy tắc thay đổi hợp đồng

Khi thêm/đổi/xoá endpoint, field JSON, mã lỗi hoặc bản tin WS, làm đủ các bước:

1. Cập nhật backend (`radio/http`, `download/http`, `auth/http`, hoặc `server` cho WS).
2. Cập nhật `apps/web/lib/api.ts` (và `lib/types.ts`, `hooks/useRadio.ts` nếu cần).
3. Cập nhật bảng trong rule này.
4. Thêm/sửa smoke test trong `server_test.go`, integration test trong `integration_test.go`,
   và test frontend (`apps/web/tests`) nếu đổi phía client.
5. Chạy `make test` và `cd apps/web && npm run typecheck && npm run build`.

Không giữ đường dẫn cũ song song trừ khi có client bên ngoài cần; nếu cần chuyển tiếp thì ghi
rõ trong rule này và đặt thời hạn xoá.
