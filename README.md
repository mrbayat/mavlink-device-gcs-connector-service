# mavlink-device-gcs-connector-service

برنامه ایستگاه است. Mission Planner به TCP محلی وصل می‌شود. Connector با mTLS به Router زنگ می‌زند و نشست Device را باز می‌کند.

پکیج `tunnel` را از `mavlink-device-router-service` و جداکننده فریم را از `mavlink-device-agent-service/mavframe` می‌گیرد. `go.mod` با `replace` به پوشه‌های هم‌جوار اشاره می‌کند.

فرمان:

```text
go run ./cmd/gcs-connector --config configs/connector.example.yaml
```

تست:

```text
go test ./...
```
