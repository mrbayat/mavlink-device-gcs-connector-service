# عملیات GCS Connector روی Windows

یک بستهٔ نرم‌افزار و یک installer برای MAVLink و ویدیو. ساخت بسته: [`README.md`](README.md).

## الف) پیش‌نیاز

- Windows **amd64** کنار Mission Planner (ArduPilot)
- PowerShell با **Run as administrator**
- پوشهٔ Connection Package بخش `gcs_controller`: `connector.yaml`، `ca.pem`، `client.pem`، `client.key`، فایل نرم‌افزار `mavlink-device-gcs-connector-<VERSION>.zip` و `checksum.sha256` (و اختیاری `connector-video.yaml`)
- خروجی شبکه به Router (TCP `8086`) و برای ویدیو TCP `8443`، TCP `8889` و UDP `8189`

## ب) نصب

zip نرم‌افزار را باز کن و installer داخل آن را با پوشهٔ بسته اجرا کن:

```powershell
Expand-Archive .\mavlink-device-gcs-connector-<VERSION>.zip -DestinationPath .\software
powershell -ExecutionPolicy Bypass -File .\software\installer\install.ps1 -PackageDir $PWD
```

منو:

1. Install MAVLink + video
2. Install MAVLink only
3. Install video only
4. Status / 5 Logs / 6 Restart / 7 Stop
8. Remove everything
9. Exit

از بستهٔ Management کافی است در پوشهٔ `gcs_controller` روی `install.cmd` دو بار کلیک کنی؛ خودش دسترسی Administrator می‌گیرد و همین installer را از داخل zip اجرا می‌کند.

بعد از نصب، منو بدون پوشهٔ بسته هم در دسترس است: **Start menu > MAVLink GCS Connector** (وضعیت، لاگ، restart، stop، حذف).

نصب ویدیو به `connector-video.yaml` داخل بسته نیاز دارد (Management آن را می‌سازد). بسته‌ای که آن را ندارد فقط «MAVLink only» نصب می‌شود.

غیرتعاملی:

```powershell
... install.ps1 -PackageDir DIR -Install all|mavlink|video -Yes
... install.ps1 -Status
... install.ps1 -Check -PackageDir DIR
... install.ps1 -Remove -Yes
```

کد خروج: `0` موفق یا انصراف، `1` خطا، `2` نصب انجام شد ولی ویدیو تأیید نشد.

اگر نصب قبلی باشد (سرویس، پوشه‌ها، میانبر قدیمی `MAVLink Video`)، installer جدول وضعیت با `id` و نسخهٔ نصب‌شده و بستهٔ جدید را نشان می‌دهد و فقط با تایپ `YES` (یا `-Yes`) همه را پاک و نصب جدید را انجام می‌دهد. همهٔ بررسی‌ها (checksum، `connector.yaml`، تطابق کلید و گواهی، تاریخ اعتبار، `CN == id`) **قبل از** حذف نصب قبلی انجام می‌شود.

## ج) مسیرها

| جزء | مسیر |
|---|---|
| برنامه (MAVLink و ویدیو یک exe) | `C:\Program Files\mavlink-device-gcs-connector\mavlink-device-gcs-connector.exe` |
| نسخه | `C:\Program Files\mavlink-device-gcs-connector\VERSION` |
| کانفیگ | `C:\ProgramData\mavlink-device-gcs-connector\connector.yaml` و `connector-video.yaml` |
| گواهی‌ها | مسیرهای داخل `connector.yaml` (زیر `ProgramData\mavlink-device-gcs-connector\<identifier>\certs\`)؛ فقط Administrators و SYSTEM |
| لاگ | `C:\ProgramData\mavlink-device-gcs-connector\logs\connector.log` و `video.log` (چرخش در ۵ مگابایت) |
| سرویس‌ها | `mavlink-device-gcs-connector` و `mavlink-device-gcs-connector-video` (Automatic، LocalSystem، restart خودکار بعد از خطا) |

## د) Mission Planner

- MAVLink: اتصال TCP به `127.0.0.1:5760` (مقدار `listen` در `connector.yaml`).
- ویدیو: یک بار pipeline را در HUD تنظیم کن: [`MISSION-PLANNER-VIDEO.md`](MISSION-PLANNER-VIDEO.md).

موفقیت: گزینهٔ **4** منو هر دو سرویس را `Running` نشان بدهد و آخرین خط لاگ `event=status` باشد (`service=connector …` و برای ویدیو `state=streaming`).

## هـ) آپدیت و حذف

آپدیت همان نصب است: بستهٔ جدید را اجرا کن، `YES` بزن. حذف: گزینهٔ **8** (برنامه، سرویس‌ها، کانفیگ، گواهی‌ها و لاگ‌ها پاک می‌شوند).

## و) چک‌لیست عیب‌یابی

- `id` / `device` با Management و گواهی کلاینت جور نیست (installer قبل از نصب `FAIL cn` یا `FAIL keypair` می‌دهد)
- DNS یا `server_name` با SAN گواهی سرور Router یکی نیست
- پورت `8086` بسته است
- ساعت سیستم ویندوز خیلی منحرف است (TLS)
- `listen` روی `127.0.0.1` است ولی Mission Planner روی ماشین دیگری است → `0.0.0.0:5760` فقط روی LAN مورد اعتماد
- «marked for deletion» هنگام حذف سرویس: کنسول Services، Task Manager و Event Viewer را ببند و دوباره اجرا کن
- ویدیو `VIDEO NOT VERIFIED`: اینترنت، و اینکه Connection در Management منتشر (Publish) شده باشد
