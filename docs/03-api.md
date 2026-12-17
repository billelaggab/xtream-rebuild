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

الامتدادات المدعومة: `ts`, `m3u8`, `rtmp` (وما تحدده `access_output`/`output_formats`).
يجب اختبار/extend بـ `HEAD`/`GET` مع Range إن لزم.

### 1.6 Stalker / MAG (`portal.php`)
- Handshake: `type=stb&action=handshake&token=&JsHttpRequest=1-xml`
- `action=get_profile`, `action=get_account_info`
- ITV: `action=get_genres`, `action=get_all_channels`, `action=get_ordered_list`, `action=create_link`
- VOD/Series: `action=get_vod_categories`, `action=get_vod_list`, `action=get_series_*`
- EPG: `action=get_epg_info`, `action=get_short_epg`
- Watchdog: `action=do_watchdog`
- الحقول الدقيقة تُستخرج من `portal.php` القديم وتُغطّى باختبارات توافق.

### 1.7 Enigma2 (`enigma2.php`)
- نقاط النهاية: `get_live_categories`, `get_live_streams`, `get_vod_categories`, `get_vod_streams`, `get_series_categories`, `get_series`, `get_seasons`, `get_series_streams` + بيانات الجهاز.
- ملفات القنوات/الباقات بصيغة E2 عند الحاجة.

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
| المسار | المتصل | الوصف |
|---|---|---|
| `POST /internal/streamd/heartbeat` | streamd | تسجيل حالة السيرفر/العمليات |
| `POST /internal/streamd/events` | streamd | أحداث بدء/توقف/خطأ |
| `POST /stream-auth/play` | nginx/rtmp | تحقق من صلاحية المستخدم والحد الأقصى للاتصالات |
| `POST /stream-auth/publish` | rtmp | التحقق من مصدر البث |
| `GET /healthz` / `GET /readyz` | compose/k8s | صحة الخدمة |
| `GET /metrics` | Prometheus | مقاييس التشغيل |

## 3. مصادقة العملاء والتوافق

- عملاء Xtream يستخدمون `username/password`؛ يجب دعم كلمات المرور القديمة أثناء الترحيل.
- الجلسات لا تُنشأ عبر الكوكيز لهؤلاء العملاء؛ الاعتماد على بيانات الطلب + `play_token` عند الحاجة.
- يجب إضافة اختبارات عقد (Contract Tests) تستنسخ استجابات مرجعية من النظام القديم لكل فعل، وتُخزَّن كملفات golden JSON.
