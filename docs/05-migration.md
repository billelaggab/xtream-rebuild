# 05 — الترحيل من النظام القديم

## 1. المصادر

1. قاعدة بيانات MariaDB/MySQL القديمة: `xtream_iptvpro` (53 جدولاً).
2. جداول المستخدمين والريسلرين والباقات والقنوات والأجهزة وEPG والإعدادات.
3. ملفات `nginx.conf` و`admin_panel.conf` كمرجع للعقود والمنافذ إن لزم.

> **Clean-room:** لا تُستخدم ملفات `config` المشفّرة القديمة (Base64 + XOR) ولا أي أكواد PHP قديمة. أي إعدادات سرية (كلمات مرور SMTP/LDAP، مفاتيح API) تُعاد كتابتها في `.env` أو إعدادات النظام الجديد يدوياً. الترحيل يقرأ قاعدة البيانات القديمة فقط ولا يعدّلها أبداً.

## 2. استراتيجية الترحيل

- **Offline أولاً (موصى به):** إيقاف الكتابة القديمة → نسخة احتياطية → تشغيل `migrate` → تحقق → تبديل DNS/المنافذ.
- **Dry-run افتراضياً:** بدون `--apply` تُنفَّذ كل الخطوات داخل معاملة واحدة على قاعدة الهدف ثم تُلغى (Rollback)؛ التقرير يعرض ما سيحدث دون أي تغيير.
- **Idempotent:** كل سجل مُرحَّل يحمل `legacy_id` (فهرس فريد) فيُتخطّى عند إعادة التشغيل دون الكتابة فوق التعديلات اللاحقة.
- **Rollback:** الاحتفاظ بنسخة DB القديمة؛ النظام الجديد لا يعدّل DB القديم. أي تشغيل `--apply` يُسجَّل في جدول `migration_runs` (الوضع، الأقسام، عدد التحذيرات، المدة).

## 3. خريطة التحويل الفعلية

| القديم | الجديد | ملاحظات |
|---|---|---|
| `member_groups` | `roles` | `allowed_pages`/`can_*` → صلاحيات الكتالوج (20 صلاحية)؛ مجموعة Admin → `["*"]`؛ `is_banned` تُسجَّل لحظر الحسابات التابعة؛ أول مجموعة ريسلر تأخذ دور `Reseller` المزروع إن وُجد |
| `reg_users` | `staff_accounts` | `member_group_id` → `role_id`؛ `owner_id` → `parent_id` (تمريرتان)؛ `status`/المجموعة المحظورة → `disabled` |
| `stream_categories` | `categories` | `live`/`movie` → `live`/`vod`/`series` |
| `streaming_servers` | `servers` | السيرفرات تبدأ `offline` حتى نبضات `streamd`؛ تُتبنّى الصفوف المزروعة غير المرتبطة (مثل id=1) بدل تكرارها؛ أول سيرفر مُرحَّل يصبح main إن لم يوجد |
| `transcoding_profiles` | `transcoding_profiles` | فك `profile_options` (vcodec/codec/b:v/b:a/preset/s) مع `h264→libx264` و`hevc/h265→libx265` |
| `bouquets` | `bouquets` + `bouquet_items` + `bouquet_series` | فك `bouquet_channels` و`bouquet_series` (JSON/CSV) وربطها بعد ترحيل القنوات والسيريال |
| `packages` | `packages` + `package_bouquets` | المدة من trial/official duration + الوحدة (دقائق/ساعات/أيام/أسابيع/شهور/سنوات) |
| `streams` (type 1/2/3/4) | `streams` (+ `vod_details` للـ VOD) | type: 1=live، 2=vod، 3=live، 4=live؛ أول رابط في `stream_source` → `source_url` مع تحذير عند تعدد المصادر؛ بيانات `movie_propeties` → `vod_details`؛ `transcode_profile_id`، `tv_archive` (0–30 يوم)، `on_demand` من `streams_sys` |
| `streams` (type 5) + `series_episodes` | `episodes` | قنوات الحلقات تُستخدم لربط الحلقات فقط ولا تُدرج كـ streams؛ مواسم `series.seasons` → `seasons` (JSON أو أرقام) |
| `series` | `series` | `title` → `name`، `cover` → `cover_url`، إلخ |
| `users` | `subscribers` | `bouquet` (قائمة IDs) → مجموعة باقات مطابقة لحزمة قائمة أو حزمة `Legacy Bouquets <ids>` مُولَّدة؛ `member_id` → `reseller_id`؛ `play_token` يُنقل مع اقتطاع 32 حرفاً وتحذير؛ `exp_date<=0` → بلا انتهاء |
| `mag_devices` | `mag_devices` | تطبيع MAC (`AA:BB:...`)؛ `token_hash` يبقى NULL لأن جلسات MAG الجديدة تُصدر توكن عند أول Handshake؛ الأجهزة ذات MAC غير صالح أو مشترك مجهول تُتخطّى مع تحذير |
| `enigma2_devices` | `enigma_devices` | `device_key` = `key_auth` ثم `token` ثم MAC ثم `legacy-e2-<id>`؛ التعارضات تُحلّ بلاحقة |
| `epg` + `epg_data` | `epg_sources` + `epg_channels` + `epg_programmes` | قناة XMLTV لكل `channel_id` فريد؛ أسماء/أيقونات القنوات من `epg.data` إن وُجدت؛ تحديث عدّادات القنوات/البرامج لكل مصدر |
| `blocked_ips` / `blocked_user_agents` | `blocked_entities` | `kind=ip/ua`، idempotent عبر (kind+pattern) |
| `settings` | `settings` (key/value) | `disallow_2nd_ip_con` → `security.anti_share_*`؛ flood → `security.flood_limit_per_minute`؛ مفاتيح مختارة → `legacy.*`؛ قيم `security.*` الافتراضية فقط تُستبدل بالقيم القديمة، وما عدّله المشغّل يبقى |
| `cronjobs` | — | لا يوجد جدول مكافئ؛ يُبلَّغ عنها كتحذير لإعادة إنشاء الجداول المكافئة (EPG/نسخ احتياطي) في المنظومة الجديدة |
| `streams_sys`، `user_activity*`، `client_logs` | — | حالة تشغيل لحظية لا تُنقل؛ `streamd` يبدأ نظيفاً والجلسات تُبنى من جديد |

