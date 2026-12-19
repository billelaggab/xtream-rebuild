# 03 — عقود API

## 1. واجهات العملاء القدامى (Compatibility Surface)

هذه الواجهات يجب أن تطابق ما يتوقعه العملاء الموجودون (TiviMate، IPTV Smarters، VLC، MAG، Enigma2). الاستجابات تتبع شكل Xtream القديم (ليس مغلّفاً بـ `data`).

### 1.1 `GET /player_api.php`

مصادقة عبر `username` و`password` (Query أو Form).

| الاستدعاء | النتيجة |
|---|---|
| بدون `action` | `user_info` + `server_info` |
| `action=get_live_categories` | فئات القنوات live |
| `action=get_live_streams` | قنوات live (اختياري `category_id`) |
| `action=get_vod_categories` | فئات VOD |
| `action=get_vod_streams` | أفلام (اختياري `category_id`) |
| `action=get_series_categories` | فئات المسلسلات |
| `action=get_series` | المسلسلات |
| `action=get_series_info&series_id=` | تفاصيل مسلسل + مواسم/حلقات |
| `action=get_vod_info&vod_id=` | تفاصيل فيلم + مصادر |
| `action=get_short_epg&stream_id=&limit=` | EPG مختصر |
| `action=get_simple_data_table&stream_id=` | جدول EPG بسيط |

حقول مهمة في `user_info`: `username`, `password`, `message`, `auth`, `status`, `exp_date`, `is_trial`, `active_cons`, `created_at`, `max_connections`, `allowed_output_formats`.
حقول `server_info`: `url`, `port`, `https_port`, `server_protocol`, `rtmp_port`, `timezone`, `timestamp_now`, `time_now`.

### 1.2 `GET /panel_api.php`
- يعيد `user_info` + `categories` + `streams` (live/vod/series) في استدعاء واحد لتطبيقات معينة.
- يلزم التحقق من الحقول الدقيقة أثناء تنفيذ المرحلة 2 بمقارنة استجابات النظام القديم.

### 1.3 `GET /get.php`
- `type=m3u` أو `m3u_plus`.
- `output=ts|m3u8|rtmp`.
- يعيد قائمة M3U بالامتداد والمنافذ المناسبة، مع `#EXTINF` و`tvg-id`/`tvg-logo`/`group-title`.

### 1.4 `GET /xmltv.php`
- يعيد XMLTV لقنوات المستخدم المسموحة فقط، مع EPG المخزّن.

### 1.5 روابط البث
| النوع | النمط |
|---|---|
| Live | `http://host:port/live/<user>/<pass>/<stream_id>.<ext>` |
| Live مختصر | `http://host:port/<user>/<pass>/<stream_id>.<ext>` |
| VOD | `http://host:port/movie/<user>/<pass>/<vod_id>.<ext>` |
| Series | `http://host:port/series/<user>/<pass>/<episode_id>.<ext>` |
| Radio | `http://host:port/radio/<user>/<pass>/<radio_id>.m3u8` |

- محطات الراديو (`streams.type='radio'`) تُبَث HLS صوتياً من `streamd` في نفس مجلد `/live/<id>` وتُسلَّم عبر `/radio/<user>/<pass>/<id>.m3u8` ومقاطعها عبر `/radio/<user>/<pass>/<id>/<segment>`؛ طلب `.ts` يحوَّل 302 إلى `.m3u8` على نفس البادئة. تظهر المحطات المفعّلة في نهاية `get.php` تحت مجموعة `RADIO | <category>`.
- **الأغلفة والصور:** حقل `logo_url`/`cover_url`/`backdrop_url`/`cover_big_url` يقبل رابطاً خارجياً أو ملفاً مرفوعاً عبر `/api/v1/uploads?kind=artwork` فيُخزَّن ويُخدَم من `/uploads/artwork/...`. الردود القديمة تُرجع `stream_icon`/`cover`/`cover_big` كما هي، لذا يُفضَّل استخدام الرابط العام الكامل الناتج عن الرفع.

الامتدادات المدعومة: `ts`, `m3u8`, `rtmp` (وما تحدده `access_output`/`output_formats`).
يجب اختبار/extend بـ `HEAD`/`GET` مع Range إن لزم.

