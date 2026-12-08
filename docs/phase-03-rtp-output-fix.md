# فاز ۳ — اصلاح بسته‌های سرگردان RTP روی `127.0.0.1:5600`

شاخه: `feature/video-phase-03`  
ریپو: `mavlink-device-gcs-connector-service`  
تاریخ بررسی زنده: ۸ دسامبر ۲۰۲۶  
وضعیت گیت: تغییرات کامیت نشده‌اند و push نشده‌اند.

این سند فقط خروجی ویدیو را پوشش می‌دهد. `internal/connector` و مسیر MAVLink دست نخورده است.

## علامت

ffplay روی `tools/video/stream.sdp` (UDP `127.0.0.1:5600`، payload type 96) این‌ها را چاپ می‌کرد:

```text
RTP: missed 10389 packets
RTP: PT=60: bad cseq c384 expected=9aef
RTP: dropping old packet received too late
```

`PT=60` هگز payload type 96 است. `0xC384 - 0x9AEF = 10389`. یک اجرای قبلی پرش `23111` داشت. یعنی بسته‌هایی از یک فضای sequence دیگر به همان سوکت UDP می‌رسیدند. MediaMTX هنوز `readers=1` نشان می‌داد، پس در ظاهر reconnect دیده نمی‌شد.

## تشخیص (قبل از اصلاح)

لاگ موقت روی یک پروسهٔ connector، مسیر زندهٔ `http://127.0.0.1:8889/dm/pi01/cam0`، اضافه شد و بعد از جمع‌آوری شواهد حذف شد.

### SDP جواب MediaMTX

یک m-line، یک SSRC، بدون RTX و بدون FEC:

```text
m=video 9 UDP/TLS/RTP/SAVPF 96
a=rtpmap:96 H264/90000
a=fmtp:96 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f
a=rtcp-fb:96 nack
a=rtcp-fb:96 nack pli
a=rtcp-fb:96 transport-cc
a=ssrc:2519112577 cname:mediamtx
```

در جواب `apt=`، `rtx/90000`، FEC، و m-line دوم نبود. extmapها: transport-cc، mid، rtp-stream-id، repaired-rtp-stream-id.

### OnTrack

در هر نشست WHEP دقیقاً یک بار، و فقط H.264:

```text
event=on_track_debug n=1 ssrc=2519112577 rid= pt=96 mime=video/H264
  fmtp=level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f
  has_rtx=false rtx_ssrc=0
event=rtp_anomaly n=1 reason=first ssrc=2519112577 pt=96 seq=5065 ts=4064104714
  size=1188 marker=false rtx=false rtx_reads=0 on_tracks=1
  head=3c819a1e02ffc4de
```

`head` یک FU-A معتبر H.264 است. داخل همان نشست هیچ SSRC خارجی، هیچ پرش sequence بیشتر از ۱۰۰، و `seq_gaps=0` بود. `rtx_reads=0`.

### چه چیزی فضا را عوض کرد

ناشر SRT روی Pi با `EOF` قطع شد. MediaMTX نشست WebRTC را با `closed: terminated` بست. connector این را دید:

```text
event=session_end reason=track ended reconnect=1 backoff=1.069646265s
```

نشست بعدی SSRC و sequence تازه داشت و کد قبلی هر دو را عیناً روی همان UDP نوشت:

```text
event=on_track_debug n=1 ssrc=1960209759 ... has_rtx=false rtx_ssrc=0
event=rtp_anomaly n=1 reason=first ssrc=1960209759 pt=96 seq=57002 ts=3166643297
```

پرش `5065 → 57002` برابر ۵۱۹۳۷ است. ffplay یک state RTP نگه می‌دارد:

