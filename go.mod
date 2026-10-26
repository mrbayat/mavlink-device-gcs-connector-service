module mavlink-device-gcs-connector-service

go 1.22

require (
	gopkg.in/yaml.v3 v3.0.1
	mavlink-device-agent-service v0.0.0
	mavlink-device-router-service v0.0.0
)

replace mavlink-device-agent-service => ../mavlink-device-agent-service

replace mavlink-device-router-service => ../mavlink-device-router-service
