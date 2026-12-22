# Deploy lên EC2

Workflow: `.github/workflows/deploy.yml`. Chạy khi push lên `main`, hoặc bấm **Run workflow** trong tab Actions.

## 1. Secrets trên GitHub

Vào repo → **Settings → Secrets and variables → Actions**.

| Tên | Bắt buộc | Nội dung |
| --- | --- | --- |
| `EC2_HOST` | Có | IP công khai hoặc tên miền của EC2. |
| `EC2_USER` | Có | User SSH, ví dụ `ubuntu` (Ubuntu) hoặc `ec2-user` (Amazon Linux). User này cần `sudo` không mật khẩu. |
| `EC2_SSH_KEY` | Có | Nội dung private key SSH (dạng PEM, gồm cả dòng `BEGIN`/`END`). |

Repository variable (tab **Variables**, không bắt buộc):

| Tên | Nội dung |
| --- | --- |
| `EC2_ARCH` | `amd64` hoặc `arm64`. Bỏ trống thì workflow tự chạy `uname -m` trên EC2 để chọn kiến trúc. |

## 2. Chuẩn bị trên EC2 (làm 1 lần)

**Mở cổng 80:** trong Security Group của EC2, thêm inbound rule TCP port 80 (0.0.0.0/0).

**Tạo file `.env`** (USN/PASS để đăng nhập web, và đặt trong folder chạy của service):

```bash
sudo mkdir -p /opt/mp3radio/music
sudo tee /opt/mp3radio/.env >/dev/null <<'EOF'
USN=your_username
PASS=your_password
EOF
```

Workflow tự tạo user `mp3radio`, cài binary vào `/opt/mp3radio/mp3radio` và `chown` lại folder. Thư mục nhạc `/opt/mp3radio/music` và `.env` được giữ nguyên qua các lần deploy.

**Cài yt-dlp và ffmpeg** (không bắt buộc — chỉ cần để thêm bài từ YouTube; thiếu thì radio vẫn phát MP3 bình thường):

```bash
# Ubuntu
sudo apt-get update && sudo apt-get install -y ffmpeg

# Amazon Linux (ffmpeg cần bật repo có gói ffmpeg trước)
sudo dnf install -y ffmpeg
```

Cài `yt-dlp` bằng file chạy sẵn (không dùng `pip3` toàn máy, vì Debian/Ubuntu mới chặn cách đó):

```bash
sudo curl -L https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp -o /usr/local/bin/yt-dlp
sudo chmod a+rx /usr/local/bin/yt-dlp
```

File này cần `python3` (Ubuntu có sẵn; Amazon Linux thì `sudo dnf install -y python3`).

Cách khác: cài trong virtual environment rồi tạo lệnh `/usr/local/bin/yt-dlp`:

```bash
sudo python3 -m venv /opt/yt-dlp
sudo /opt/yt-dlp/bin/pip install -U yt-dlp
sudo ln -sf /opt/yt-dlp/bin/yt-dlp /usr/local/bin/yt-dlp
```

Sau này cập nhật: `sudo yt-dlp -U` (bản file chạy sẵn), hoặc `sudo /opt/yt-dlp/bin/pip install -U yt-dlp` (bản venv).

Kiểm tra: `which yt-dlp ffmpeg && yt-dlp --version`.

**Chặn khi ổ đĩa sắp đầy (`-minfree`)**: cờ `-minfree` (đơn vị MB, mặc định `300`) là dung lượng trống tối thiểu để server nhận thêm bài mới. Khi ổ đĩa trống ít hơn mức này, server từ chối tải MP3 lên (`/tracks`) và tải từ YouTube (`/add`), còn trang web hiện cảnh báo đỏ ở dòng "Ổ đĩa" và tạm khoá hai nút thêm bài. Đặt `-minfree 0` để tắt chặn (trang cũng không hiện cảnh báo).

Muốn đổi mức này, sửa dòng `ExecStart` trong `deploy/mp3radio.service` ở repo rồi push lên `main` (workflow copy file service từ repo lên EC2 ở mỗi lần deploy, nên sửa trực tiếp trên server sẽ bị ghi đè):

```ini
ExecStart=/opt/mp3radio/mp3radio -addr :80 -dir /opt/mp3radio/music -minfree 1000
```

Sau khi deploy, kiểm tra giá trị đang chạy: `curl http://127.0.0.1/disk` (trường `minfree`, tính bằng byte).

## 3. Xem log và trạng thái service

```bash
# Xem log trực tiếp (Ctrl+C để thoát)
sudo journalctl -u mp3radio -f

# 200 dòng log gần nhất
sudo journalctl -u mp3radio -n 200 --no-pager

# Trạng thái service
sudo systemctl status mp3radio

# Khởi động lại / dừng / xem lỗi khởi động
sudo systemctl restart mp3radio
sudo systemctl stop mp3radio
```

Kiểm tra nhanh từ chính EC2: `curl http://127.0.0.1/healthz` (trả `ok`). Từ ngoài: `http://<EC2_HOST>/`.
