# Mission Planner HUD video (Phase 3 + staging)

The GCS Connector video process watches the Video Service over **WHEP**, rewrites the RTP payload type to **96**, and **sends** packets to `127.0.0.1:5600`. Mission Planner’s GStreamer HUD source **listens** on that address.

## Staging install (Windows with working MAVLink connector)

```powershell
# From the staging zip (Admin PowerShell):
.\install-video.ps1 -Check
.\install-video.ps1
```

This copies a **separate** exe under `...\mavlink-device-gcs-connector\video\`, writes `connector-video.yaml` from `connector.yaml` (`device` → `path: dm/<device>/cam0`, `https://` WHEP + token), runs `video --check` as **elevated Administrator**, and creates:

| Artifact | Location |
|---|---|
| Video exe | `C:\Program Files\mavlink-device-gcs-connector\video\mavlink-device-gcs-connector-video.exe` |
| Config | `C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml` |
| Launcher | `...\video\start-video.cmd` (requires elevation; appends to `video.log`, rotates at 5 MiB) |
| Shortcut | Desktop `MAVLink Video.lnk` → `start-video.cmd` with **Run as administrator** |

**UAC is expected.** The Desktop shortcut is marked Run as administrator. Accept the UAC prompt when starting video. The MAVLink `packaging/scripts/install.ps1` creates the ProgramData `certs` directory while elevated (`#Requires -RunAsAdministrator`) and does **not** set an explicit ACL; a non-elevated user gets `Access is denied` on the cert files. This pack does **not** loosen those ACLs. The installer’s CHECK only passes under the same elevated identity the shortcut uses after UAC.

If video exits with an error, `start-video.cmd` prints the exit code, the last 20 lines of `video.log`, and pauses (the window will not close silently).

**No Windows service in this pack** (Phase 10).

### connector.yaml lookup

1. `C:\ProgramData\mavlink-device-gcs-connector\connector.yaml` if present.
2. Else `C:\ProgramData\mavlink-device-gcs-connector\<digits>\connector.yaml` (instance subfolder). If several exist, the lexicographically first path is used.

Certificate paths inside that YAML are copied as-is (often `...\1000\certs\...`). They are written into `connector-video.yaml` with **YAML single quotes** so Windows backslashes are not treated as escapes.

Default `output.reorder_window` is **300ms**. This adds **no delay** unless a packet is lost: the buffer only holds gaps while NACK repair runs. With 100ms on the internet path, retransmits arrived after the deadline (`recovered=0`); 300ms kept the picture clean.

Removal: `.\install-video.ps1 -Uninstall` (MAVLink service untouched).

## Status counters (loss recovery)

| Field | Meaning |
|---|---|
| `seq_gaps` | Holes seen on the WHEP **input** (before recovery) |
| `recovered` | Holes filled inside `output.reorder_window` (NACK repair) |
| `lost` | Holes given up — what Mission Planner actually misses |
| `late_dropped` | Retransmits that arrived after the window |

On a lossy link, raise `output.reorder_window` toward **500ms** (max) if `lost` stays high while `nacks_sent` is non-zero. Default is **300ms**.

Run video as a **separate process** from the MAVLink connector:

```text
C:\Program Files\mavlink-device-gcs-connector\video\start-video.cmd
# or:
gcs-connector-video.exe video --config C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml
```

On macOS/Linux (dev):

```text
go run ./cmd/gcs-connector video --config configs/connector-video.yaml
```

Preflight:

```text
gcs-connector video --check --config …
```

## Mission Planner steps

1. Start `gcs-connector video` (and confirm status logs show `state=streaming`).
2. In Mission Planner: HUD → right-click → **Video** → **Set GStreamer Source**.
3. Paste this pipeline exactly (ARCHITECTURE §7):

```text
udpsrc address=127.0.0.1 port=5600 caps="application/x-rtp,media=video,clock-rate=90000,encoding-name=H264,payload=96" ! rtph264depay ! h264parse ! avdec_h264 ! queue max-size-buffers=1 leaky=2 ! videoconvert ! video/x-raw,format=BGRA ! appsink name=outsink sync=false max-buffers=1 drop=true
```

4. Confirm the picture in the HUD.

## Verify without Mission Planner

From `tools/video/` (or with an absolute path to `stream.sdp`):

```bash
ffplay -protocol_whitelist file,udp,rtp -fflags nobuffer -flags low_delay stream.sdp
```

GStreamer equivalent:

```bash
gst-launch-1.0 -v udpsrc address=127.0.0.1 port=5600 caps="application/x-rtp,media=video,clock-rate=90000,encoding-name=H264,payload=96" ! rtph264depay ! h264parse ! avdec_h264 ! autovideosink sync=false
```

## Firewall

- The connector **sends** to localhost:5600. No inbound firewall rule is required for 5600.
- Outbound to the Video Service is required: **TCP 8889** (WHEP HTTP) and **UDP 8189** (WebRTC ICE).

## Auth (Phase 6b)

Default `auth.mode` is **token**. The process uses the same client certificate as the MAVLink connector, fetches a short-lived read token from `https://…:8443/v1/token`, and sends `Authorization: Bearer <token>` on every WHEP POST. Tokens are never logged.

`auth.mode: none` is DEV ONLY (open Phase 1 stack) and logs `auth disabled — DEV ONLY`.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| Grey / frozen frames | Waiting for next IDR (GOP ≈ 1 s on the Pi). PLI from the connector does **not** reach the Pi (SRT ingest). Loss on the **Pi → Video Service** leg is handled by SRT, not here. Loss on **Video Service → Connector** that is repaired by NACK inside `output.reorder_window` (default 300 ms) is recovered (`recovered` in the status line). Losses that outlive the window still show until the next IDR (`lost`). |
| No picture in MP | GStreamer not installed/bundled with MP; wrong pipeline; video process not streaming; MP listening on a different port. |
| ffplay works, MP does not | MP GStreamer plugins / pipeline string; try restarting only the video process (MP can keep listening). |
| Windows Firewall prompts | Allow outbound to the Video Service host for the connector binary. |
| `video --check` fails WHEP | MediaMTX not up, wrong `whep_base_url`, or LAN routing. |
| `event=token_denied` | Certificate not in the published policy, wrong `path` (DM Link id), or no active Connection grant for this GCS. |
| `event=token_unavailable` | video-control has no policy loaded yet (publish a snapshot / wait for Kafka). |
| `event=session_end reason=unauthorized` | WHEP returned 401/403, or token fetch was denied; reconnect backoff then retry with a fresh token. |
| ffplay: `missed` / `bad cseq` / `dropping old` after a reconnect | Fixed: one output SSRC, continuous sequence, timestamps that do not go backwards. |
| Status `seq_gaps` vs `lost` | `seq_gaps` = gaps seen on the WHEP input. `lost` = packets the reorder buffer gave up on (what Mission Planner actually misses). `recovered` = late/NACK packets that filled a gap in time. |
| Diagnostic packet drops | Env `MAVLINK_VIDEO_DEBUG_DROP_PERCENT` (1–50) only — not a YAML key. Drops inbound RTP before NACK generation; also disables SRTP replay protection for that process (`SRTP replay protection disabled — DEBUG ONLY`). Never ship enabled. |
| PowerShell parse error on install-video.ps1 | File must be pure ASCII; rebuild the staging zip from `make dist-video-gcs`. |

Live Windows config convention: `C:\ProgramData\mavlink-device-gcs-connector\connector-video.yaml` (same ProgramData tree as the MAVLink connector).
