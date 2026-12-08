# عملیات GCS Connector روی Windows

از دریافت zip تا سبز شدن تونل و اتصال Mission Planner. ساخت بسته در [`README.md`](README.md) است.

## الف) پیش‌نیاز

- Windows **amd64** کنار Mission Planner (ArduPilot)
- PowerShell با دسترسی Administrator
- فایل `mavlink-device-gcs-connector_<VERSION>_windows_amd64.zip`
- گواهی همان هویت GCS: `ca.pem`، `client.pem`، `client.key`
- مقدار `id` (UUID هویت GCS) و `device` (UUID Device) مطابق Management
- خروجی شبکه به `mavlink.router.oracium.ir:8086` (TCP)

گواهی از تیم امنیت / Management برای همان هویت GCS می‌آید. بستهٔ نرم‌افزار PEM ندارد. مرجع HTTP مدیریت (develop): `mavlink.oracium.ir`.

## ب) نصب نرم‌افزار

zip را روی ویندوز باز کن، سپس در PowerShell Administrator از ریشهٔ استخراج‌شده:

```powershell
.\install.ps1
```

نصب اول سرویس را با Startup=Automatic می‌سازد و **Start نمی‌کند** (مثل `enable` بدون `start` در Agent).

مسیرهای قفل‌شده:

| جزء | مسیر |
|---|---|
| باینری | `C:\Program Files\mavlink-device-gcs-connector\mavlink-device-gcs-connector.exe` |
| نمونه | `C:\Program Files\mavlink-device-gcs-connector\connector.yaml.example` |
| کانفیگ زنده | `C:\ProgramData\mavlink-device-gcs-connector\connector.yaml` |
| گواهی‌ها | `C:\ProgramData\mavlink-device-gcs-connector\certs\` |
| سرویس | `mavlink-device-gcs-connector` |

اگر `connector.yaml` از قبل باشد دست نمی‌خورد.

## ج) هویت و کانفیگ

```powershell
# کپی گواهی‌ها
Copy-Item ca.pem,client.pem,client.key C:\ProgramData\mavlink-device-gcs-connector\certs\
```

ویرایش `C:\ProgramData\mavlink-device-gcs-connector\connector.yaml`:

- `id` و `device` را با UUID واقعی Management عوض کن (جای‌نگهدار `gcs-a` / `device-a` فقط مثال است)
- develop مگر محیط دیگری اعلام شود:
  - `router: mavlink.router.oracium.ir:8086`
  - `server_name: mavlink.router.oracium.ir`
- برای Mission Planner روی همان ماشین: `listen: 127.0.0.1:5760`
- فقط روی LAN مورد اعتماد: `listen: 0.0.0.0:5760`

## د) اجرا و Mission Planner

```powershell
Start-Service mavlink-device-gcs-connector
Get-Service mavlink-device-gcs-connector
```

در Mission Planner: اتصال TCP به `127.0.0.1:5760`.

موفقیت:

- سرویس Status = Running
- در Event Log / خروجی سرویس، خطوط دوره‌ای status connector دیده شود
- ترافیک به Router روی `8086` برقرار باشد؛ خطای TLS تکراری نباشد

سرویس را دستی `Start` کن؛ Automatic از نصب کافی است و بدون cert در boot fail می‌شود.

## هـ) آپدیت نرم‌افزار

zip جدید را باز کن و دوباره:

```powershell
.\install.ps1
```

باینری عوض می‌شود؛ `connector.yaml` و certها دست نمی‌خورند. سرویس خودکار restart نمی‌شود. بعد از بررسی yaml:

```powershell
Restart-Service mavlink-device-gcs-connector
```

## و) حذف

```powershell
.\uninstall.ps1
```

سرویس Stop و حذف می‌شود؛ باینری زیر Program Files برداشته می‌شود. به‌صورت پیش‌فرض `connector.yaml` و `certs` زیر ProgramData **پاک نمی‌شوند**.

برای پاک کردن کامل دادهٔ محلی:

```powershell
.\uninstall.ps1 -Purge
```

## ز) ویدیو HUD (Phase 3) — جدا از تونل MAVLink

ویدیو **فرآیند جدا** است (`gcs-connector video`). کانفیگ جدا:

`C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml`

نمونه در zip: `connector-video.yaml.example`. جزئیات Mission Planner و pipeline: [`MISSION-PLANNER-VIDEO.md`](MISSION-PLANNER-VIDEO.md).

```powershell
& "C:\Program Files\mavlink-device-gcs-connector\mavlink-device-gcs-connector.exe" video --check --config C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml
& "C:\Program Files\mavlink-device-gcs-connector\mavlink-device-gcs-connector.exe" video --config C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml
```

سرویس Windows فعلی فقط مسیر MAVLink را اجرا می‌کند؛ ویدیو را دستی (یا سرویس جدا در فاز packaging) اجرا کن.

## ح) چک‌لیست عیب‌یابی

- `id` / `device` با Management و گواهی کلاینت جور نیست
- مسیر cert در yaml با فایل‌های واقعی یکی نیست
- DNS یا `server_name` با SAN گواهی سرور Router یکی نیست
- پورت `8086` بسته است
- ساعت سیستم ویندوز خیلی منحرف است (TLS)
- `listen` روی `127.0.0.1` است ولی Mission Planner روی ماشین دیگری است → `0.0.0.0:5760` فقط روی LAN مورد اعتماد
- سرویس Automatic است ولی cert خالی → fail در boot؛ بعد از گذاشتن cert باید `Start` / `Restart`
