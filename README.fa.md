<p align="center">
  <img src="assets/banner.png" alt="Rift — موتور تانلینگ چندترنسپورت فضایی" width="100%">
</p>

<h1 align="center">Rift</h1>

<p align="center">
  <strong>موتور تانلینگ سریع و تک‌پردازه با پنل وب فضایی دوزبانه (فارسی RTL / انگلیسی LTR) و CLI طراحی Bento.</strong>
</p>

<p align="center">
  <a href="https://github.com/kariztun/rift/releases/tag/v1.0.0"><img src="https://img.shields.io/badge/release-v1.0.0-8b7cff" alt="Release v1.0.0"></a>
  <a href="https://github.com/kariztun/rift/actions/workflows/ci.yml"><img src="https://github.com/kariztun/rift/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/go-1.27-38bdf8" alt="Go 1.27">
  <img src="https://img.shields.io/badge/platform-linux%20amd64%20%7C%20arm64-1e293b" alt="Linux amd64 | arm64">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-34d399" alt="License: MIT"></a>
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>فارسی</strong>
</p>

---

## ویژگی‌های کلیدی

- **معماری تک‌پردازه Go** — اجرای تمام تانل‌ها درون یک سرویس سبک (`riftd.service` و `/run/rift/daemon.sock`) با پشتیبانی از حالت per-unit (`rift@.service`)؛ ارائه با باینری‌های `rift` و `rprobe` در مسیر `/etc/rift`.
- **ترنسپورت‌های پیشرفته ضد فیلترینگ** — افزوده شدن `stealth`، `sudoku`، `xhttp` (موتور استخراج‌شده Xray v26.12.22 با `packet-up`/`stream-up`/`stream-one`، `xmux` و `x_padding`)، `vision` (XTLS REALITY واقعی X25519 با سایت کاور) و `chameleon` کنار ترنسپورت‌های استاندارد TCP/TLS/WS/H2/gRPC/UDP/ICMP، کریرهای shaped و باندینگ چندمسیره (`balanced`، `adaptive`، `active-backup`، `replicate`).
- **پنل وب فضایی دوزبانه (کاملاً آفلاین)** — کره زمین برداری سه‌بعدی (`Natural Earth 110m`) با مرزهای سفید کشورها و خطوط تانل زنده، فونت فارسی تعبیه‌شده `Vazirmatn`، تم تاریک/روشن، مودال «حذف امن» غیرمسدودکننده (با نرمال‌سازی ارقام فارسی/عربی و کلید `Enter`) و تایید دوعاملی TOTP آفلاین‌امن با رفع خطای `409 lastlink`.
- **CLI جدید Bento Split-Pane** — لوگوی معماری سه‌خطی **RIFT**، اجرای آنی بدون تاخیر، دو پنل هم‌ارتفاع `COMMANDS` و `LIVE TUNNELS`، اسپارک‌لاین‌های Electric Violet → Sky Cyan و جداول داخل کادر Bento.
- **راه‌اندازی خودکار پنل وب HTTP** — پس از نصب تازه، پنل وب روی IP سرور و یک پورت رندوم آزاد بالا می‌آید؛ یوزرنیم و پسورد (مخفی با `•`) را می‌پرسد و اگر خالی بگذاری مقدار **۷ کاراکتری** تولید می‌کند و فقط مقادیر تولیدشده را کنار آدرس نشان می‌دهد.
- **آپدیت از طریق تانل و امضای RSA-3072** — دستور `rift update --via-tunnel [NAME]` به‌ترتیب از مسیر مستقیم → میرور → تانل فعال آپدیت را می‌گیرد. تمام فایل‌های ریلیز و اینستالرها با کلید اختصاصی **RSA-3072** امضا می‌شوند.

---

## تصاویر محیط کاربری

| پنل وب — نمای کلی (EN) | پنل وب — تانل‌ها (FA RTL) |
| :---: | :---: |
| ![نمای کلی پنل وب](assets/screenshots/panel-overview.png) | ![بخش تانل‌ها فارسی](assets/screenshots/panel-tunnels-fa.png) |
| **CLI — داشبورد Bento Split-Pane** | **اینستالر — ستاپ خودکار HTTP و رمز ۷ کاراکتری** |
| ![داشبورد CLI ریفت](assets/screenshots/cli-cockpit.png) | ![نصب و ستاپ خودکار پنل](assets/screenshots/cli-install.png) |

<details>
<summary><strong>تصاویر بیشتر پنل وب (سرورها و ترافیک)</strong></summary>

<br>

| کارت‌های سرورها | آمار ترافیک و بنچمارک |
| :---: | :---: |
| ![بخش سرورها](assets/screenshots/panel-servers.png) | ![آمار ترافیک](assets/screenshots/panel-traffic.png) |

</details>

---

## نصب سریع

### نصب آنلاین (پیشنهادی)

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/kariztun/rift/main/install.sh)
```

در نصب تازه، هر دو باینری `rift` و `rprobe` نصب می‌شوند، `riftd.service` فعال می‌شود، بهینه‌سازی کرنل (`bbr`، `fq`، بافر ۶۴ مگابایتی) اعمال می‌شود و **پنل وب HTTP** به‌صورت خودکار روی پورت رندوم (`20000–60000`) بالا می‌آید:

- ابتدا **یوزرنیم** و سپس **پسورد** (مخفی با `•`) پرسیده می‌شود.
- اگر روی هر کدام فقط **Enter** بزنی، یک مقدار **۷ کاراکتری** به‌صورت تصادفی ساخته می‌شود.
- در کارت نهایی، فقط مقادیر جنریت‌شده کنار آدرس پنل نمایش داده می‌شوند.
- با `RIFT_PANEL=0` می‌توانی فعال‌سازی خودکار را رد کنی، یا با `RIFT_PANEL_DOMAIN=panel.example.com` پنل را با HTTPS و گواهی Let's Encrypt بالا بیاوری.

### اینستالرهای آفلاین (`amd64` / `arm64`)

فایل‌های آفلاین شامل `rift` + `rprobe`، ساخت کامل یونیت‌های `systemd`، بالا آوردن کانفیگ‌های قبلی (`rift start-all`) و قابلیت بازگشت (`--rollback`) هستند:

```bash
# نصب تازه یا آپدیت (پیش‌فرض تک‌پردازه)
sudo bash rift-v1.0.0-installer-amd64.sh

