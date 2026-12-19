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

## 9. المنفَّذ في المرحلة 3

- **تعدد السيرفرات:** `streamd` يعرّف نفسه عبر `SERVER_ID` (أو `?server_id=`/`X-Server-Id`)؛ يطلب `GET /internal/streamd/desired` ويستلم فقط القنوات المسندة لسيرفره (أو غير المسندة إن كان السيرفر الرئيسي). كل نبضة تحمل `cpu_percent`, `load_avg`, `mem_percent`, `net_mbps`, `active_streams`, `active_clients`, `agent_version`, `max_streams` وحالة العمليات (`pid`, `status`, `restart_count`, `bitrate_kbps`, `source`, `last_error`). العمليات التي تختفي من النبضة تُعلَّم `stopped`.
- **الترميز:** عند وجود `transcode_profile_id` يبني `streamd` وسائط FFmpeg: `-c:v <video_codec> -preset <preset> -b:v <kbps>k -maxrate <kbps>k -bufsize <2x>k` و`-vf scale=<w>:<h>` إن حُدِّد العرض/الارتفاع، مع `-c:a <audio_codec> -b:a <kbps>k`. بدون بروفايل: `-c copy`.
- **On-demand:** طلب العميل يلمس `HLS_DIR/demand/live/<streamID>`؛ `streamd` يبقي القناة ما دام عمر الملف ≤ `ON_DEMAND_IDLE_TIMEOUT` (افتراضي 30s) ثم يوقفها.
- **TV Archive:** عند `tv_archive=1` يفتح `streamd` خرج HLS ثانياً في `HLS_DIR/timeshift/<streamID>` بمقطع 4s و`hls_list_size = duration_days * 21600`. التسليم عبر `/timeshift/<user>/<pass>/<duration>/<id>.m3u8` والتحقق من `tv_archive=1`.
- **RTMP:** خدمة `nginx-rtmp` في بروفايل Compose اختياري (`rtmp`) بمنافذ `${RTMP_PORT:-1935}` و`${RTMP_HTTP_PORT:-8088}`. الـ hooks: `on_publish` إلى `/stream-auth/publish?internal_token=...&token=...` و`on_play` إلى `/stream-auth/play?internal_token=...`. يجب مطابقة `internal_token` مع `INTERNAL_TOKEN` و`token` مع إعداد `rtmp.publish_token` (فارغ = رفض النشر). غير مُفعّلة افتراضياً.
- **مكافحة المشاركة:** إن كان `security.anti_share_enabled` وعدد عناوين IP النشطة للمشترك خلال 30 ثانية ≥ `security.anti_share_max_ips` (وIP الطلب جديد) يُرفض الطلب بـ 403 ويُسجَّل حدث `anti_share`. `Flood` لكل IP خلال دقيقة عبر `security.flood_limit_per_minute` (0 = معطّل) مع 429 و`Retry-After: 60`. الحظر (`blocked_entities`) يُطبَّق على واجهات العملاء القدامى و`/stream-auth/play` (IP أو UA بنمط `LIKE`). `Geo/ISP` يُقرأ من ترويسات `CF-IPCountry`/`X-Geo-Country` و`X-ISP`/`X-AS-Org` عند توفرها.
- **القيود الحالية:** لا يوجد قلب تلقائي (failover) لقناة إلى سيرفر آخر عند فشل السيرفر؛ الحل الحالي إعادة تشغيل محلية بـ Backoff، وإسناد يدوي عبر `server_id`. كما أن `PLAY` hook لا ينشئ جلسة مشاهدة (الجلسات تُسجَّل عبر مسارات HLS/http).

## 10. الراديو (المرحلة 5 — FP-15)

- **النموذج:** محطة الراديو صف في `streams` بنوع `radio` وتصنيف اختياري من نوع `radio`؛ المقاطع في `radio_tracks` (`stream_id`, `position`, `title`, `source_url`) مرتبطة بـ FK مع حذف متتالٍ، وتُرحَّل تلقائياً إلى باقات الاشتراك عبر `bouquet_items` (نفس نطاق صلاحيات القنوات).
- **التخطيط:** `GET /internal/streamd/desired` يعيد المحطات المفعّلة المسندة للسيرفر بعنصر `kind:"radio"` + `tracks` مرتّبة.
- **FFmpeg:** عند وجود مقاطع صوتية (ملفات مرفوعة في `UPLOAD_DIR` أو روابط صوتية) تُجهَّز المقاطع أولاً بشكل غير متزامن: يُحوَّل كل مقطع محدود المدة إلى AAC ADTS مخزَّن مؤقتاً في `HLS_DIR/radio/cache/<hash>.aac` (مفتاح الملف المرفوع = مساره وحجمه ووقت تعديله، ومفتاح الرابط = الرابط نفسه؛ يُعاد الاستخدام عند التكرار). هذا يضمن توحيد الترميز والحاوية حتى تعمل ملفات MP3 ذات ترويسات Xing/ID3 والخلط بين الصيغ (mp3, m4a, aac, flac, ogg, wav, opus) عند التكرار. بعدها يُكتب ملف `HLS_DIR/radio/<id>/playlist.txt` بصيغة concat (`file '...'`) يشير إلى الملفات المطبَّعة ثم يُشغَّل:
  `ffmpeg -hide_banner -loglevel warning -nostdin -y -re -stream_loop -1 -f concat -safe 0 -i playlist.txt -vn -c:a aac -b:a 128k -ar 44100 -ac 2 -f hls -hls_time 4 -hls_list_size 6 ... HLS_DIR/live/<id>/index.m3u8`
  فيُعاد بث القائمة بالترتيب ثم تُكرَّر تلقائياً. إن لم توجد مقاطع وكان للمحطة `source_url` رابط بث مباشر يُمرَّر للإدخال مباشرةً بدون concat أو تطبيع. ملفات `/uploads/...` تُحلّ محلياً تحت `UPLOAD_DIR` (مع رفض اجتياز المسارات)؛ الروابط الخارجية تُمرَّر كما هي. فشل التجهيز يُسجَّل في `last_error` ويعيد الجدولة بـ Backoff مثل فشل FFmpeg، وإيقاف/تغيير المحطة يلغي التحويل الجاري.
- **الإخراج:** نفس مجلد HLS الحي `HLS_DIR/live/<id>` ومقاطع `seg_*.ts`، مع نفس دورة الحياة/الـ heartbeat/إعادة التشغيل. التسليم عبر `/radio/<user>/<pass>/<id>.m3u8`، و`get.php` يضيف المحطات المفعّلة المسموحة تحت `RADIO | <category>`.
- **الرفع:** `POST /api/v1/uploads?kind=artwork|audio` يحفظ الملفات في `UPLOAD_DIR/<kind>/` بأسماء عشوائية، ويخدمها `GET /uploads/<kind>/<name>`؛ واجهة الإدارة ترفع عدة ملفات صوتية دفعة واحدة وتضيفها بالترتيب إلى قائمة التشغيل.
