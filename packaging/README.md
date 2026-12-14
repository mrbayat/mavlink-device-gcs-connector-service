# بسته‌بندی GCS Connector برای Windows

نصب روی ویندوز کنار Mission Planner: [`OPS.md`](OPS.md).

بسته را روی Mac یا Linux بساز. ماژول‌های هم‌جوار Agent و Router (`../mavlink-device-agent-service` و `../mavlink-device-router-service`) باید در همین درخت ریپو باشند.

```text
make test-installer   # بررسی ایستای installer (ASCII، نام تابع/پارامتر/متغیر)
make dist-windows     # dist/mavlink-device-gcs-connector-<VERSION>.zip
```

خروجی `make dist-windows`:

```text
dist/mavlink-device-gcs-connector-<VERSION>.zip
  mavlink-device-gcs-connector.exe     (MAVLink و ویدیو: یک برنامه)
  installer/install.ps1
  installer/VERSION
  MISSION-PLANNER-VIDEO.md
```

نسخه از فایل ریشهٔ `VERSION` خوانده می‌شود. `dist/` commit نمی‌شود. PEM واقعی داخل بسته نیست.

installer فقط روی Windows اجرا می‌شود؛ `make test-installer` اشتباه‌های نام‌گذاری را روی هر سیستمی می‌گیرد، ولی رفتار واقعی باید روی Windows تست شود. بررسی نحو روی Windows:

```powershell
$e = $null
[void][System.Management.Automation.Language.Parser]::ParseFile("$PWD\installer\install.ps1", [ref]$null, [ref]$e)
$e
```
