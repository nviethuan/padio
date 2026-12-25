# 01 — Kiến trúc Go theo DDD

## Bounded context

Backend có các context (mỗi context một thư mục trong `apps/api/internal/`):

| Context | Việc nó làm | Không làm |
| --- | --- | --- |
| `auth` | Kiểm tra USN/PASS, tạo/huỷ/kiểm tra phiên | Không biết radio, không đọc/ghi file nhạc |
| `radio` | Danh sách bài, phát MP3 theo thời gian thực, stream, chuyển bài, trạng thái `/api/v1/status` | Không gọi yt-dlp, không xử lý đăng nhập |
| `download` | Hàng đợi tải YouTube, gọi yt-dlp, trả Job | Không tự phát nhạc, không tự kiểm tra phiên HTTP |
| `disk` | Shared kernel: đọc dung lượng ổ đĩa, lỗi `ErrFull` | Không biết gì về bài hát |

`platform` (config, httpx, ws) là hạ tầng dùng chung; `web` chứa frontend nhúng;
`server` là composition root, không chứa nghiệp vụ.

Context mới: tạo `internal/<tên>/` với `domain`, `app`, `port`, `infra`, `http` nếu cần.
Chỉ tạo context khi nghiệp vụ đủ rõ và có ít nhất một use case riêng.

## Tầng và hướng phụ thuộc

```
cmd/server ──► server (composition root) ──► http ──► app ──► domain
                                                │        │
                                                ▼        ▼
                                              infra ──► port ◄── app
```

Quy tắc bắt buộc:

1. `domain` không import tầng nào khác, không import `net/http`, `os/exec`, `syscall`,
   `gorilla/websocket`, database. Chỉ logic thuần, test được không cần mạng/ổ đĩa.
2. `app` chỉ dùng `domain` + `port` (và thư viện chuẩn như `context`, `sync`, `time`).
   Không import `infra`, `http`, `platform/ws`. Ngoại lệ: được import shared kernel `disk`
   cho dung lượng ổ đĩa và `disk.ErrFull` (hiện `radio/app/library.go` dùng).
3. `port` là interface nhỏ do `app` cần, đặt trong `radio/port` hoặc trong `app` nếu chỉ
   context đó dùng (ví dụ `download/app` có `Enqueuer`, `SpaceChecker`, `LibraryNotifier`, `Fetcher`).
4. `infra` cài đặt `port`, được import `domain`/`port`, không gọi ngược `http`.
5. `http` nhận request, gọi `app`, đổi lỗi domain/app sang mã HTTP. Không chứa nghiệp vụ.
   `http` cũng được import shared kernel `disk` để trả dung lượng hoặc lỗi đầy đĩa
   (hiện `radio/http` và `download/http` dùng).
6. Chỉ `server` (hoặc `cmd`) được tạo đối tượng cụ thể của các tầng và nối chúng lại.

Ví dụ đúng: `radio/http` gọi `app.Library.Upload`; `app.Library` gọi `port.TrackStore.Save`;
`radio/infra.FileStore` cài `Save`; `main`/`server` tạo `FileStore` và truyền vào.

Ví dụ sai: `radio/app` import `radio/infra`; `radio/domain` đọc file bằng `os.ReadFile`;
`download/http` gọi thẳng `exec.Command("yt-dlp")`.

## Port và adapter

- Chỉ tạo port cho thứ **có thể thay hoặc cần giả lập khi test**: lưu file, gọi lệnh ngoài,
  đồng hồ, broadcast, đọc dung lượng đĩa.
- Không tạo repository/aggregate máy móc cho logic đơn giản. Một interface 1–3 method là đủ.
- Tên port nói việc app cần, không nói công nghệ: `TrackStore`, `Fetcher`, `Enqueuer`,
  không phải `FileSystemRepository` hay `YTDLPWrapper`.
- Interface do phía dùng (app) định nghĩa. Adapter chỉ cần thoả mãn, không cần import interface
  nếu cùng package đã import.

## Giao tiếp giữa các context

- Không import package nội bộ của context khác (`radio` không import `download/http`...).
- Nếu cần gọi nhau, bên gọi định nghĩa interface nhỏ và composition root truyền đối tượng
  thoả mãn vào. Ví dụ `download` cần xếp bài: định nghĩa `Enqueuer { Enqueue(path string) error }`;
  `radio/app.Player` tình cờ có đúng method đó nên được truyền vào.
- Không truyền con trỏ sang struct nội bộ; chỉ truyền qua interface.

## Composition root

- `apps/api/internal/server/server.go` (`server.New(ctx, cfg)`) tạo:
  store → disk checker → hub → player → library → rooms → downloader → routes → handler.
- `apps/api/cmd/server/main.go` chỉ đọc cờ, gọi `server.New`, chạy `http.Server`, log LAN URL,
  tắt êm khi có SIGINT/SIGTERM.
- Mọi goroutine nền (phát nhạc, tải nhạc, ticker đẩy thư viện) nhận `ctx` và dừng khi `ctx` huỷ.
- Muốn test toàn bộ HTTP/WS: dùng `server.New(ctx, cfg)` với thư mục tạm và `httptest`.

## Thêm một use case mới (checklist)

1. Xác định nó thuộc context nào; nếu thuộc 2 context, dùng interface nhỏ ở một bên.
2. Viết logic thuần vào `domain` nếu có thể test không cần I/O.
3. Thêm method vào `app`, khai báo port nếu cần I/O.
4. Cài port trong `infra`, map lỗi sang lỗi domain/app đã định nghĩa.
5. Thêm handler trong `http`, khai báo route theo `rules/03-api-contract.md`.
6. Nối trong `server.New`; thêm test domain + smoke/integration test HTTP/WS.
7. Cập nhật rules nếu hợp đồng hoặc kiến trúc đổi.