- اگر sequence نشست جدید جلوتر باشد: `missed N` و `bad cseq`، بعد مدت‌ها `dropping old`. پرش ۱۰۳۸۹ و ۲۳۱۱۱ از همین نوع است؛ اندازهٔ پرش به base تصادفی نشست جدید بستگی دارد.
- اگر sequence نشست جدید عقب‌تر باشد: فقط `dropping old packet received too late` تا sequence برسد. این حالت با ffmpeg `-f null` بازتولید شد: حدود ۷۰ ثانیه decode سالم، سپس فریم روی ۱۳۵۷ ماند و فقط `dropping old` آمد، در حالی که connector هنوز `seq_gaps=0` داشت و هیچ anomaly داخل نشست ندیده بود. در پایان همان اجرا ساعت مدیا به `07:37:32` پرید و `Error during demuxing: Operation timed out` آمد.

### فرض RTX

رد شد، برای این استک زنده. RTX مذاکره نشده بود، `OnTrack` دوم نیامد، و هیچ بستهٔ خوانده‌شده attribute مربوط به RTX نداشت.

pion v4.2.26 اگر RTX مذاکره شود، قبل از برگشت `ReadRTP` آن را به شکل اصلی برمی‌گرداند: OSN را در sequence هدر می‌گذارد، SSRC و payload type را به ترک اصلی برمی‌گرداند، دو بایت OSN را از payload برمی‌دارد، و `AttributeRtxSsrc` / `AttributeRtxSequenceNumber` / `AttributeRtxPayloadType` را ست می‌کند. padding کوتاه‌تر از ۲ بایت بعد از هدر دور ریخته می‌شود. این مسیر در جواب زنده فعال نبود. در اصلاح، بسته‌های برچسب‌خورده با این attributeها هم دور ریخته می‌شوند تا یک retransmission فضای sequence دوم باز نکند. گم‌شدن واقعی به شکل فاصله در sequence اصلی می‌ماند.

## انحراف تاییدشده از D3

D3 فاز ۳ می‌گفت sequence، timestamp و SSRC ورودی عوض نشود و فقط payload type بازنویسی شود. این رفتار برای یک نشست درست است و برای عمر پروسه غلط است: Mission Planner و ffplay reconnect را یک پرش بزرگ می‌بینند.

خروجی UDP حالا یک استریم RTP برای تمام عمر پروسه است:

| فیلد | رفتار |
|---|---|
| SSRC | یک بار با `crypto/rand` انتخاب می‌شود. اگر ۰ بیاید، ۱ می‌شود. در reconnect عوض نمی‌شود. |
| sequence | نشست اول از ۱ شروع می‌شود. نشست‌های بعدی از `last+1`. داخل یک نشست فاصلهٔ ورودی حفظ می‌شود: ورودی ۱۰، ۱۱، ۱۴ می‌شود خروجی ۱، ۲، ۵. |
| timestamp | نشست اول از ۳۰۰۰ (یک فریم ۳۰fps در کلاک ۹۰kHz). نشست بعدی از `last+3000`. هرگز به عقب برنمی‌گردد. حساب `uint16` / `uint32` با wrap. |
| marker و payload | بدون تغییر. |
| payload type | مقدار کانفیگ، پیش‌فرض ۹۶. extensionها روی خروجی نیستند؛ هدر RTP تازه ساخته می‌شود. |
| seq و ts صفر با هم | دیگر پیش نمی‌آید. تست یکپارچگی قدیمی هدر با seq=0 و ts=0 را خالی حساب می‌کرد. |

## قرارداد فیلتر

`streamOutput.accept` فقط مدیای اصلی H.264 را عبور می‌دهد. این‌ها دور ریخته می‌شوند و به UDP نمی‌رسند:

