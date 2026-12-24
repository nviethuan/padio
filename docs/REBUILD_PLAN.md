# Kế hoạch làm lại RealNet (mono repo + Go DDD + frontend Next.js)

> Trạng thái: **đã dựng xong code trên nhánh `rewrite/mono-ddd`** (nhánh `main` giữ bản cũ);
còn kiểm tra thủ công trên iOS, deploy EC2 và trộn nhánh.

## 1. Quyết định đã chốt

| Hạng mục | Quyết định |
| --- | --- |
| Frontend | Next.js static export, build ra file tĩnh, nhúng vào binary Go (`go:embed`) |
| Phạm vi | Backend Go DDD + frontend mới + rules |
| Livestream WebRTC | Bỏ khỏi repo |
| Rules | `AGENTS.md` + `rules/*.md` (markdown dùng cho người và mọi AI agent) |
| API | Được thiết kế lại; dùng tiền tố `/api/v1`, frontend mới dùng API mới |
| Cách làm | Viết mới hoàn toàn trên nhánh mới |
| Test | Unit test phần lõi (MP3, tên bài, jump, auth, download URI/percent) + smoke test HTTP/WebSocket |
| Cấu trúc | `apps/api` + `apps/web` + `packages/` (`packages/` hiện chỉ có `README.md`) |

## 2. Hiện trạng ban đầu (nhánh main)

| Thành phần | File cũ | Ghi chú |
| --- | --- | --- |
| Server radio | `main.go` (1.166 dòng) | package `main`, Hub/Radio/HTTP trong một file |
| Đăng nhập | `auth.go` | USN/PASS từ `.env`, phiên trong bộ nhớ, cookie |
| Tải YouTube | `youtube.go` | `yt-dlp` + `ffmpeg`, job queue |
| WebSocket | `ws.go` | phòng `/now`, `/jobs`, `/tracks`, `/disk` |
| Giao diện | `index.html` (572 dòng) | HTML + JS thuần nhúng bằng `go:embed` |
| Livestream | `livestream/`, `static/` | Binary WebRTC riêng (đã bỏ) |
| Deploy | `deploy/`, `.github/workflows/` | GitHub Actions → EC2 systemd |
| Test | không có | — |

## 3. Phân tích HTML → React / Next.js

**Kết luận: khả thi và hoạt động tốt** nếu dùng **Next.js ở chế độ static export**.
Không cần SSR, không cần Node server trên EC2.

- App chỉ có 1 màn hình, toàn bộ logic ở client (audio, WebSocket, cookie, localStorage).
  Không có nhu cầu SEO hay render phía server.
- Mọi tính năng dùng Web API chuẩn, React gọi được như cũ: `<audio>`, WebSocket,
  `MediaSession`, `localStorage`, `FormData`.
- Phần khó nhất là đồng bộ âm thanh (ping RTT, seek, `playbackRate` 0.97/1.03, bù trễ,
  mở khoá audio iOS) được giữ nguyên thuật toán, tách thành `apps/web/lib/audio-engine.ts`.

Cách đã làm:

- Next.js App Router, `output: 'export'`, component `'use client'`.
- Build ra `apps/web/out`, Makefile copy vào `apps/api/internal/web/dist`, Go nhúng bằng
  `//go:embed all:dist`.
- Tách hook: `lib/socket.ts` (WebSocket tự nối lại), `hooks/useRadio.ts` (trạng thái + hành động),
  `lib/audio-engine.ts` (engine phát nhạc).
- Component: `RadioApp`, `MarqueeTitle`, `TrackList`, `LoginModal`. CSS chuyển nguyên từ trang cũ.
- Dev: Next cổng 3000 gọi API sang Go cổng 8080 (`NEXT_PUBLIC_API_BASE` + `-cors`).

Rủi ro đã xử lý:

| Rủi ro | Cách xử lý |
| --- | --- |
| iOS chỉ phát audio khi `play()` gọi đồng bộ trong click | `engine.start()` gọi `unlock()` (silent WAV) ngay trong `onClick`, trước mọi `await` |
| StrictMode gọi effect 2 lần ở dev | WebSocket/engine có cleanup, cờ `stopped`/`destroyed` |
| Hydration lệch do `localStorage`/`window`/`Audio` | Engine chỉ tạo trong `useEffect`; không đọc `window` khi render |
| Proxy WebSocket của Next dev chưa chắc chạy | Không dùng proxy: gọi thẳng Go qua `NEXT_PUBLIC_API_BASE` + CORS có credentials |
| Build 2 tầng (web + Go) | `Makefile` + CI làm đúng thứ tự; `dist` chỉ giữ `.gitkeep` trong git |
| Không có Node trên EC2 | Chỉ build frontend trong CI; binary Go vẫn 1 file |

