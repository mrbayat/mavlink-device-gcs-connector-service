# بسته‌بندی GCS Connector برای Windows

نصب روی ویندوز کنار Mission Planner: [`OPS.md`](OPS.md).

باینری `windows/amd64` و zip نسخه‌دار را روی Mac یا Linux میزبان بساز. ماژول‌های هم‌جوار Agent و Router (`../mavlink-device-agent-service` و `../mavlink-device-router-service`) باید در همین درخت ریپو باشند.

از ریشهٔ سرویس:

```text
./packaging/build-binary-windows.sh
make binary-windows
```

```text
./packaging/build-zip.sh
make zip-windows
```

خروجی:

- `dist/mavlink-device-gcs-connector.exe`
- `dist/mavlink-device-gcs-connector_<VERSION>_windows_amd64.zip`

محتویات zip (ریشهٔ آرشیو): `mavlink-device-gcs-connector.exe`، `connector.yaml.example`، `connector-video.yaml.example`، `MISSION-PLANNER-VIDEO.md`، `install.ps1`، `uninstall.ps1`، `OPS.md`.

`dist/` commit نمی‌شود. نسخه از فایل ریشهٔ `VERSION` خوانده می‌شود. PEM واقعی داخل بسته نیست.

| جزء | در ریپو | روی دستگاه |
|---|---|---|
| باینری | `dist/mavlink-device-gcs-connector.exe` | `C:\Program Files\mavlink-device-gcs-connector\mavlink-device-gcs-connector.exe` |
| نمونه | `packaging/connector.yaml.example` | کنار باینری + کپی اولیه به ProgramData |
| کانفیگ زنده | ساخته نمی‌شود | `C:\ProgramData\mavlink-device-gcs-connector\connector.yaml` |
| گواهی‌ها | ساخته نمی‌شوند | `C:\ProgramData\mavlink-device-gcs-connector\certs\` |
| سرویس | `install.ps1` | `mavlink-device-gcs-connector` (Automatic؛ Start در نصب اول نیست) |
