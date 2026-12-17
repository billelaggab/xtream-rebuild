# 02 — نموذج البيانات

## 1. الفلسفة

- MariaDB 11.x LTS، محرك InnoDB، ترميز `utf8mb4`، جميع الأوقات UTC (`DATETIME`/`TIMESTAMP`).
- مفاتيح أساسية `BIGINT UNSIGNED AUTO_INCREMENT`، ومفاتيح خارجية حقيقية مع فهارس على أعمدة البحث.
- نموذج جديد نظيف يغطي الدلالات القديمة، وليس نسخاً حرفياً لجدول `settings` ذي 132 عموداً.
- `JSON` للبيانات المرنة غير المستعلم عنها بكثرة (مثل `stream_info`, `transcode_attributes`)، مع أعمدة صريحة لما نبحث/نفلتر به.
- طبقة ترحيل (في `docs/05-migration.md`) تحوّل بيانات `xtream_iptvpro` القديمة إلى هذا النموذج.

## 2. الكيانات الجديدة المقترحة

### 2.1 الهوية والحسابات
| الجدول الجديد | يقابل القديم | ملاحظات |
|---|---|---|
| `staff_accounts` | `reg_users` | مدير/ريسلر؛ `parent_id`، `role_id`، `credits`، `status` |
| `roles` | `member_groups` | صلاحيات مبنية على أعمدة `allowed_pages`/`can_*` أو JSON policy |
| `subscribers` | `users` | حساب IPTV (Line): `username`, `password_hash`, `expires_at`, `max_connections`, `bouquet_id`/`package_id`, `is_trial`, `is_mag`, `is_e2`, `force_server_id`, `allowed_ips`, `allowed_ua`, `play_token` |
| `credit_transactions` | `credits_log` | سجل حركات الرصيد |
| `login_events` | `login_logs`, `reg_userlog` | تدقيق الدخول |
| `tickets` / `ticket_messages` | `tickets`, `tickets_replies` | دعم فني |

### 2.2 الكتالوج والباقات
| الجدول الجديد | يقابل القديم | ملاحظات |
|---|---|---|
| `content_categories` | `stream_categories`, `stream_subcategories` | هرمية `parent_id` + نوع المحتوى |
| `streams` | `streams`, `created` | Live/VOD/Episode؛ المصادر في `stream_sources` |
| `stream_sources` | `stream_source` (نص) | مصدر أو أكثر لكل Stream |
| `stream_categories_map` | `category_id` | ربط many-to-many إن لزم |
| `stream_options` | `streams_options`, `streams_arguments` | خيارات FFmpeg/السلوك |
| `series` | `series` | بيانات وصفية + TMDB |
| `series_seasons` | `streams_seasons`, `series_episodes` | مواسم |
| `series_episodes` | `streams` + `series_episodes` | حلقات مرتبطة بـ `streams` |
| `epg_sources` | `epg` | ملفات/روابط XMLTV |
| `epg_channels` | `epg_data.channel_id` | قنوات EPG |
| `epg_programs` | `epg_data` | البرامج (start/end) مع فهرس |
| `bouquets` | `bouquets` | `bouquet_name` |
| `bouquet_items` | `bouquet_channels`/`bouquet_series` | عناصر البوكيه |
| `packages` | `packages` | مدة، اتصالات، بوكيهات، قيود |
| `package_bouquets` | `packages.bouquets` (CSV) | ربط طبيعي |

### 2.3 البث والسيرفرات
| الجدول الجديد | يقابل القديم | ملاحظات |
|---|---|---|
| `servers` | `streaming_servers` | MAIN/LB، IP/domain، منافذ، حالة، ISP/Geo، `ssh_secret` مشفّر |
| `server_ports` | `http_broadcast_port`, `https_*`, `rtmp_port`, `*_ports_add` | منافذ متعددة صريحة |
| `stream_instances` | `streams_sys` | نسخة القناة على سيرفر معين: PID، حالة، بدء، bitrate، source |
| `stream_health_events` | `stream_logs`, `signals` | أحداث/أخطاء البث |
| `sessions_active` | `user_activity_now` | اتصالات حالية: user/stream/server/pid/IP/UA/container |
| `sessions_history` | `user_activity` | سجل جلسات منتهية |
| `client_logs` | `client_logs` | سجلات العملاء |
| `server_transfers` | `server_activity` | بث بين سيرفرات (PUSH/redirect) |
| `transcoding_profiles` | `transcoding_profiles` | بروفايلات FFmpeg |
| `rtmp_ips` | `rtmp_ips` | عناوين مسموحة |