- بستهٔ `nil`
- بسته با attribute RTX پion (حتی بعد از restore)
- payload خالی (padding / probing)
- SSRC غیر از SSRC اولین بستهٔ ویدیوی همین نشست. فقط این مورد شمارندهٔ `dropped_foreign` را زیاد می‌کند.
- payload type غیر از PT اولین بستهٔ همین نشست
- sequence تکراری یا عقب‌گرد نسبت به آخرین sequence پذیرفته‌شدهٔ همین نشست (`delta == 0` یا `delta >= 0x8000`). retransmission ناشی از NACK و بستهٔ جابه‌جا هر دو عقب‌تر از آخرین sequence می‌رسند، پس recovery روی این خروجی مؤثر نیست. بافر reorder با حد مشخص follow-up است و بعد از اولین تست روی اینترنت واقعی تصمیم گرفته می‌شود.

`beginSession` در شروع هر WHEP فقط state ورودی را پاک می‌کند (`haveIn`، SSRC اصلی، PT اصلی). SSRC خروجی و آخرین sequence/timestamp خروجی می‌مانند.

`seq_gaps` در status هنوز روی sequence ورودی بسته‌های پذیرفته‌شده حساب می‌شود، نه sequence خروجی. گپ واقعی داخل نشست در هر دو دیده می‌شود چون offset ثابت است.

اگر ترک دوم یا ترک غیر H.264 بیاید، `OnTrack` آن را forward نمی‌کند. `discardTrack` آن را می‌خواند و دور می‌ریزد تا بافر pion پر نشود و نشست fail نشود. فقط اولین ترک `video/H264` forward می‌شود.

Offer فقط H.264 با PT 96 است. `video/rtx` در offer نیست: MediaMTX آن را مذاکره نمی‌کند و فیلتر بالا در هر صورت آن را دور می‌ریزد.

## بک‌آف

قبلاً سقف ۱۵ ثانیه روی پایه اعمال می‌شد و بعد jitter برابر ±۲۰٪ می‌آمد. `15s × 1.2 = 18s`. روی دستگاه مقادیر ۱۶ تا ۱۷٫۸ ثانیه دیده شده بود.

`backoffDelay` حالا نتیجهٔ بعد از jitter را هم به `backoffMax` (۱۵ ثانیه) محدود می‌کند. شروع همچنان ۱ ثانیه است و بعد از ۳۰ ثانیه مدیای پایدار، attempt ریست می‌شود. این تغییر فقط در `internal/video/backoff.go` است. بک‌آف MAVLink در `internal/connector` جداست و سقف خودش را دارد.

## خط status

هر بازه این فیلدها را هم دارد:

- `nacks_sent`: دلتای `InboundRTPStreamStats.NACKCount` از `PeerConnection.GetStats`. در pion این شمارنده وقتی زیاد می‌شود که گیرنده Transport-wide NACK بفرستد. اگر stats نباشد، ۰ است.
- `ice_pair`: جفت انتخاب‌شده به شکل `local=TYPE/IP:PORT remote=TYPE/IP:PORT`. اول `TransportStats.SelectedCandidatePairID`، وگرنه اولین جفت nominated با state برابر succeeded. نوع کاندید مقدار `ICECandidateType` است (`host` / `srflx` / `prflx` / `relay`).
- `dropped_foreign`: دلتای بسته‌های SSRC خارجی در همان بازه. لاگ per-packet موقت حذف شده؛ این شمارندهٔ روی خط status جای آن است.

نمونهٔ بعد از اصلاح:

```text
event=status state=streaming packets_per_s=181.3 bytes_per_s=206448 seq_gaps=0
  send_errors=0 nacks_sent=0 dropped_foreign=0 reconnects=0 ice=connected
  ice_pair=local=host/192.168.1.179:60176 remote=host/192.168.1.179:8189
  since_last_packet=28ms
```

## فایل‌ها

### جدید

- `internal/video/output.go` — `streamOutput`: SSRC ثابت پروسه، remap sequence/timestamp، فیلتر RTX و SSRC/PT خارجی.
- `internal/video/output_test.go` — دو تست واحد همین قرارداد.
- `internal/video/stats.go` — `peerMediaStats`: جمع NACK و رشتهٔ جفت ICE.

