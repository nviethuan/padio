# 00 — Mục lục rules

Bộ rules này viết để dùng lại: người đọc và mọi AI coding agent đều đọc cùng một nguồn.

| File | Nội dung | Dùng khi |
| --- | --- | --- |
| [01-architecture-ddd.md](01-architecture-ddd.md) | Bounded context, tầng, hướng phụ thuộc, port/adapter, composition root | Thiết kế hoặc di chuyển code Go |
| [02-go-conventions.md](02-go-conventions.md) | Quy ước Go: lỗi, context, đồng thời, log, đặt tên | Viết/sửa bất kỳ file Go |
| [03-api-contract.md](03-api-contract.md) | Hợp đồng HTTP + WebSocket, mã lỗi, quy tắc thay đổi | Thêm/đổi endpoint hoặc bản tin WS |
| [04-frontend-react.md](04-frontend-react.md) | Next static export, React client, engine audio, WebSocket | Sửa UI/hook dữ liệu |
| [05-testing.md](05-testing.md) | Test gì, ở tầng nào, chạy thế nào | Thêm/sửa logic |
| [06-deploy-ci.md](06-deploy-ci.md) | Build web → Go, CI, EC2, systemd | Sửa build/deploy |

## Cách tái dùng cho repo khác

1. Copy thư mục `rules/` và `AGENTS.md` sang repo mới.
2. Sửa phần "Cấu trúc nhanh", bảng lệnh và "Điều cấm" cho khớp repo mới.
3. Giữ nguyên cấu trúc file `00`…`06`; thêm rule mới theo số tiếp theo.
4. Khi kiến trúc hoặc hợp đồng API đổi, sửa rule trong **cùng commit** với code.
5. Trong PR/commit, ghi rõ rule nào đã áp dụng nếu thay đổi chạm nhiều tầng.

## Thứ tự đọc gợi ý

- Người mới: `AGENTS.md` → `00` → `01` → `03`.
- Sửa backend: `01` → `02` → `05`.
- Sửa frontend: `04` → `03` → `05`.
- Sửa deploy: `06` → `03` → `04`.