### 1.6 Stalker / MAG (`portal.php`) — منفّذ في المرحلة 3
- MAC يُقرأ من Query (`mac`) أو الترويسات (`X-MAC`/`X-Mag-Mac`/`X-Stb-Mac`) أو الكوكيز، ويُطبَّع (12 خانتين hex أو `AA:BB:CC:DD:EE:FF`). يجب أن يكون الجهاز مسجّلاً في `mag_devices` وحالته `active` ومشتركه نشطاً وغير منتهٍ.
- Handshake (`action=handshake` أو `type=stb&action=handshake`): يعيد `{token, random}` (أو `{js:{...}}` عند `JsHttpRequest=1-xml`)؛ يُخزَّن تجزئة التوكن في `mag_devices.token_hash` لمدة 24 ساعة.
- بقية الأفعال تتطلب التوكن عبر Query `token` أو `X-Token` أو `Authorization: Bearer` أو كوكي `token`، وإلا 401.
- الأفعال: `get_profile`, `get_account_info`, `get_genres`, `get_all_channels`, `get_ordered_list`, `create_link`, `get_vod_categories`, `get_vod_list`, `get_series_categories`, `get_series`, `get_seasons`, `get_series_streams`, `get_short_epg`, `get_epg_info`, `do_watchdog`.
- `create_link` يعيد رابط HLS باستخدام `play_token` للمشترك (`/live/<user>/<play_token>/<id>.m3u8`)، وهو مقبول في مسارات التشغيل إلى جانب كلمة المرور.

### 1.7 Enigma2 (`enigma2.php`) — منفّذ في المرحلة 3
- مصادقة عبر `username`/`password` في Query أو HTTP Basic. عند تمرير `device_key`/`serial`/`mac`/`device` أو ترويسة `X-Device-Key` لجهاز مسجّل: الجهاز المعطّل يُرفض بـ 403 ويُحدَّث `last_seen` للنشط.
- الأفعال (XML `<items><channel>...</channel></items>` أو `<items/>`): `get_live_categories`, `get_live_streams`, `get_vod_categories`, `get_vod_streams`, `get_series_categories`, `get_series`, `get_seasons`, `get_series_streams`.
- روابط البث تستخدم `stream_source`/`stream_url` بصيغة `/live/...ts` و`/movie/...` و`/series/...`.

### 1.8 Timeshift / TV Archive
- `GET/HEAD /timeshift/<user>/<pass>/<duration>/<id>.m3u8` و`/timeshift/<user>/<pass>/<duration>/<id>/<segment>`.
- يتطلب أن تكون القناة `tv_archive=1` ومسموحة للمشترك؛ يُعيد 503 إن لم يكن أرشيف FFmpeg جاهزاً بعد.

### 1.9 مراقبة
- `GET /metrics` (Prometheus، بلا مصادقة لكنه محجوب على edge): `xtream_build_info`, `xtream_servers_total/online`, `xtream_server_*`, `xtream_streams_*`, `xtream_stream_instances`, `xtream_stream_restarts_total`, `xtream_active_sessions`, `xtream_subscribers_*`, `xtream_auth_failures_total`, `xtream_anti_share_hits_total`, `xtream_flood_blocks_total`, `xtream_security_events_total`.

## 2. واجهة الإدارة الجديدة `/api/v1`

### 2.1 المصادقة
| Method | المسار | الوصف |
|---|---|---|
| POST | `/api/v1/auth/login` | دخول، يعيد جلسة + CSRF |
| POST | `/api/v1/auth/logout` | خروج |
| GET | `/api/v1/auth/me` | المستخدم الحالي وصلاحياته |
| POST | `/api/v1/auth/refresh` | تجديد الجلسة (إن استُخدم JWT) |

### 2.2 الموارد
| المورد | العمليات الأساسية |
|---|---|
| `/api/v1/servers` | CRUD + heartbeat/status + ports + test-connection |
| `/api/v1/streams` | CRUD + start/stop/restart + sources + options |
| `/api/v1/categories` | CRUD هرمي |
| `/api/v1/vod` / `/api/v1/series` | CRUD + import metadata |
| `/api/v1/epg` | sources CRUD + import + programs search |
| `/api/v1/bouquets` | CRUD + add/remove items |
| `/api/v1/packages` | CRUD + bouquets + limits |
| `/api/v1/subscribers` | CRUD + renew + extend + enable/disable + connections |
| `/api/v1/resellers` | CRUD + credits + sub-resellers + packages |
| `/api/v1/roles` | CRUD + permissions |
| `/api/v1/tickets` | list + reply + status |
| `/api/v1/settings` | get/patch typed groups |
| `/api/v1/logs` | audit/session/stream/error |
| `/api/v1/reports` | dashboard stats, active connections, bandwidth |
| `/api/v1/mag` / `/api/v1/enigma` | devices + actions |
| `/api/v1/backups` | create/list/restore job |

