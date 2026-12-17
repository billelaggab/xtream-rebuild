# 05 — الترحيل من النظام القديم

## 1. المصادر

1. قاعدة بيانات MariaDB/MySQL القديمة: `xtream_iptvpro` (53 جدولاً).
2. ملف `/home/xtreamcodes/iptv_xtream_codes/config` المشفّر.
3. ملفات `nginx.conf` و`admin_panel.conf` إذا لزم استخراج Access Code.
4. الجداول المرتبطة بالأجهزة والجلسات وEPG.

> ملف `config` القديم مشفّر بـ Base64 + XOR بمفتاح ثابت موجود في `install.py`/`pid_monitor.php`. أداة الترحيل ستفكّه وتستخدم القيم كمصدر إعدادات أولي (مع عدم الاعتماد على التشفير القديم في النظام الجديد).

## 2. استراتيجية الترحيل

- **Offline أولاً (موصى به):** إيقاف الكتابة القديمة → نسخة احتياطية → تشغيل `migrate` → تحقق → تبديل DNS/المنافذ.
- **Dry-run:** `migrate --dry-run` يقرأ القديم وينتج تقريراً (أعداد، تعارضات، حقول غير معروفة) دون كتابة.
- **Idempotent:** إعادة التشغيل لا تُكرّر السجلات (مفاتيح ربط `legacy_id`).
- **Rollback:** الاحتفاظ بنسخة DB القديمة وملف config؛ النظام الجديد لا يعدّل DB القديم.

## 3. خريطة التحويل

| القديم | الجديد | ملاحظات |
|---|---|---|
| `reg_users` | `staff_accounts` | الحفاظ على `id`/`username`، تحويل `member_group_id` إلى `role_id` |
| `member_groups` | `roles` | تحويل `allowed_pages`/`can_*` إلى Permissions |
| `users` | `subscribers` | `exp_date`، `max_connections`، `bouquet` → `package_id`/bouquet |
| `packages` | `packages` + `package_bouquets` | فك `bouquets` (CSV/JSON) |
| `bouquets` | `bouquets` + `bouquet_items` | فك `bouquet_channels`/`bouquet_series` |
| `streams`, `created` | `streams` + `stream_sources` | تفريق Live/VOD/Episode، تحويل المصادر |
| `series`, `series_episodes`, `streams_seasons` | `series`, `series_seasons`, `series_episodes` | ربط الحلقات بـ streams |
| `epg`, `epg_data` | `epg_sources`, `epg_channels`, `epg_programs` | إعادة بناء قنوات EPG من `channel_id` |
| `streaming_servers` | `servers` + `server_ports` | تشفير `ssh_password` |
| `streams_sys` | `stream_instances` | نقل الحالة الحالية فقط؛ لا نقل PIDs قديمة |
| `user_activity_now` | `sessions_active` | تُنقل تقديرياً أو تُهمل عند التبديل (مفضّل) |
| `user_activity` | `sessions_history` | ترحيل تاريخي (اختياري/مجمّع) |
| `mag_devices`/`enigma2_*` | `mag_*`/`enigma_*` | الحفاظ على MAC/Token |
| `settings` (132 عموداً) | `settings` (key/value) | جدول تحويل لكل مفتاح + قيم افتراضية |
| `blocked_*`, `rtmp_ips`, `isp_addon` | المكافئات الجديدة | مباشر |
| `access_output` | ثوابت/جدول outputs | HLS/MPEGTS/RTMP |
| `cronjobs` | `cron_jobs` | تحويل الجداول إلى Scheduler الجديد |

## 4. كلمات المرور والرموز

- **كلمات مرور المشتركين/الإدارة:** تُنقل كما هي مع وسم الخوارزمية القديمة، ويُتحقق منها عند أول تسجيل دخول ناجح ثم تُعاد تجزئتها بـ Argon2id وتُحدَّث.
- **`play_token`:** يُنقل كما هو للتوافق مع الروابط القائمة، ويُسمح بتدويره لاحقاً من الإعدادات.
- **أكواد الدخول (Access Codes):** إن كانت ضمن بيانات لوحة الإدارة/nginx، تُستورد كإعداد قابل للتغيير.
- **بيانات اعتماد LDAP/SMTP:** تُشفَّر بمفتاح النظام الجديد عند الاستيراد.

## 5. خطوات التشغيل

1. أخذ نسخة احتياطية كاملة (`mysqldump --single-transaction` + tar لمجلد `/home/xtreamcodes/iptv_xtream_codes`).
2. تشغيل `migrate --source-dsn ... --target-dsn ... --dry-run`.
3. مراجعة التقرير وحل التعارضات (تعريفات ناقصة، قيم شاذة، خارج النطاق).
4. `migrate --apply` مع تسجيل `legacy_id` لكل سجل.
5. تحقق آلي:
   - عدد المستخدمين/الاشتراكات/القنوات/البوكيهات.
   - عيّنات عشوائية: دخول العميل عبر `player_api` ومطابقة الفئات والروابط.
   - اختبار تشغيل قناة Live من كل سيرفر LB.
   - فحص EPG وM3U.
6. تبديل حركة العملاء (DNS/منافذ) تدريجياً مع مراقبة الأخطاء.
7. إيقاف النظام القديم بعد فترة سماح والاحتفاظ بالنسخ.

## 6. مخاطر الترحيل

| الخطر | التخفيف |
|---|---|
| صيغة تجزئة كلمات المرور القديمة غير موثقة | اختبار عيّنات + دعم عدة صيغ + reset مؤقت عند الضرورة |
| قيم `settings` غير صالحة | ترحيل متسامح مع تقرير تحذيرات |
| اختلاف روابط البث/المنافذ | قوالب nginx جديدة تُختبر مقابل روابط العملاء |
| توقف البث أثناء القطع | نافذة صيانة + إمكانية Rollback |
| PIDs/عمليات قديمة | لا تُنقل؛ streamd يبدأ نظيفاً |
