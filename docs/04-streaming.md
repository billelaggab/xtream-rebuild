# 04 — محرك البث

## 1. الهدف

إدارة عمليات بث IPTV موثوقة وقابلة للمراقبة على سيرفرات متعددة، دون تكرار هشاشة النظام القديم (اعتماد PHP على `pgrep`/`kill -9` وسكربتات PID).

## 2. المكوّنات

| المكوّن | المسؤولية |
|---|---|
| **API Scheduler** | اختيار سيرفر LB، إرسال أوامر البدء/الإيقاف، تتبع الحالة في DB/Redis |
| **streamd (Agent)** | محلياً على كل سيرفر: يستقبل الأوامر، يشغّل FFmpeg، يراقب PID، يجمع CPU/شبكة، يرسل heartbeat |
| **nginx-rtmp / http-flv** | استقبال RTMP من المصادر أو الـ encoders، إعادة البث، hooks auth |
| **nginx edge** | HLS/TS عبر HTTP، rewrite لروابط `.ts`/الامتدادات، TLS |
| **FFmpeg** | سحب المصدر، تحويل/تغليف، إخراج HLS/TS/FLV |

## 3. دورة حياة القناة (Stream Instance)

```text
REQUESTED → STARTING → RUNNING → DEGRADED → STOPPING → STOPPED
                 │          │         │
                 └── FAILED └─────────┴──► RESTARTING (backoff)
```

- `stream_instances`: `stream_id`, `server_id`, `pid`, `status`, `started_at`, `bitrate`, `source`, `restart_count`, `last_error`.
- **On-demand:** يبدأ البث عند أول عميل وينتهي بعد مهلة خمول.
- **Always-on:** القنوات الدائمة تُشغَّل عند إقلاع السيرفر ويُعاد تشغيلها تلقائياً.
- **Watchdog:** `streamd` يتحقق من حياة العملية كل دورتين؛ لا يستخدم `pgrep` لمطابقة أوامر عشوائية. يقتل فقط PIDs التي أنشأها هو (مخزنة في ذاكرته + DB).
- **Graceful stop:** إشارة `SIGTERM` ثم `SIGKILL` بعد مهلة.

## 4. توليد أوامر FFmpeg

- بناء argv كمصفوفة (لا shell metacharacters).
- قوالب حسب النوع:
  - **Live HTTP/TS → HLS:** `-i <source> -c copy -f hls -hls_time 4 -hls_list_size 6 ...`
  - **Live → TS:** `-c copy -f mpegts`
  - **Created channel (توليد قناة من مصدر/ملف):** خيارات `gen_timestamps`, `pids_create_channel`, `delay`...
  - **Transcode profile:** يُطبَّق من `transcoding_profiles` مع حدود CPU/الذاكرة.
  - **VOD:** تقديم مباشر/transcode عند الطلب مع دعم Range.
- حماية SSRF: منع عناوين loopback/private/link-local ما لم تُدرج صراحة؛ منع `file://` وغيرها.
- حد أقصى لإعادة التشغيل مع Backoff أُسّي (2s, 4s, 8s... حد 60s) وتسجيل `last_error`.

## 5. إخراج البث والـ nginx

- قوالب nginx تُولَّد من API/streamd إلى ملفات conf لكل قناة/منفذ:
  - `nginx.conf` للـ edge (منفذ 8080/8443 + rewrite متوافق مع `.ts` و`/<user>/<pass>/<id>.ts`).
  - `nginx_rtmp.conf` (منفذ RTMP 8880/1935 + http-flv + hooks `on_play`/`on_publish`).
- التحقق من صلاحية المشاهد قبل تقديم البث:
  - `POST /stream-auth/play` مع user/token/stream/IP/UA/container.
  - يعيد 200 + توجيه أو 4xx مع سبب واضح.
- `proxy_cache`/`sendfile`/`aio` لملفات HLS حسب الإعدادات.
- Timeshift/Archive: تخزين مقاطع مؤقتة/أرشيف على قرص أو tmpfs مع دورة حياة وسياسات تنظيف.

## 6. موازنة الأحمال (LB)

- التسجيل: كل سيرفر يرسل heartbeat كل 10 ثوانٍ مع `cpu`, `load`, `mem`, `net`, `active_streams`, `active_clients`, `version`.
- الاختيار:
  1. تصفية: `status=online`، السعة المتاحة، `force_server_id`، ISP/Geo/Country إن طُبّقت.
  2. تفضيل: نسخة القناة المشغّلة مسبقاً (Stickiness) لتجنّب إعادة التشغيل.
  3. اختيار الأقل حملاً بوزن (active_clients * w1 + active_streams * w2 + cpu * w3).
- عند إضافة سيرفر من اللوحة: يظهر حالة `pending` حتى أول heartbeat، ثم `online`.
- **التحكم عن بُعد** (إن لزم): لا نستخدم SSH من الواجهة في التصميم الجديد؛ `streamd` يتصل بالـ API عبر قناة خروج (outbound HTTPS/WebSocket) ويستقبل الأوامر. (SSH يبقى فقط لأدوات التشغيل/التثبيت.)

## 7. الجلسات وحدود الاتصالات

- عند بدء التشغيل: `api` يتحقق من `max_connections` للمستخدم، ووجود جلسة على نفس Container/Stream.
- `sessions_active` (MariaDB) + `presence` (Redis مع TTL) لاحتساب سريع.
- عند فقدان heartbeat أو انتهاء TTL تُغلق الجلسة تلقائياً وتُسجَّل في `sessions_history`.
- كشف مشاركة الحساب: عدد IPs/Devices، Flood/Anti-reshare، حظر UA/IP.

## 8. الرصد والصيانة

- مقاييس: `stream_up`, `stream_restarts_total`, `ffmpeg_cpu`, `stream_bitrate`, `active_clients`, `auth_failures`, `server_heartbeat_age`.
- سجلات مهيكلة JSON مع `stream_id`, `server_id`, `pid`, `request_id`.
- لوحة صحة تعرض السيرفرات والقنوات والعمليات.
- مهام الصيانة: تنظيف ملفات HLS القديمة، حذف الجلسات الميتة، تدوير السجلات، النسخ الاحتياطي.
