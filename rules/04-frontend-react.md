# 04 — Frontend Next.js / React

## Ràng buộc Next.js

- `next.config.ts` dùng `output: 'export'`. App là **static export**: không có SSR runtime,
  không Server Actions, không API routes, không middleware, không dynamic route phía server.
- Mọi component dùng state/effect/trình duyệt phải có `'use client'` ở dòng đầu.
- Không đọc `window`, `document`, `localStorage`, `Audio` khi render; chỉ đọc trong `useEffect`,
  handler hoặc constructor của class được tạo trong effect.
- Không dùng `next/image` với ảnh tối ưu phía server (đã đặt `images.unoptimized: true`).
- Build ra `out/`; `make build-web` copy sang `apps/api/internal/web/dist/`. Không commit kết quả build.
- `next build` tự sửa `tsconfig.json` (`jsx: react-jsx`, thêm `.next/types` và `.next/dev/types`);
  không hoàn tác các thay đổi đó.
- `next.config.ts` đặt `agentRules: false` và `experimental.agentUpgrade: false` để Next không
tự sinh `apps/web/AGENTS.md`; rules của repo nằm ở gốc.

## Gọi API và WebSocket

- Mọi HTTP đi qua `lib/api.ts` (`api.*`, `ApiError`); mọi WebSocket đi qua `lib/socket.ts`
  (`ReconnectingSocket`) hoặc `hooks/useRadio.ts`. Không `fetch`/`new WebSocket` rải rác trong component.
- URL lấy từ `API_BASE` (`NEXT_PUBLIC_API_BASE`, rỗng ở production = cùng origin).
  Dev dùng `.env.development` trỏ `http://localhost:8080`; Go chạy `-cors http://localhost:3000`.
- Luôn `credentials: 'include'` để gửi cookie đăng nhập.
- `401` từ API hành động (trừ `/auth/login`) mở modal đăng nhập; lỗi khác hiện ở `#state`.
- WebSocket phải có cleanup: `socket.stop()` trong hàm cleanup của `useEffect`, từ chối mọi ping
  đang chờ khi đóng/unmount. Chống StrictMode gọi effect 2 lần.
- Khi server đổi trạng thái, cập nhật state từ bản tin đẩy.

## Audio (phần nhạy cảm)

- `lib/audio-engine.ts` luôn phát `/api/v1/stream` liên tục từ cú chạm Play đầu tiên. Không thay
  `src` khi màn hình khóa hoặc khi đổi bài: server nối các frame MP3 trong cùng stream để Safari iOS
  giữ audio output. Chấp nhận độ trễ nghe khác nhau giữa client.
- **Mở khoá iOS:** `engine.start()` phải gọi `unlock()` (phát WAV im lặng) đồng bộ ngay trong
  `onClick`, trước mọi `await`. Không chuyển sang async trước khi gọi `play()`.
- Engine tách khỏi React; component/hook chỉ gọi method (`start`, `stop`, `destroy`).
- Đổi hành vi audio phải thử trên iPhone/Safari thật (mở khoá, khoá màn hình, chuyển tab,
  chuyển bài). Nếu chưa thử được, nói rõ trong câu trả lời.

## UI và state

- Một hook tổng `useRadio` quản lý trạng thái và hành động; component con nhận props.
- Giữ nguyên giao diện và CSS hiện có (`app/globals.css`, id/class gốc như `#app`, `#btn`,
  `#tracks`, `#login`, `.tr.cur`, ...). Nếu đổi giao diện, cập nhật cả CSS và chụp/kiểm tra thực tế.
- Ẩn phần quản trị (nút bật/dừng radio, chuyển bài, form YouTube, upload, nút đổi tên/xoá)
  khi chưa đăng nhập; hiện lại sau khi `/auth/me` trả `loggedIn: true`.
- Form YouTube/upload bị khoá khi ổ đĩa sắp đầy (`disk.minfree > 0 && disk.free < disk.minfree`)
  và dòng `#disk` chuyển màu đỏ.
- Tên bài dài chạy marquee (`MarqueeTitle`), đo lại bằng `ResizeObserver`.
- Danh sách bài tự cuộn tới bài đang phát nếu nằm ngoài vùng nhìn thấy.

## Kiểm tra

- Trước khi xong: `make test` (hoặc `cd apps/web && npm test`) và
  `cd apps/web && npm run typecheck && npm run build`.
- Chạy dev: `make dev-api` + `make dev-web`, mở `http://localhost:3000/`.
- Không thêm thư viện UI/state nặng khi React state + CSS hiện tại đủ dùng.
