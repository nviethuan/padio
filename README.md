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

Cài `yt-dlp` bằng file chạy sẵn vào `/usr/local/bin` (không dùng `pip3` toàn máy, vì Debian/Ubuntu mới chặn cách đó):

```bash
sudo curl -L https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp -o /usr/local/bin/yt-dlp
sudo chmod 755 /usr/local/bin/yt-dlp
```

File này cần `python3` (Ubuntu có sẵn; Amazon Linux thì `sudo dnf install -y python3`).

**Lưu ý:** đừng cài bằng `pip install --user` (file nằm ở `~/.local/bin`). Service chạy bằng user `mp3radio`, nên `PATH` của service chỉ có `/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`. Nếu `which yt-dlp` ra `/home/ubuntu/.local/bin/yt-dlp` thì app báo `server chưa cài yt-dlp hoặc ffmpeg`. File `pip` tạo ra cũng chỉ là script nhỏ trỏ tới Python trong `/home/ubuntu`, chạy bằng user `mp3radio` sẽ bị `Permission denied`. Phải cài lại bằng file chạy sẵn ở trên.

Sau này cập nhật: `sudo yt-dlp -U`.

## 3. Cài thêm cho YouTube (bắt buộc nếu tải YouTube bị lỗi)

Các bước dưới đây là kinh nghiệm thực tế trên EC2 (IP datacenter bị YouTube chặn). Thiếu bước nào sẽ gặp lỗi tương ứng.

**a. Kiểm tra service thấy cả hai lệnh:**

```bash
sudo -u mp3radio env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
  sh -c 'command -v yt-dlp ffmpeg; yt-dlp --version'
```

Kết quả phải ra `/usr/local/bin/yt-dlp`, `/usr/bin/ffmpeg` và số phiên bản. Nếu ra `Permission denied` thì file `yt-dlp` đang là script của `pip`; xoá và cài lại bằng file chạy sẵn như mục 2.

**b. Cài Deno (JS runtime):**

YouTube đưa ra thử thách JavaScript (`n challenge`). Không có runtime thì yt-dlp báo `n challenge solving failed` và `Only images are available for download`.

```bash
# Kiểm tra kiến trúc: x86_64 → amd64, aarch64 → arm64
uname -m
sudo curl -L https://github.com/denoland/deno/releases/latest/download/deno-x86_64-unknown-linux-gnu.zip -o /tmp/deno.zip
sudo apt-get install -y unzip
sudo unzip -o /tmp/deno.zip -d /usr/local/bin
sudo chmod 755 /usr/local/bin/deno
rm /tmp/deno.zip
deno --version    # cần 2.3.0 trở lên
```

Với `aarch64`, đổi tên file zip thành `deno-aarch64-unknown-linux-gnu.zip`.

**c. Dùng cookies YouTube** (IP EC2 hay bị báo `Sign in to confirm you're not a bot`):

1. Trên máy bạn, cài extension xuất cookies (ví dụ "Get cookies.txt LOCALLY"), đăng nhập YouTube (nên dùng tài khoản phụ), xuất file `cookies.txt`.
2. Copy lên EC2:

```bash
scp cookies.txt ubuntu@<EC2_HOST>:/tmp/cookies.txt
```

3. Trên EC2, đặt quyền để **cả root và user `mp3radio`** đọc và ghi được. yt-dlp ghi lại cookies khi thoát; nếu file chỉ có quyền đọc (640) sẽ báo `PermissionError: [Errno 13] Permission denied`:

```bash
sudo install -o root -g mp3radio -m 660 /tmp/cookies.txt /opt/mp3radio/cookies.txt
rm /tmp/cookies.txt
```

Cookies hết hạn sau vài tuần đến vài tháng; khi đó lỗi bot sẽ quay lại, cần xuất lại file mới. Dùng cookies có thể bị YouTube hạn chế tài khoản.

**d. Tạo `/etc/yt-dlp.conf`:**

App chạy `yt-dlp` không có cờ cookies, nên đặt các tuỳ chọn này vào file cấu hình chung. yt-dlp đọc `/etc/yt-dlp.conf` cho mọi user, vì vậy app tự dùng mà không cần build lại.

```bash
printf '%s\n' '--cookies /opt/mp3radio/cookies.txt' > /tmp/yt-dlp.conf
sudo install -m 644 /tmp/yt-dlp.conf /etc/yt-dlp.conf
rm /tmp/yt-dlp.conf
cat /etc/yt-dlp.conf
```

Nếu vẫn báo `n challenge solving failed` dù đã có Deno, thêm dòng tải script giải:

```bash
echo '--remote-components ejs:github' | sudo tee -a /etc/yt-dlp.conf
```

**e. Thử bằng CLI trước khi thử trên UI** (chạy đúng user của service):

```bash
sudo -u mp3radio /usr/local/bin/yt-dlp -v --no-playlist --skip-download --print title \
  "https://youtu.be/<video-id>" 2>&1 | grep -Ei 'config|JS runtime|ERROR|title' | tail -8
```

Phải thấy dòng `[debug] System config "/etc/yt-dlp.conf"`, `[debug] JS runtimes: deno-...` và tên video. Cả 3 bước a, b, c xong thì restart và thử trên UI:

```bash
sudo systemctl restart mp3radio
journalctl -u mp3radio -n 20 --no-pager | grep -iE 'YouTube|tải lỗi'
```

Log khởi động phải có `YouTube: đã bật (yt-dlp=yt-dlp, tối đa 15 phút/video)`.

**f. Tăng giới hạn độ dài video (`-maxmin`):**

Mặc định app từ chối video dài hơn 15 phút, báo lỗi `video dài ..., vượt giới hạn 15 phút`. Muốn nhận video dài hơn, sửa `deploy/mp3radio.service` ở repo rồi push lên `main` (workflow copy file service lên EC2 mỗi lần deploy, nên sửa trực tiếp trên server sẽ bị ghi đè):

```ini
ExecStart=/opt/mp3radio/mp3radio -addr :80 -dir /opt/mp3radio/music -minfree 4096 -maxmin 60
```

Muốn thử ngay trên server thì sửa file service rồi chạy `sudo systemctl daemon-reload && sudo systemctl restart mp3radio`.

**Chặn khi ổ đĩa sắp đầy (`-minfree`)**: cờ `-minfree` (đơn vị MB, mặc định `300`) là dung lượng trống tối thiểu để server nhận thêm bài mới. Khi ổ đĩa trống ít hơn mức này, server từ chối tải MP3 lên (`/tracks`) và tải từ YouTube (`/add`), còn trang web hiện cảnh báo đỏ ở dòng "Ổ đĩa" và tạm khoá hai nút thêm bài. Đặt `-minfree 0` để tắt chặn (trang cũng không hiện cảnh báo).

Muốn đổi mức này, sửa dòng `ExecStart` trong `deploy/mp3radio.service` ở repo rồi push lên `main` (workflow copy file service từ repo lên EC2 ở mỗi lần deploy, nên sửa trực tiếp trên server sẽ bị ghi đè):

```ini
ExecStart=/opt/mp3radio/mp3radio -addr :80 -dir /opt/mp3radio/music -minfree 1000
```

Sau khi deploy, kiểm tra giá trị đang chạy: `curl http://127.0.0.1/disk` (trường `minfree`, tính bằng byte).

## 4. Xem log và trạng thái service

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
