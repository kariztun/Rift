# Rift

[![Release](https://img.shields.io/badge/release-v1.0.0-8b7cff)](https://github.com/kariztun/rift/releases/tag/v1.0.0)
[![CI](https://github.com/kariztun/rift/actions/workflows/ci.yml/badge.svg)](https://github.com/kariztun/rift/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-34d399)](LICENSE)

موتور تانلینگ سریع و تک‌پردازه با پشتیبانی از ترنسپورت‌های متعدد (مستقیم و ریورس)، **پنل وب فضایی دوزبانه (فارسی RTL و انگلیسی LTR)** با کره زمین سه‌بعدی زنده، مدیریت جفت‌شده سرورهای خارج و آپدیت از طریق تانل.

> برگرفته از پروژه متن‌باز [WatTunnel](https://github.com/JohnWatsoon/WatTunnel) (مجوز MIT)، بازطراحی و توسعه‌یافته توسط [KarizTun](https://github.com/kariztun).

## ویژگی‌های کلیدی

- **هویت و سرویس‌های مستقل:** دستور `rift` و `rprobe`، مسیرهای `/etc/rift` و `/run/rift`، سرویس‌های `riftd.service`، `rift@.service` و `rift-panel.service`.
- **ترنسپورت‌ها و باندینگ:** `tcp`، `tls`، `ws`، `wss`، `h2`، `h2c`، `grpc`، `udp`، `udp-hop`، `icmp`، `stealth`، `sudoku`، `xhttp`، `vision` (REALITY TLS 1.3 با سایت کاور)، `chameleon`، کریرهای shaped و باندینگ چندمسیره.
- **پنل وب فضایی دوزبانه (کاملاً آفلاین):**
  - کره زمین برداری سه‌بعدی (`Natural Earth 110m`) با مرزهای سفید کشورها و خطوط تانل زنده و چندلایه.
  - پشتیبانی کامل از فارسی RTL (فونت `Vazirmatn` تعبیه‌شده آفلاین) و انگلیسی LTR.
  - مودال «حذف امن» غیرمسدودکننده با نمایش همه هشدارها در یک مرحله، پشتیبانی از کلید `Enter` و نرمال‌سازی ارقام فارسی/عربی (`۰-۹`).
  - اصلاح باگ کد دوعاملی (TOTP) برای ارقام فارسی/فاصله و رفع خطای `409 lastlink` در تایید مجدد.
- **آپدیت از طریق تانل:** اول مستقیم، سپس میرور و در نهایت از طریق تانل‌های فعال (`rift update --via-tunnel [NAME]`).

## نصب آفلاین

```bash
bash rift-v1.0.0-installer-amd64.sh
# بازگشت به نسخه قبل در صورت نیاز:
bash rift-v1.0.0-installer-amd64.sh --rollback
```

## مجوز

MIT — فایل [LICENSE](LICENSE) را ببینید. قدردانی از پروژه اصلی: [WatTunnel](https://github.com/JohnWatsoon/WatTunnel).