### 2.3 شكل الاستجابة الإداري
```json
{ "data": { }, "meta": { "page": 1, "per_page": 50, "total": 123 } }
```
وعند الخطأ:
```json
{ "error": { "code": "validation_error", "message": "...", "fields": { "username": "required" } } }
```
- ترقيم صفحات: `?page=&per_page=&q=&sort=`.
- الأخطاء: 400/401/403/404/409/422/429/500.
- كل كتابة حسّاسة تُسجَّل في `audit_logs`.

### 2.4 نقاط داخلية
كل مسارات `/internal/*` و`/stream-auth/*` تتطلب `X-Internal-Token` مطابقاً لـ `INTERNAL_TOKEN` (أو `?internal_token=` لمسارات `/stream-auth/*` فقط لأن nginx-rtmp لا يستطيع إرسال ترويسات). وedge يحجب هذه المسارات و`/metrics` بـ 404.

| المسار | المتصل | الوصف |
|---|---|---|
| `GET /internal/streamd/desired` | streamd | القنوات المطلوبة للسيرفر (`?server_id=` أو `X-Server-Id`، والافتراضي السيرفر الرئيسي) مع بروفايل الترميز وخصائص on-demand/archive؛ وتُضاف محطات الراديو المفعّلة بعنصر `kind:"radio"` وقائمة `tracks:[{position,title,source_url}]` المرتّبة |
| `POST /internal/streamd/heartbeat` | streamd | تسجيل حالة السيرفر (تليمتري) والعمليات/الجلسات |
| `POST /internal/streamd/events` | streamd | أحداث بدء/توقف/خطأ |
| `POST /stream-auth/play` | nginx/rtmp | تحقق من صلاحية المستخدم/التوكن والحد الأقصى للاتصالات والحظر؛ يعيد `play_url` |
| `POST /stream-auth/publish` | rtmp | التحقق من `token` مطابق لإعداد `rtmp.publish_token` |
| `GET /healthz` / `GET /readyz` | compose/k8s | صحة الخدمة |
| `GET /metrics` | Prometheus | مقاييس التشغيل |

### 2.5 إضافات المرحلة 3 الإدارية
| Method | المسار | الصلاحية | الوصف |
|---|---|---|---|
| GET | `/api/v1/servers/{id}` | `servers.read` | تفاصيل سيرفر مع التليمتري وآخر heartbeat |
| POST | `/api/v1/servers/{id}/test` | `servers.read` | فحص حداثة الـ heartbeat + محاولة TCP على `host:http_port` |
| GET/POST | `/api/v1/transcoding` | `settings.read` / `settings.write` | قائمة/إنشاء بروفايلات الترميز |
| PUT/DELETE | `/api/v1/transcoding/{id}` | `settings.write` | تعديل/حذف بروفايل |
| GET/POST | `/api/v1/mag` | `devices.read` / `devices.write` | أجهزة MAG |
| PUT/DELETE | `/api/v1/mag/{id}` | `devices.write` | تعديل (بما فيه `reset_token: true` أو تعطيل يمسح التوكن)/حذف |
| GET/POST | `/api/v1/enigma` | `devices.read` / `devices.write` | أجهزة Enigma2 |
| PUT/DELETE | `/api/v1/enigma/{id}` | `devices.write` | تعديل/حذف |
| GET/POST | `/api/v1/security/blocked` | `security.read` / `security.write` | حظر IP أو UA (نطاق حتى 512 خانة، UA يدعم `%`، وصلاحية اختيارية) |
| DELETE | `/api/v1/security/blocked/{id}` | `security.write` | إلغاء حظر |
| GET | `/api/v1/security/events` | `security.read` | أحداث أمنية (`limit` حتى 500، `kind`) |
| GET | `/api/v1/security/summary` | `security.read` | ملخص الأحداث/الحظر/مكافحة المشاركة/Flood |
| GET | `/api/v1/health` | `dashboard.read` | لوحة الصحة: السيرفرات، عدّادات القنوات، العمليات، الجلسات، الملخص الأمني |

