# AGENTS.md — RealNet

Điểm vào cho người và AI coding agent khi làm việc trong repo này.

## Cấu trúc nhanh

- `apps/api/` — backend Go, tổ chức DDD. `cmd/server/main.go` chỉ chạy server;
  `internal/server/server.go` là composition root (nối tầng + routes + WebSocket).
- `apps/web/` — frontend Next.js 16 (static export) + React 19 + TypeScript.
  Build ra `out/`, copy vào `apps/api/internal/web/dist/`, Go nhúng bằng `go:embed`.
- `packages/` — chỗ dành cho thư viện dùng chung; hiện chỉ có `packages/README.md`, chưa có package code nào.
- `deploy/` — systemd unit + hướng dẫn EC2. `docs/` — kế hoạch. `rules/` — rules chi tiết.

## Lệnh thường dùng

```bash
make dev-api      # Go :8080, CORS cho http://localhost:3000
make dev-web      # Next dev :3000
make test         # go test ./... + npm test trong apps/web
make build        # build-web (npm ci + next build + copy dist) rồi build-api -> bin/mp3radio
make build-web    # chỉ frontend -> apps/api/internal/web/dist
make fmt          # gofmt -w apps
```

Kiểm tra trước khi xong việc: `make test` và (nếu sửa frontend) `cd apps/web && npm run typecheck && npm run build`.
Nếu sửa cả hai tầng: `make build`.

## Rules phải đọc trước khi sửa

| Việc bạn làm | Đọc rule |
| --- | --- |
| Thêm/sửa Go, tầng, context, port | [rules/01-architecture-ddd.md](rules/01-architecture-ddd.md), [rules/02-go-conventions.md](rules/02-go-conventions.md) |
| Thêm/đổi endpoint, JSON, WebSocket | [rules/03-api-contract.md](rules/03-api-contract.md) |
| Sửa UI, hook, audio, WebSocket client | [rules/04-frontend-react.md](rules/04-frontend-react.md) |
| Thêm/sửa test | [rules/05-testing.md](rules/05-testing.md) |
| Sửa workflow, deploy, service | [rules/06-deploy-ci.md](rules/06-deploy-ci.md) |

Mục lục đầy đủ và cách tái dùng bộ rules: [rules/00-index.md](rules/00-index.md).

## Điều cấm / cần tránh

- Không import chéo bounded context trong `apps/api/internal`; nối ở `internal/server`.
- Không đưa `net/http`, WebSocket, `os/exec`, `syscall` vào `domain` hoặc `app`.
- Không dùng SSR, Server Actions, middleware, API routes của Next — app là static export.
- Không gọi `fetch`/`WebSocket` trực tiếp trong component; dùng `lib/api.ts`, `lib/socket.ts`,
  `hooks/useRadio.ts`.
- Không đổi thuật toán đồng bộ âm thanh (`lib/audio-engine.ts`) khi chưa thử trên máy thật.
- Không commit `apps/web/node_modules`, `.next`, `out`, file trong `apps/api/internal/web/dist`
  (trừ `.gitkeep`), không commit `.env`, không commit file `.mp3` trong `music/`.
- Không sửa dữ liệu trong `music/` hoặc `.env` khi chỉ đang refactor code.
- Không phá vỡ hợp đồng API trong `rules/03-api-contract.md` mà không cập nhật cả ba:
  backend, `apps/web/lib/api.ts`, và rule.

## Checklist hoàn thành

- [ ] Code đúng tầng/context theo rules kiến trúc.
- [ ] API/WS thay đổi thì cập nhật rule + frontend client + smoke/integration test + test frontend.
- [ ] `make test` xanh.
- [ ] Sửa frontend thì `npm run typecheck` và `npm run build` xanh.
- [ ] Sửa deploy thì đường dẫn build và `deploy/mp3radio.service` vẫn khớp cờ dòng lệnh.
- [ ] Ghi chú điều chưa kiểm chứng được (ví dụ iOS thật, EC2 thật) trong câu trả lời.
