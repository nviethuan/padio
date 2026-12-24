# 02 — Quy ước Go

## Đặt tên và tổ chức file

- Package đặt theo thư mục: `domain`, `app`, `port`, `infra`, `http`, `server`, `ws`, `httpx`.
- File ngắn, một chủ đề: `handler.go`, `player.go`, `library.go`, `mp3.go`, `filestore.go`.
- Tên exported rõ nghĩa bằng tiếng Anh (`TrackStore`, `CleanTrackName`); thông báo lỗi/log
  bằng tiếng Việt như hiện tại để khớp UI.
- Interface 1–3 method; không đặt hậu tố `I` hay `Impl`.

## Xử lý lỗi

- Lỗi nghiệp vụ là biến gói `var Err... = errors.New("...")` trong `domain`/`app`/`disk`,
  kiểm tra bằng `errors.Is`.
- Thêm ngữ cảnh khi wrap: `fmt.Errorf("không lưu được file: %w", err)`. Không dùng `%v` làm mất lỗi gốc.
- Tầng `http` là nơi duy nhất log lỗi nội bộ (500) và quyết định mã HTTP; app không ghi log
  trừ sự kiện vận hành (đang phát, tải xong, tải lỗi).
- Không trả lỗi nội bộ (đường dẫn tuyệt đối, lỗi OS) ra JSON cho client.
- Lỗi người dùng thấy được phải có câu tiếng Việt rõ ràng, ví dụ `disk.ErrFull`.

## Context và vòng đời

- Mọi tác vụ dài hoặc goroutine nền phải nhận `context.Context` từ `main` và dừng khi huỷ.
- `exec.CommandContext` dùng cho yt-dlp/ffmpeg; luôn có timeout cho lệnh ngoài (hiện 15 phút tải,
  1 phút dò lỗi).
- HTTP server không đặt `WriteTimeout` vì `/api/v1/stream` chạy vô hạn; giữ `ReadHeaderTimeout`.

## Đồng thời

- Bảo vệ mọi trạng thái dùng chung bằng `sync.Mutex`; giữ lock ngắn.
- Không gọi callback hoặc `Broadcast` khi đang giữ lock (dễ deadlock khi callback gọi `Status()`).
- Kênh broadcast luôn non-blocking: đầy thì bỏ bản cũ nhất để client luôn bám sát live.
- Mỗi goroutine phải có điểm thoát rõ ràng (`ctx.Done()`, đóng kết nối, kênh done).
- Tránh biến global thay đổi được. Cấu hình nằm trong `config.Config` hoặc tham số constructor.

## Cấu hình và dữ liệu

- Cờ dòng lệnh khai báo trong `platform/config`; giữ tên cờ cũ (`-addr`, `-dir`, `-minfree`, ...)
  vì `deploy/mp3radio.service` dùng chúng.
- Không ghi file nguồn, dữ liệu người dùng hoặc `.env` trong test; dùng `t.TempDir()`.
- File nhạc luôn ở dạng phẳng: tên = `filepath.Base`, đuôi `.mp3`, không bắt đầu bằng `.`.
  Upload ghi file tạm `.upload-*.tmp` rồi `os.Rename` để nguyên tử.
- Thư mục tạm tải YouTube là `<music>/.incoming` (folder scan không quét folder con).

## Chất lượng

- Chạy `gofmt` (`make fmt`). Code phải qua `go vet ./...` và `go build ./...`.
- Comment ngắn, giải thích **vì sao** cho phần nhạy cảm (pacing chunk 100ms, đổi sample rate
  phải ngắt stream, giới hạn đệm client, mở khoá audio iOS).
- Không thêm dependency khi thư viện chuẩn hoặc dependency hiện có (gorilla/websocket) làm được.
- Không để code chết, biến `var _ = ...` giữ chỗ, hay import bị bỏ qua.
