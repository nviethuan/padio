# 05 — Test

## Nguyên tắc

- Test không gọi mạng, không cần `yt-dlp`/`ffmpeg` thật, không cần trình duyệt thật,
  không đọc/ghi dữ liệu người dùng thật. Go dùng `t.TempDir()`, fake/httptest;
  frontend dùng Vitest + jsdom với fake `fetch`/`WebSocket`/`Audio`.
- Không nới lỏng assertion, không bỏ test để cho code qua. Sửa nguyên nhân.
- Mỗi bug sửa xong thêm test tái hiện (nếu logic thuần hoặc endpoint).
- Chạy `make test` (go test ./... và `npm test` trong `apps/web`) trước khi kết thúc.

## Test theo tầng

| Tầng | Test gì | Ví dụ hiện có |
| --- | --- | --- |
| `*/domain` | Logic thuần, biên, lỗi nhập liệu | `radio/domain`: `mp3_test.go`, `track_test.go`, `jump_test.go`; `download/domain/job_test.go`; `auth/domain/credentials_test.go` |
| `*/app` | Use case với port giả | `auth/app/service_test.go`, `radio/app/player_test.go`, `library_test.go`, `download/app/service_test.go` |
| `*/infra` | Adapter với I/O tạm nếu cần | `radio/infra/filestore_test.go`, `hub_test.go`; `download/infra/ytdlp_test.go`; `auth/infra`; `disk/disk_test.go`; `platform/config`, `platform/ws` |
| `*/http` | Handler HTTP với use case giả | `auth/http/handler_test.go`, `radio/http/handler_test.go`, `download/http/handler_test.go` |
| `server` | Smoke HTTP + WebSocket qua `httptest.NewServer` | `apps/api/internal/server/server_test.go`, `cors_test.go` |
| `server` | Integration test luồng đầy đủ HTTP + WS + file thật + script `yt-dlp` giả | `apps/api/internal/server/integration_test.go` |

## Smoke test (`internal/server/server_test.go`)

Dùng `server.New(ctx, config.Config{...})` với thư mục tạm, `.env` tạm, ít nhất 1 file MP3 tổng hợp
(frame MPEG1 Layer III 417 byte). Kiểm tra:

- `/healthz`, `/api/v1/tracks`, `/api/v1/library` (có `disk.total > 0`), audio Range (`206`).
- Auth: login sai 401, login đúng lưu cookie, `/api/v1/auth/me`; upload thiếu quyền 401,
  upload sai định dạng 400, upload đúng 201, trùng tên 409; đổi tên 200; xoá 200 rồi 404.
- Radio: `/api/v1/status` (`running:true`), stop thiếu quyền 401, stop/start cần đăng nhập,
  next khi dừng 409, next/play khi chạy 200, play thiếu bài 404.
- Downloads: `GET /api/v1/downloads` trả mảng JSON.
- WebSocket `/api/v1/ws/status` (nhận bản tin đầu có `running`, gửi `ping`, nhận `pong:true`),
  `/api/v1/ws/library` (có `tracks` + `disk.total`), `/api/v1/ws/jobs` (mảng JSON).

Smoke test không kiểm tra logout, upload thiếu file, CORS hay tải YouTube; các phần đó
nằm trong `integration_test.go` (tải YouTube dùng script giả, không gọi mạng). Thêm test
khi sửa các phần đó.

Khi thêm endpoint/bản tin WS: thêm assertion vào smoke test (hoặc test mới cùng file) và cập nhật
`rules/03-api-contract.md`.

## Integration test (`internal/server/integration_test.go`)

Dùng `server.New` với thư mục tạm, kiểm tra các luồng nối nhiều tầng:

- Auth: login sai/đúng, cookie, logout xoá phiên (cookie cũ bị 401), các route bảo vệ trả 401,
  server chưa cấu hình USN/PASS trả 503.
- CORS: header khi đúng origin, preflight 204, sai origin không có header, `/status` luôn `*`.
- Radio + stream + WS: player tự phát, stream trả frame MP3 thật, stop đóng stream và WS báo
  `running:false`, start phát lại, next/prev/play, ping/pong.
- Library + WS: upload/rename/delete cập nhật file thật và đẩy bản tin `/ws/library`.
- Download: script `yt-dlp` + `ffmpeg` giả trong `PATH` (không gọi mạng); thêm job bằng
  `X-Token`, WS `/jobs` báo `done`, file vào folder nhạc, `/tracks` + `/ws/library` thấy file,
  link sai trả 400.
- Kiểm tra lỗi: upload thiếu file/sai định dạng/sai tên, thiếu `yt-dlp` 503, JSON hỏng 400,
  endpoint/file không tồn tại 404, ổ đĩa dưới mức trống tối thiểu 507.

## Test frontend (unit + integration, `apps/web/tests`)

Dùng Vitest + jsdom (`vitest.config.ts`, setup ở `tests/setup.ts`). Chạy `npm test` trong
`apps/web`. Không gọi mạng, không cần trình duyệt thật.

- `api.test.ts`: `API_BASE`, `apiUrl`, `wsUrl`, các hàm `api.*` (URL, method, body, cookie),
  `ApiError` (lỗi HTTP, JSON hỏng, lỗi mạng).
- `socket.test.ts`: `ReconnectingSocket` với WebSocket giả (open/message/send, nối lại sau 1s,
  stop dọn handler, lỗi tạo kết nối).
- `audio-engine.test.ts`: `RadioEngine` với `Audio`/`performance.now`/mediaSession/timer giả:
  đọc mode/offset, unlock iOS trong `start()`, đồng bộ sync/live, retry, nudge, seek/playbackRate,
  xử lý sự kiện audio, destroy.
- `useRadio.test.tsx`: hook với `api`, `ReconnectingSocket`, `RadioEngine` giả: ping/pong, timeout,
  library/jobs WS, đăng nhập/đăng xuất, điều khiển radio, upload/rename/delete, Media Session.
- `components.test.tsx`: `RadioApp`, `LoginModal`, `TrackList`, `MarqueeTitle` qua DOM jsdom.
- `integration.test.tsx`: `RadioApp` thật + `useRadio` thật + `api`/`ReconnectingSocket`/`RadioEngine` thật,
  chỉ giả `fetch`, `WebSocket` (backend trong bộ nhớ), `Audio` và mediaSession. Kiểm tra luồng:
  xem trạng thái/thư viện, phát sync/live/dừng, đăng nhập → upload/đổi tên/xoá/điều khiển radio → đăng xuất,
  thêm link YouTube + job + khoá form khi đĩa đầy + 401 mở modal, WebSocket tự nối lại.

## Chạy

```bash
make test                          # toàn bộ Go + unit/integration test frontend
go test ./apps/api/internal/radio/domain -v
go test ./apps/api/internal/server -run TestSmokeHTTPAndWS -v
go test ./apps/api/internal/server -run TestIntegration -v
cd apps/web && npm test            # chỉ test frontend
cd apps/web && npm run typecheck && npm run build   # kiểm tra frontend
```

## Không bắt buộc

- Không cần browser E2E thật cho thay đổi nhỏ; test jsdom (component/integration) hiện có là đủ.
- Phần audio sync/iOS kiểm tra thủ công trên thiết bị thật; ghi rõ nếu chưa kiểm tra được.