## 4. Kiến trúc backend Go (DDD)

```
apps/api/
├── cmd/server/main.go          # chỉ đọc config, chạy HTTP server, graceful shutdown
└── internal/
    ├── auth/                   # domain credentials | app service + session port | infra .env + memory | http
    ├── radio/                  # domain MP3 + tên bài + jump | app Player + Library | port | infra filestore + hub | http
    ├── download/               # domain Job/URL/percent | app Service + Fetcher port | infra yt-dlp | http
    ├── disk/                   # Statfs checker + ErrFull (dùng chung)
    ├── web/                    # go:embed frontend dist
    ├── server/                 # composition root + routes + WebSocket rooms (dùng cả cho test)
    └── platform/               # config, httpx, ws room
```

Quy tắc phụ thuộc: `domain` không import tầng khác; `app` chỉ dùng `domain` + `port`;
`infra`/`http` cài port; `cmd`/`server` nối các tầng. Không import chéo giữa các context;
`download` giao tiếp với `radio` qua interface nhỏ (`Enqueuer`, `SpaceChecker`, `LibraryNotifier`).

Mapping từ code cũ:

| Code cũ | Chỗ mới |
| --- | --- |
| `Hub` (chunk, history, broadcast), `handleStream` | `radio/infra/hub.go`, `radio/http/handler.go` (`/api/v1/stream`) |
| `Radio` (Run, queue, jump, playFile), parse MP3 | `radio/app/player.go`, `radio/domain/mp3.go`, `radio/domain/jump.go` |
| Lưu/đổi tên/xoá/upload bài | `radio/app/library.go`, `radio/infra/filestore.go` |
| `Auth`, `.env`, phiên, cookie | `auth/{domain,app,infra,http}` |
| `Downloader`, `Job`, yt-dlp | `download/{domain,app,infra,http}` |
| `diskUsage`, `hasSpaceFor` | `disk/disk.go` + `radio/app/library.go` |
| `wsRoom`, `throttle` | `platform/ws/room.go` |
| `index.html`, `go:embed` | `apps/web` + `api/internal/web` |
| `livestream/`, `static/` | Đã bỏ |

Hợp đồng API mới: xem [rules/03-api-contract.md](../rules/03-api-contract.md).

## 5. Các giai đoạn và trạng thái

- [x] Giai đoạn 0 — Baseline: tạo nhánh mới, danh sách hợp đồng cũ, xác định phần giữ nguyên.
- [x] Giai đoạn 1 — Dựng mono repo, viết backend Go theo DDD, giữ nguyên hành vi phát nhạc.
- [x] Giai đoạn 2 — Frontend Next.js static export, nhúng vào Go, API client + WebSocket + audio engine.
- [x] Giai đoạn 3 — Rules tái sử dụng (`AGENTS.md`, `rules/*.md`).
- [x] Giai đoạn 4 — Makefile, workflow deploy CI (Node + Go), tài liệu README/EC2.
- [x] Giai đoạn 5 — Test: unit test domain/auth/download + smoke test HTTP/WebSocket.
- [ ] Kiểm tra thủ công trên điện thoại thật (iOS Safari: mở khoá audio, media session, khoá màn hình).
- [ ] Chạy thử deploy lên EC2 (cần secrets của bạn).
- [ ] Trộn nhánh `rewrite/mono-ddd` vào `main` khi đã ổn định.

## 6. Việc còn lại / rủi ro

- **iOS Safari**: cần nghe thử trên máy thật; đây là phần dễ khác nhất giữa HTML thuần và React.
- **Deploy EC2**: workflow đã cập nhật build frontend rồi Go; cần push lên `main` (hoặc chạy workflow) để xác nhận.
- **API mới**: nếu còn client cũ gọi các đường dẫn cũ (`/stream`, `/now`, `/tracks`, `/add`, `/jobs`, `/disk`...)
  thì cần cập nhật client đó sang `/api/v1/...` (xem `rules/03-api-contract.md`).
- **Kiến trúc**: giữ context nhỏ; chỉ tạo interface cho thứ cần thay/thử (store, clock, fetcher, broadcaster, disk).
