# RealNet — MP3 Radio

Radio MP3 tự host: server đọc các file `.mp3` trong một folder và phát lặp vô hạn qua HTTP,
có trang web nghe nhạc, đồng bộ theo vị trí server, quản lý bài hát và thêm nhạc từ YouTube.

Repo tổ chức dạng mono repo:

```
realnet/
├── apps/
│   ├── api/                    # Backend Go theo DDD (bounded context + ports/adapters)
│   │   ├── cmd/server/         # main: composition root + HTTP server
│   │   └── internal/
│   │       ├── auth/           # đăng nhập USN/PASS, phiên trong bộ nhớ
│   │       ├── radio/          # domain MP3, player, playlist, stream, thư viện bài
│   │       ├── download/       # tải YouTube qua yt-dlp + ffmpeg
│   │       ├── disk/           # kiểm tra dung lượng ổ đĩa
│   │       ├── web/            # //go:embed frontend đã build
│   │       ├── server/         # nối các tầng + routes + WebSocket
│   │       └── platform/       # config, JSON helper, WebSocket room
│   └── web/                    # Frontend Next.js (static export) + React + TypeScript
├── packages/                   # chỗ dành cho thư viện dùng chung (hiện chỉ có README.md)
├── deploy/                     # systemd unit + hướng dẫn EC2
├── docs/                       # kế hoạch làm lại
├── rules/                      # rules dùng lại cho người và AI
├── .github/workflows/          # CI build frontend + Go và deploy lên EC2
├── AGENTS.md                   # điểm vào cho AI coding agent
├── .env.example                # mẫu USN/PASS
├── go.mod / go.sum             # module Go ở gốc repo
└── Makefile
```

## Yêu cầu

- Go 1.25+
- Node.js 20.9+ (Next 16 yêu cầu; CI dùng Node 22; chỉ cần khi build/dev frontend)
- `yt-dlp` và `ffmpeg` (không bắt buộc — chỉ cần để thêm nhạc từ YouTube)

## Chạy nhanh (1 binary)

```bash
cp .env.example .env        # sửa USN/PASS
make build                  # build frontend + binary bin/mp3radio
./bin/mp3radio -addr :8080 -dir ./music -env .env
```

Mở `http://localhost:8080/`. Các cờ dòng lệnh:

| Cờ | Mặc định | Ý nghĩa |
| --- | --- | --- |
| `-addr` | `:8080` | Địa chỉ lắng nghe |
| `-dir` | `./music` | Folder chứa file `.mp3` |
| `-env` | `.env` | File chứa `USN` và `PASS` để đăng nhập |
| `-shuffle` | `false` | Xáo trộn thứ tự mỗi vòng |
| `-prebuffer` | `0` | Gửi sẵn audio quá khứ cho client mới (ví dụ `1s`) |
| `-minfree` | `300` | Dung lượng trống tối thiểu (MB) để nhận bài mới; `0` = tắt chặn |
| `-maxmin` | `15` | Độ dài tối đa (phút) của video YouTube được nhận |
| `-ytdlp` | `yt-dlp` | Đường dẫn hoặc tên lệnh yt-dlp |
| `-token` | rỗng | Nếu khác rỗng, `POST /api/v1/downloads` nhận thêm header `X-Token` |
| `-cors` | rỗng | Origin được gọi API cross-origin (chỉ dùng khi dev) |

## Phát triển

Mở 2 terminal:

```bash
make dev-api     # Go ở cổng 8080, cho phép origin http://localhost:3000
make dev-web     # Next.js ở cổng 3000, API trỏ sang http://localhost:8080
```

Mở `http://localhost:3000/`. Khi dev frontend riêng, cookie đăng nhập vẫn hoạt động vì
Go bật CORS cho đúng origin trong `-cors` và `localhost` cùng site.

## Kiểm tra

```bash
make test        # go test ./... + npm test (frontend trong apps/web)
make build       # build-web + build-api
```

## Tài liệu

- [Quy ước và rules](AGENTS.md) — kiến trúc DDD, API, frontend, test, deploy
- [Hợp đồng API](rules/03-api-contract.md)
- [Deploy lên EC2](deploy/EC2.md)
- [Kế hoạch làm lại](docs/REBUILD_PLAN.md)

## Livestream

Bản livestream WebRTC (OBS qua WHIP/WHEP) đã được bỏ khỏi nhánh này theo quyết định làm lại.
Nếu cần, xem lại nhánh `main` cũ.