# حفظ حالت per-unit (بدون فعال‌سازی خودکار riftd.service)
sudo bash rift-v1.0.0-installer-amd64.sh --per-unit

# بازگشت به نسخه قبلی
sudo bash rift-v1.0.0-installer-amd64.sh --rollback
```

ساخت دستی تمام فایل‌های ریلیز و اینستالرهای آفلاین امضاشده:

```bash
RIFT_SIGN_KEY=/path/to/rift-release-signing.pem sh build.sh
```

---

## ترنسپورت‌ها

| دسته | پروتکل‌ها / کریرها |
| :--- | :--- |
| **استاندارد و CDN** | `tcp`، `tls`، `ws`، `wss`، `h2`، `h2c`، `grpc`، `udp`، `udp-hop`، `icmp`، `gre`، `ipip`، `gre-tcp`، `ipip-tcp` |
| **ضد فیلترینگ پیشرفته** | `stealth`، `sudoku`، `xhttp` (`packet-up`/`stream-up`/`stream-one`، `xmux`، `x_padding`)، `vision` (XTLS REALITY واقعی X25519 + سایت کاور)، `chameleon` |
| **Shaped خام (روت لینوکس)** | `sit`، `6to4`، `xfrm-ipsec`، `etherip`، `l2tpv3` |
| **Shaped روی UDP** | `fou-gre`، `gue-ipip`، `vxlan`، `geneve`، `dnscrypt-udp`، `ntp-direct`، `openvpn-dco`، `srtp-direct` |
| **حالت‌های باندینگ** | `balanced`، `adaptive`، `active-backup`، `replicate` و جفت‌سازی جداگانه دانلود/آپلود |

---

## دستورات کاربردی

| دستور | توضیح |
| :--- | :--- |
| `rift` | باز کردن داشبورد CLI (Bento Split-Pane) |
| `rift kharej` / `rift iran` | ساخت تانل خارج یا ایران (ساخت/مصرف توکن `rift1:`) |
| `rift status` | نمایش خلاصه وضعیت همه تانل‌ها |
| `rift panel on [--http \| --https] [--domain NAME]` | فعال‌سازی پنل وب (پیش‌فرض: HTTP روی IP سرور و پورت رندوم) |
| `rift panel url \| reset \| 2fa \| 2fa-reset \| off` | نمایش آدرس، ریست پسورد، مدیریت 2FA یا خاموش کردن پنل |
| `rift daemon status \| enable \| disable \| restart` | مدیریت سرویس تک‌پردازه (`riftd.service`) |
| `rift update [--via-tunnel [NAME]]` | آپدیت با ترتیب مستقیم → میرور → تانل فعال |
| `rift rollback` | بازگشت به نسخه قبلی باینری (`rift.prev`) |

---

## امنیت و اصالت فایل‌ها

- تمام باینری‌ها، `install.sh` و اینستالرهای آفلاین با کلید عمومی **RSA-3072** تعبیه‌شده در `install.sh`، `cmd/rift/mgr/ops.go` و `cmd/rift/scepter_ops.go` راستی‌آزمایی می‌شوند.
- پوشه `/etc/rift` با دسترسی `0700` و فایل‌های کلید/توکن/پنل با دسترسی `0600` ذخیره می‌شوند و سرویس‌ها درون سندباکس `systemd` (`NoNewPrivileges` و حداقل قابلیت‌ها) اجرا می‌شوند.
- جزئیات کامل مدل تهدید و چک‌لیست امن‌سازی در [SECURITY.md](SECURITY.md) قرار دارد.

---

## مجوز و قدردانی

منتشرشده تحت مجوز [MIT](LICENSE). بخش‌های MPL-2.0 برگرفته از Project X (`XTLS/REALITY` و `XTLS/Xray-core`) در مسیر `internal/xtls/` و وابستگی `github.com/xtls/reality` در [NOTICE](NOTICE) و [internal/xtls/UPSTREAM.md](internal/xtls/UPSTREAM.md) مستند شده‌اند.

> برگرفته از پروژه متن‌باز [WatTunnel](https://github.com/JohnWatsoon/WatTunnel) (مجوز MIT)، بازطراحی و توسعه‌یافته توسط [KarizTun](https://github.com/kariztun).

---

## حمایت مالی (Donate)

اگر Rift برایتان مفید است، می‌توانید از توسعه‌ی آن حمایت کنید:

| ارز | شبکه | آدرس کیف پول |
| :--- | :--- | :--- |
| **USDT** | BEP20 | `0xfe6734aa8679e9b0baca3e0c4b366027eba1d6e3` |
| **TRX** | TRC20 | `TS2M1YmnyYVYRAwHm8cbJaqYVoqhUovjQZ` |
| **LTC** | Litecoin | `ltc1qta9cars9qspemf8xsswj4k0gkfas03z77knj39` |
| **BNB** | BEP20 | `0xfe6734aa8679e9b0baca3e0c4b366027eba1d6e3` |
