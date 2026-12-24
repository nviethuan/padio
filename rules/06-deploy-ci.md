# 06 — Build, CI và deploy

## Thứ tự build

1. Frontend: `cd apps/web && npm ci && npm run build` → `apps/web/out/`.
2. Copy `out/.` vào `apps/api/internal/web/dist/` (giữ `.gitkeep`).
3. Go: `go build -trimpath -o dist/mp3radio ./apps/api/cmd/server`.
4. Binary chứa luôn frontend nhờ `//go:embed all:dist` trong `apps/api/internal/web`.

Làm tự động bằng `make build` (local) hoặc workflow (CI). Không được build Go trước khi copy
frontend nếu muốn binary có UI mới; nếu chỉ sửa Go, `make build-api` đủ.

## CI test: `.github/workflows/test.yml`

- Trigger: `pull_request` vào `main` (mở hoặc cập nhật PR).
- Job `test` (Go): checkout → setup-go (theo `go.mod`, cache) → `go test ./...`.
- Job `web` (FE): checkout → setup-node 22 (cache npm theo `apps/web/package-lock.json`) →
  `npm ci` → `npm test` (Vitest + jsdom trong `apps/web/tests`) → `npm run typecheck` →
  `npm run build` (kiểm tra static export, không copy vào Go).
- Không deploy.
- Deploy workflow ở dưới chỉ chạy khi push lên `main` hoặc chạy tay.

## CI: `.github/workflows/deploy.yml`

- Trigger: push lên `main` hoặc `Run workflow`.
- Bước: checkout → setup-go (theo `go.mod`) → setup-node 22 (cache npm theo `apps/web/package-lock.json`)
  → `go test ./...` → `npm ci` → `npm test` → `npm run typecheck` → `npm run build` + copy dist
  → SSH setup → chọn kiến trúc (`EC2_ARCH` hoặc
  `uname -m`) → build Go `CGO_ENABLED=0 GOOS=linux GOARCH=... ./apps/api/cmd/server` →
  `scp` binary + `deploy/mp3radio.service` → cài và restart trên EC2 → `curl /healthz`.
- Secrets: `EC2_HOST`, `EC2_USER`, `EC2_SSH_KEY`. Variable tuỳ chọn: `EC2_ARCH` (`amd64`/`arm64`).
- Không cần Node/ffmpeg trên EC2 cho frontend; chỉ cần `yt-dlp`/`ffmpeg` nếu dùng tải YouTube
  (xem `deploy/EC2.md`).

## Service trên EC2

- Binary: `/opt/mp3radio/mp3radio`, user `mp3radio`, cổng 80 qua `CAP_NET_BIND_SERVICE`.
- Unit: `deploy/mp3radio.service`, `WorkingDirectory=/opt/mp3radio` (để đọc `.env`).
- Cờ trong `ExecStart`:
  `/opt/mp3radio/mp3radio -addr :80 -dir /opt/mp3radio/music -minfree 4096 -maxmin 240`.
  Nếu đổi tên/ý nghĩa cờ trong `platform/config`, phải sửa unit và ghi chú deploy.
- Giữ nguyên qua deploy: `/opt/mp3radio/music`, `/opt/mp3radio/.env`, (và `cookies.txt` nếu có).
  Không đưa các file này vào workflow.
- Kiểm tra sau deploy: `curl http://127.0.0.1/healthz` → `ok`; log `journalctl -u mp3radio -n 50`.
- Rollback: `git revert` commit trên `main` rồi push (workflow deploy lại bản trước), hoặc giữ
  binary cũ trên EC2 trước khi thay.

## Local build

```bash
make build          # bin/mp3radio có frontend nhúng
./bin/mp3radio -addr :8080 -dir ./music -env .env
```

Không commit: `bin/`, `apps/web/node_modules/`, `apps/web/.next/`, `apps/web/out/`,
`apps/api/internal/web/dist/*` (trừ `.gitkeep`), `.env`, `music/*.mp3`.

## Khi đổi API

Deploy backend và frontend cùng một binary nên không lệch phiên bản. Nếu có client ngoài dùng
API, phải giữ tương thích hoặc thông báo trước — xem `rules/03-api-contract.md`.