### 2.4 الأجهزة (MAG / Enigma2)
| الجدول الجديد | يقابل القديم |
|---|---|
| `mag_devices` | `mag_devices` |
| `mag_claims` | `mag_claims` |
| `mag_events` | `mag_events` |
| `mag_logs` | `mag_logs` |
| `enigma_devices` | `enigma2_devices` |
| `enigma_actions` | `enigma2_actions` |
| `enigma_failed` | `enigma2_failed` |

### 2.5 النظام والتشغيل
| الجدول الجديد | يقابل القديم |
|---|---|
| `settings` (key/value + نوع) | `settings` (132 عموداً) |
| `blocked_ips` | `blocked_ips`, `rtmp_ips` |
| `blocked_user_agents` | `blocked_user_agents` |
| `isp_rules` | `isp_addon`, `settings.enable_isp*` |
| `cron_jobs` | `cronjobs` |
| `audit_logs` | `panel_logs` + إضافات |
| `suspicious_events` | `suspicious_logs` |
| `licence_state` | `licence`, `xtream_main` (اختياري/داخلي) |
| `reseller_imports` | `reseller_imex` |

## 3. العلاقات الرئيسية

```text
roles 1─* staff_accounts 1─* subscribers
packages *─* bouquets *─* bouquet_items *─* streams
subscribers *─* packages        (اشتراك)
streams 1─* stream_sources
streams 1─* stream_instances *─1 servers
subscribers 1─* sessions_active *─1 stream_instances
series 1─* series_seasons 1─* series_episodes *─1 streams
epg_sources 1─* epg_programs *─1 epg_channels
mag_claims *─1 mag_devices, *─1 streams
```

## 4. جرد الجداول القديمة (53 جدولاً)

### إعدادات ونظام (5)
`settings` (132 عموداً)، `licence`، `cronjobs`، `panel_logs`، `xtream_main`.

### مستخدمون وصلاحيات ودعم (9)
`users` (28 عموداً)، `reg_users` (18)، `member_groups` (27)، `reg_userlog`، `credits_log`، `login_logs`، `suspicious_logs`، `tickets`، `tickets_replies`.

### بث وقنوات ونشاط (19)
`streams` (42)، `created` (42)، `streams_sys` (16)، `streams_arguments`، `streams_options`، `streams_types`، `stream_categories`، `stream_subcategories`، `stream_logs`، `signals`، `transcoding_profiles`، `rtmp_ips`، `blocked_ips`، `blocked_user_agents`، `server_activity`، `user_activity`، `user_activity_now`، `user_output`، `client_logs`.

### VOD / Series / EPG (6)
`series`، `series_episodes`، `streams_seasons`، `epg`، `epg_data`، `movie_containers`.

### باقات وبوكيهات (2)
`bouquets`، `packages` (23 عموداً).

### سيرفرات (1)
`streaming_servers` (34 عموداً).

### أجهزة MAG / Enigma2 / ISP (9)
`mag_devices` (74 عموداً)، `mag_claims`، `mag_events`، `mag_logs`، `enigma2_devices` (21)، `enigma2_actions`، `enigma2_failed`، `devices`، `isp_addon`.

### مخرجات (1)
`access_output`.

### ترحيل الريسلر (1)
`reseller_imex`.

**المجموع: 53 جدولاً.**

## 5. ملاحظات تصميم مهمة

- **`users.password` و`reg_users.password`:** يجب تحديد صيغة التجزئة القديمة أثناء الترحيل؛ الخطة: التحقق بالصيغة القديمة ثم إعادة التجزئة إلى Argon2id عند أول دخول ناجح.
- **`play_token`:** يبقى مستخدماً لتوافق روابط العملاء القديمة، ويُخزَّن مشتقاً/عشوائياً بأمان.
- **`settings`:** تُحوَّل إلى مفاتيح مصنّفة (`smtp.host`, `security.flood_limit`, ...) مع قيم افتراضية في الكود وترحيل من الأعمدة القديمة.
- **`bouquets.bouquet_channels`:** كانت CSV/JSON؛ تُفكَّك إلى `bouquet_items`.
- **حقول `*_attributes` / `*_info`:** تُخزَّن JSON مع فهارس مولّدة عند الحاجة.
- **حذف ناعم:** `deleted_at` للسجلات الحرجة (مستخدمين، streams) بدل الحذف الفوري.