إعدادات `settings` المرتبطة: `security.anti_share_enabled` (true)، `security.anti_share_max_ips` (2)، `security.flood_limit_per_minute` (0 = معطّل)، `security.block_message`، `rtmp.publish_token` (فارغ = رفض النشر).

### 2.6 الراديو ورفع الملفات (المرحلة 5 — FP-15)
الصلاحيات الجديدة: `radio.read` و`radio.write` (تُمنح لدور Admin عبر `*`؛ يجب إضافتها لأي دور مخصّص).

| Method | المسار | الصلاحية | الوصف |
|---|---|---|---|
| GET | `/api/v1/radio` | `radio.read` | قائمة محطات الراديو (`streams.type='radio'`) مع الحالة وPID وآخر خطأ وعدد المقاطع |
| POST | `/api/v1/radio` | `radio.write` | إنشاء محطة: `name`, `category_id` (تصنيف من نوع `radio`), `logo_url`, `source_url` (اختياري), `enabled`, `on_demand` |
| GET | `/api/v1/radio/{id}` | `radio.read` | تفاصيل المحطة مع `tracks` المرتّبة |
| PUT | `/api/v1/radio/{id}` | `radio.write` | تعديل حقول المحطة (جزئي؛ الحقول المرسلة فقط) |
| DELETE | `/api/v1/radio/{id}` | `radio.write` | حذف المحطة ومقاطعها (Cascade) |
| POST | `/api/v1/radio/{id}/tracks` | `radio.write` | إضافة مقطع إلى نهاية قائمة التشغيل: `title`, `source_url` (رابط صوتي أو `/uploads/audio/<file>`) |
| PUT | `/api/v1/radio/{id}/tracks/order` | `radio.write` | إعادة الترتيب: `{ids:[...]}` يجب أن تسرد كل مقاطع المحطة مرة واحدة؛ يعيد القائمة المرتّبة |
| DELETE | `/api/v1/radio/tracks/{trackID}` | `radio.write` | حذف مقطع وإعادة ترقيم الباقي |
| POST | `/api/v1/uploads?kind=artwork\|audio` | `catalog.write` | رفع ملف واحد `multipart/form-data` بالحقل `file`؛ يعيد `{kind,path,url,name,size,mime}`. الصور: `png,jpg,jpeg,webp,gif,avif`؛ الصوت: `mp3,m4a,aac,flac,ogg,wav,opus`؛ الحد الأقصى `MAX_UPLOAD_BYTES` (افتراضي 128MiB) → 413 عند التجاوز |
| DELETE | `/api/v1/uploads/{kind}/{name}` | `catalog.write` | حذف ملف مرفوع (لا يحذف المراجع في الكتالوج) |
| GET | `/uploads/{kind}/{name}` | عامة | تقديم الملف المرفوع مباشرة (بدون جلسة) مع `Cache-Control: immutable`؛ nginx edge يمرّر `/uploads/` إلى `api` |

- تُخزَّن الملفات في `UPLOAD_DIR` (حجم Compose مشترك `uploads_data` بين `api` و`streamd`) بأسماء عشوائية `<unix>-<16hex>.<ext>`؛ يرفض الخادم أي مسار غير مطابق أو نوع غير مسموح، ويُسجّل كل رفع/حذف في `audit_logs`.
- المسارات `source_url` المخزّنة للمقاطع المرفوعة تُكتب بصيغة نسبية `/uploads/audio/<name>` ليجدها `streamd` داخل مجلده `UPLOAD_DIR`.

## 3. مصادقة العملاء والتوافق

- عملاء Xtream يستخدمون `username/password`؛ يجب دعم كلمات المرور القديمة أثناء الترحيل.
- الجلسات لا تُنشأ عبر الكوكيز لهؤلاء العملاء؛ الاعتماد على بيانات الطلب + `play_token` عند الحاجة.
- يجب إضافة اختبارات عقد (Contract Tests) تستنسخ استجابات مرجعية من النظام القديم لكل فعل، وتُخزَّن كملفات golden JSON.