### تغییر یافته

- `internal/video/session.go`
  - `newSession` یک `*streamOutput` می‌گیرد که Supervisor برای عمر پروسه ساخته.
  - `Run` اول `beginSession` را صدا می‌زند.
  - `PeerConnection` داخل `atomic.Pointer` است تا status همزمان با shutdown stats بخواند.
  - `OnTrack` فقط اولین `video/H264` را forward می‌کند. بقیه `discardTrack`.
  - لاگ `event=track` فیلد `ssrc` دارد.
  - `forwardTrack` از `ReadRTP` هم header و هم `interceptor.Attributes` را می‌گیرد.
  - `handleRTP` از `out.accept` استفاده می‌کند. بستهٔ ردشده نوشته نمی‌شود و `send_errors` نمی‌گیرد. `gaps.Observe` فقط برای بستهٔ پذیرفته‌شده و روی sequence ورودی است.
  - `IntervalExtras` دلتای NACK و رشتهٔ ICE را برمی‌گرداند.
  - `newRecvPeerConnection` فقط H.264 را ثبت می‌کند، بعد `RegisterDefaultInterceptors`.
- `internal/video/supervisor.go`
  - یک `streamOutput` برای عمر Supervisor.
  - همان شیء به هر `newSession` داده می‌شود.
  - `emitStatus` فیلدهای `nacks_sent`، `dropped_foreign`، `ice_pair` را چاپ می‌کند.
- `internal/video/backoff.go` — سقف بعد از jitter.
- `internal/video/backoff_test.go` — دو assertion جدید روی سقف.
- `internal/video/integration_test.go` — سرور جعلی در هر نسل SSRC/seq/ts متفاوت می‌فرستد. `TestIntegrationDropsRTX` و `rtxInjector` حذف شده‌اند. ادعاهای `nacks_sent` / `ice_pair` / `dropped_foreign` به `TestIntegrationWHEPForwardAndReconnect` منتقل شده‌اند.
- `internal/video/rtp.go` و `rtp_test.go` حذف شده‌اند. `RewritePayloadType` و `MarshalWithPT` فراخوانی نداشتند.
- `configs/connector-video.yaml` — `whep_base_url` حالا `http://video-service.invalid:8889` است.
- `packaging/MISSION-PLANNER-VIDEO.md` — یک ردیف troubleshooting برای drop شدن retransmission و reorder.

### دست نخورده

- `internal/connector` و هر مسیر MAVLink
- `internal/video/seq.go`، `config.go`، `log.go`
- `tools/video/stream.sdp`
- ریپو `mavlink-arch`

لاگ‌های موقت تشخیص (`on_track_debug`، `sdp_answer`، `rtp_anomaly`، `read_error`) در درخت Go نمانده‌اند.

## تست‌های خودکار

`go build ./...`، `go vet ./...`، و `go test ./... -count=1 -timeout 300s` سبز بودند. پکیج‌های `acceptance`، `cmd/gcs-connector`، `internal/connector`، `internal/probe`، و `internal/video` (۵٫۶۷۵ ثانیه) پاس شدند.

### `TestOutputPreservesGapsAndDropsForeign`

ورودی یک نشست، SSRC `0x1111`، PT 102، payload چهار بایتی، marker روشن:

| ورودی seq / ts | خروجی seq / ts |
|---|---|
| 10 / 90000 | 1 / 3000 |
| 11 / 93000 | 2 / 6000 |
| 14 / 102000 | 5 / 15000 |

فاصلهٔ دو sequence بین ۱۱ و ۱۴ در خروجی هم دو تا است (۲ سپس ۵). هر سه بسته یک SSRC دارند و آن SSRC همان `streamOutput.SSRC()` است. PT خروجی ۹۶ است، marker می‌ماند، payload همان چهار بایت است.

بعد از این‌ها هیچ‌کدام forward نمی‌شوند:

