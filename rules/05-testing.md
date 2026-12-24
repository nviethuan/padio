# 05 — Test

## Nguyên tắc

- Test không gọi mạng, không cần `yt-dlp`/`ffmpeg` thật, không đọc/ghi dữ liệu người dùng thật.
  Dùng `t.TempDir()`, fake/httptest.
- Không nới lỏng assertion, không bỏ test để cho code qua. Sửa nguyên nhân.
- Mỗi bug sửa xong thêm test tái hiện (nếu logic thuần hoặc endpoint).
- Chạy `make test` (tương đương `go test ./...`) trước khi kết thúc.

## Test theo tầng

| Tầng | Test gì | Ví dụ hiện có |
| --- | --- | --- |
| `*/domain` | Logic thuần, biên, lỗi nhập liệu | `radio/domain`: `mp3_test.go`, `track_test.go`, `jump_test.go`; `download/domain/job_test.go`; `auth/domain` qua service test |
| `*/app` | Use case với port giả | `auth/app/service_test.go` (fake `SessionStore`) |
| `*/infra` | Adapter với I/O tạm nếu cần | chưa có; thêm khi sửa filestore/ytdlp |
| `server` | Smoke HTTP + WebSocket qua `httptest.NewServer` | `apps/api/internal/server/server_test.go` |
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

Smoke test hiện không kiểm tra logout, upload thiếu file, CORS, hay tải YouTube thật
(vì test không dùng `yt-dlp`). Thêm test khi sửa các phần đó.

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

## Chạy

```bash
make test                          # toàn bộ Go
go test ./apps/api/internal/radio/domain -v
go test ./apps/api/internal/server -run TestSmokeHTTPAndWS -v
go test ./apps/api/internal/server -run TestIntegration -v
cd apps/web && npm run typecheck && npm run build   # kiểm tra frontend
```

## Không bắt buộc

- Không cần test component React/UI tự động, không cần browser E2E cho thay đổi nhỏ.
- Phần audio sync/iOS kiểm tra thủ công trên thiết bị thật; ghi rõ nếu chưa kiểm tra được.
