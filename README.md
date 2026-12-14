# mavlink-device-gcs-connector-service

برنامه ایستگاه است. Mission Planner (یا شبیه‌ساز) به TCP روی `listen` وصل می‌شود. Connector با mTLS به Router زنگ می‌زند و نشست Device را باز می‌کند.

پکیج `tunnel` را از `mavlink-device-router-service` و جداکننده فریم را از `mavlink-device-agent-service/mavframe` می‌گیرد. `go.mod` با `replace` به پوشه‌های هم‌جوار اشاره می‌کند.

فرمان:

```text
go run ./cmd/gcs-connector --config configs/connector.local.yaml
```

ویدیو (فرآیند جدا، WHEP → UDP `127.0.0.1:5600`):

```text
go run ./cmd/gcs-connector video --config configs/connector-video.yaml
go run ./cmd/gcs-connector video --check --config configs/connector-video.yaml
go run ./cmd/gcs-connector inspect --config configs/connector.local.yaml
```

جزئیات HUD: `packaging/MISSION-PLANNER-VIDEO.md`.

برای GCS روی سیستم دیگر در همان LAN، `listen` را `0.0.0.0:5760` بگذار و در Mission Planner به `TCP <IP-این-سیستم>:5760` وصل شو. این پورت بدون mTLS است؛ فقط در شبکه مورد اعتماد باز بماند.

تست:

```text
go test ./...
```