- SSRC `0x2222` (شمارندهٔ foreign می‌شود ۱)
- همان SSRC اصلی با attributeهای RTX (`AttributeRtxSsrc`، `AttributeRtxSequenceNumber`، `AttributeRtxPayloadType`) و payload `DE AD`
- payload خالی
- PT 103 به‌جای ۱۰۲

بستهٔ بعدی اصلی با seq 15 خروجی seq 6 می‌دهد. یعنی بسته‌های ردشده sequence خروجی را جلو نمی‌برند و گپ ورودی هم ساخته نمی‌شود.

### `TestOutputContinuousAcrossSessions`

نشست اول: SSRC `0xAAAA`، seq 1000 و 1001، ts 500000 و 503000.  
`beginSession`.  
نشست دوم: SSRC `0xBBBB`، seq 40000، ts 100 (عقب‌تر از نشست اول).

ادعاها:

- SSRC خروجی عوض نمی‌شود.
- sequence خروجی دقیقاً `last+1` است، نه ۴۰۰۰۰.
- timestamp خروجی از timestamp قبلی بزرگ‌تر است (`int32(delta) > 0`).
- بستهٔ بعدی ورودی seq 40002 (یک شماره جا افتاده) خروجی را `+2` می‌برد.

### `TestBackoffCap`

موارد قبلی سر جایشان هستند: attempt 0 پایهٔ ۱ ثانیه است، attempt 10 پایه را به ۱۵ ثانیه می‌رساند، jitter صفر روی attempt 0 برابر ۰٫۸ ثانیه است.

اضافه شده:

- `backoffDelay(10, 1) == 15s` (jitter حداکثر روی سقف)
- `backoffDelay(4, 1) == 15s` (پایهٔ ۱۵ ثانیه بعد از دو برابر شدن، ضربدر ۱٫۲، باز هم ۱۵ ثانیه)

### `TestIntegrationWHEPForwardAndReconnect`

تست قبلی، به‌علاوهٔ چک خط status. سرور HTTP جعلی offer را جواب می‌دهد و RTP می‌فرستد. Supervisor به UDP لوکال می‌نویسد. ادعاها: حداقل یک POST، PT خروجی ۹۶، هدر خالی (seq و ts هر دو صفر) نیست، بعد از بستن PeerConnection سرور یک POST جدید می‌آید، لاگ شامل `nacks_sent=` و `ice_pair=local=` و `dropped_foreign=` است، و با خاموش شدن Supervisor یک DELETE زده می‌شود. این تست sequence را در طول reconnect مقایسه نمی‌کند؛ تست بعدی این کار را می‌کند.

`TestIntegrationDropsRTX` حذف شد. تزریق RTX در آن تست فقط بعد از مذاکرهٔ `SSRCRetransmission` اتفاق می‌افتاد و آن مذاکره به offer کلاینت وابسته بود. بدون offer، injector هرگز آتش نمی‌گرفت. رد کردن attributeهای RTX، SSRC خارجی، PT دیگر، و payload خالی در `TestOutputPreservesGapsAndDropsForeign` مانده است.

### `TestIntegrationContinuousAcrossReconnect`

`fake.vary = true`. هر نسل سرور جعلی base متفاوت دارد:

- sequence شروع: `uint16(gen)*20000 + 1000` (نسل ۱ از ۲۱۰۰۰، نسل ۲ از ۴۱۰۰۰)
- timestamp شروع: ۱۰۰، بعد هر بسته `+3000` (نسل ۲ از ۱۰۰ شروع می‌شود، یعنی از نظر کلاک عقب‌تر از نسل ۱)
- SSRC: `0xA0000000 + gen` یعنی `0xA0000001` و `0xA0000002`
- payload ثابت `01 02 03 04`، PT ورودی ۱۰۲