## 4. كلمات المرور والرموز

- الصيغ المدعومة في `VerifyPassword`: Argon2id، bcrypt (`$2a$`/`$2b$`/`$2y$`)، `plain:`، `md5:`، `sha1:`، `sha256:`، وسلاسل hex مجردة بطول 32/40/64.
- الترحيل يحوّل كلمة المرور القديمة إلى وسم صريح (`md5:...`، `sha256:...`، `plain:...`)؛ كلمة المرور الفارغة تصبح `disabled:` (حساب معطّل للدخول حتى إعادة التعيين)؛ أي صيغة غير معروفة تبدأ بـ `$` تبقى كما هي مع تحذير بضرورة إعادة التعيين.
- عند أول تسجيل دخول ناجح (موظف عبر `/api/v1/auth/login` أو مشترك عبر واجهات Xtream) تُجزّأ كلمة المرور بـ Argon2id ويُحدَّث الصف. الحسابات المعطّلة أو المنتهية لا تُعاد تجزئتها.
- `play_token` يُنقل كما هو للتوافق مع الروابط القائمة (مع اقتطاعه إلى 32 حرفاً عند الحاجة).

## 5. تشغيل الأداة

محلياً:

```bash
# تقرير تجريبي (dry-run) دون أي تغيير + تطبيق migrations الهدف أولاً إن لزم
go run ./cmd/migrate \
  --source-dsn "user:pass@tcp(127.0.0.1:3306)/xtream_iptvpro?parseTime=true&charset=utf8mb4&loc=UTC" \
  --target-dsn "xtream:pass@tcp(127.0.0.1:3306)/xtream?parseTime=true&multiStatements=true&charset=utf8mb4&loc=UTC" \
  --migrate-target --migrations-dir migrations \
  --dry-run --report migration-report.json

# التطبيق الفعلي
go run ./cmd/migrate --source-dsn ... --target-dsn ... --apply --source-label prod-2026-12
```

عبر Docker (خدمة `migrate` تحت بروفايل `tools`):

```bash
docker compose --profile tools run --rm migrate \
  --source-dsn "user:pass@tcp(host.docker.internal:3306)/xtream_iptvpro?parseTime=true&charset=utf8mb4&loc=UTC" \
  --dry-run --report /tmp/report.json
```