شش بستهٔ اول باید پیوسته باشند. بعد `killCurrentSessions` اتصال را می‌بندد. تا یک POST جدید بیاید، هر بستهٔ UDP باز هم باید پیوسته باشد، و چهار بستهٔ بعد از دیدن POST هم همین‌طور.

`assertContinuous` برای هر بسته:

- PT برابر ۹۶ و payload دقیقاً `01 02 03 04`
- SSRC خروجی نه ۰ است و نه `0xA0000001` / `0xA0000002` (هویت ورودی درز نکرده)
- SSRC با بستهٔ قبلی یکی است
- دلتای sequence بین ۱ و ۳۰ است (۰ یا پرش بزرگ شکست است؛ فاصلهٔ کوچک به‌خاطر گپ ورودی مجاز است)
- دلتای timestamp به‌صورت `int32` مثبت است

## تست زنده با ffplay

دستور، از ریشهٔ همین ریپو، حداقل ده دقیقه:

```text
ffplay -loglevel info -protocol_whitelist file,udp,rtp \
  -fflags nobuffer -flags low_delay -framedrop tools/video/stream.sdp
```

`-loglevel info` نسبت به دستور درخواستی اضافه شد تا هشدار RTP در لاگ بیاید. ffplay قبل از connector به پورت ۵۶۰۰ وصل شد تا `send_errors` به‌خاطر `ECONNREFUSED` مک‌اواس بالا نرود.

نتیجه، دیوار زمانی ۱۲ دقیقه و ۳۳ ثانیه، پایان ۱۴:۱۴:۴۶ UTC:

| مورد | نتیجه |
|---|---|
| `missed ` | ۰ |
| `bad cseq` | ۰ |
| `dropping old` | ۰ |
| `RTP:` | ۰ |
| ساعت مدیا | ۵۱۹٫۷۴ ثانیه |
| `fd` آخر | ۶۸۰ |

`fd` شمارندهٔ frame drop خود ffplay در توقف تصویر است، هشدار RTP نیست. ساعت مدیا از دیوار کوتاه‌تر است چون ناشر Pi در همین بازه قطع شد.

connector همان بازه، یک پروسه، خروج ۰ با `event=stopped`:

- نرخ پایدار حدود ۱۸۰ بسته در ثانیه، `seq_gaps=0`، `send_errors=0`، `nacks_sent=0`، `dropped_foreign=0`
- `ice_pair=local=host/192.168.1.179:<port> remote=host/192.168.1.179:8189`
- ۱۵ بار `session_end` با دلیل‌های `track ended`، `stream offline`، `context canceled`
- SSRC ورودی در نشست‌ها عوض شد (از جمله ۲۵۰۵۵۳۱۲۰۱، ۳۳۷۹۲۰۰۵۸۴، ۲۹۸۲۰۵۳۹۹۲، ۳۹۲۶۸۸۱۴۶۸)
- بک‌آف‌های دیده‌شده همگی ≤ ۱۵ ثانیه بودند، از جمله `backoff=15s`. مقدار ۱۶ تا ۱۷٫۸ ثانیه تکرار نشد.
- MediaMTX در همین پنجره ۶ بار `SRT ... closed: EOF` و republish داشت و نشست WebRTC را `closed: terminated` کرد. یک POST هم `no stream is available` گرفت. ffplay روی هیچ‌کدام resync نکرد و هشدار RTP نداد.

هر دو پروسه بعد از اندازه‌گیری متوقف شدند. باینری سوک در `/tmp/gcs-connector-video` مانده است. کانفیگ زندهٔ موقت `/tmp/connector-video.yaml` بود (`whep_base_url: http://127.0.0.1:8889`، path `dm/pi01/cam0`، خروجی `127.0.0.1:5600`، `payload_type: 96`). این فایل جزو ریپو نیست.

خروج ffplay کد ۱۲۳ است چون پروسه در پایان سوک کشته شد، نه به‌خاطر خطای RTP. آخرین خط پیشرفت همان `519.74 M-V: 1.272 fd=680` است.