- المتغيرات البديلة: `MIGRATE_SOURCE_DSN`، `MIGRATE_TARGET_DSN` (أو `DB_DSN`)، `MIGRATE_SOURCE_LABEL`، `MIGRATIONS_DIR`.
- الخيارات: `--apply` (افتراضياً dry-run)، `--dry-run`، `--migrate-target` لتطبيق migrations الهدف، `--json`، `--report <file>`، `--source-label <label>`.
- رمز الخروج غير صفري عند فشل الترحيل أو وجود أي قسم فيه `Failed > 0` (مثل أجهزة MAG بمشترك محذوف أو نوافذ EPG غير صالحة — تُتخطّى مع تحذير).
- التسجيل: كل تشغيل `--apply` يضيف صفاً في `migration_runs`.

## 6. خطوات التشغيل في الإنتاج

1. أخذ نسخة احتياطية كاملة (`mysqldump --single-transaction` + tar لمجلد `/home/xtreamcodes/iptv_xtream_codes`) والاحتفاظ بها.
2. تشغيل `migrate --dry-run --report report.json` على نسخة من الهدف؛ مراجعة الأعداد والتحذيرات (تعارضات الأسماء، مصادر متعددة، كلمات مرور غير مدعومة، cronjobs، أجهزة يتيمة).
3. تشغيل `migrate --apply --source-label ...` والتحقق من `migration_runs` والتقرير.
4. تحقق آلي:
   - عدد المستخدمين/الاشتراكات/القنوات/البوكيهات مقابل القديم.
   - عيّنات عشوائية: دخول عميل عبر `player_api.php` وتحديث التجزئة إلى Argon2id في DB.
   - اختبار تشغيل قناة Live من كل سيرفر LB ووصول `/live/...`.
   - فحص EPG (`xmltv.php`) و`get.php` (M3U).
5. إعادة إنشاء الجداول القديمة المهمة (EPG import، نسخ احتياطي) في المنظومة الجديدة.
6. تبديل حركة العملاء (DNS/منافذ) تدريجياً مع مراقبة الأخطاء؛ إعادة تشغيل `migrate --apply` آمنة لو تكررت.
7. إيقاف النظام القديم بعد فترة سماح والاحتفاظ بالنسخ.

## 7. اختبار التكامل

```bash
XTREAM_MIGRATE_SOURCE_DSN=".../legacy_copy?parseTime=true&charset=utf8mb4&loc=UTC" \
XTREAM_MIGRATE_TARGET_DSN=".../migration_target?parseTime=true&multiStatements=true&charset=utf8mb4&loc=UTC" \
  go test ./internal/migrate -run TestRunIntegration -v
```

الاختبار يفرّغ قاعدة الهدف، يطبّق migrations و`Bootstrap`، ثم يتحقق من: عدم تغيير dry-run لقاعدة الهدف، سلامة الروابط بعد `--apply`، تسجيل `migration_runs`، وعدم إدخال/تحديث أي صف عند إعادة التشغيل.

## 8. مخاطر الترحيل

| الخطر | التخفيف |
|---|---|
| صيغ كلمات مرور قديمة غير معروفة | دعم Argon2id/bcrypt/MD5/SHA1/SHA256/plain + تحذير وإبقاء الهاش + إعادة تعيين |
| كلمة مرور فارغة | وسم `disabled:` يمنع الدخول حتى إعادة التعيين |
| تعارض أسماء المستخدمين/البوكيهات | تبني الصفوف المحلية غير المرتبطة أو إضافة لاحقة ` (legacy <id>)` |
| اشتراكات بلا بوكيهات | حزمة بلا بوكيهات تعني — وفق قواعد النطاق الحالية — وصولاً غير مقيّد؛ يُنبَّه عليها في التقرير |
| أجهزة MAG/Enigma يتيمة أو MAC خاطئ | تُتخطّى مع تحذير وتُحفظ البقية |
| EPG بنوافذ زمنية غير صالحة | يُتخطّى البرنامج مع تحذير |
| مصادر متعددة للقناة | يُستورد المصدر الأول مع تحذير لإضافة البقية يدوياً |
| إعدادات أمنية معدّلة مسبقاً في الهدف | لا تُستبدل إلا القيم الافتراضية المزروعة |
| cronjobs القديمة | لا تُنفَّذ تلقائياً؛ تُذكر في التقرير لإعادة إنشائها |
| PIDs/جلسات قديمة | لا تُنقل؛ `streamd` يبدأ نظيفاً |
