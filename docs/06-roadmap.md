# 06 — خطة التنفيذ

## المرحلة 0 — المواصفات والمعمارية ✅
- [x] فحص المستودع الأصلي وملفات Releases.
- [x] توثيق النطاق، المعمارية، نموذج البيانات، API، البث، الترحيل.
- [x] مراجعة/اعتماد الوثائق قبل بدء الكود.

## المرحلة 1 — MVP عمودي ✅ (منجزة ومختبرة)
**الهدف:** قناة IPTV واحدة تعمل من طرف إلى طرف عبر Docker Compose.

- [x] تهيئة المستودع: `go.mod`, هيكل `cmd/` و`internal/`, `web/` Next.js, `.gitignore`, `Makefile`.
- [x] `docker-compose.yml`: db (MariaDB)، redis، api، streamd، web، edge (nginx).
- [x] ترحيلات MariaDB الأولى: roles/staff/subscribers/packages/bouquets/streams/servers/sessions/settings.
- [x] Auth + RBAC أساسي + جلسات (Argon2id، كوكي HttpOnly، CSRF).
- [x] CRUD إداري: سيرفر، فئة، قناة (Stream)، بوكيه، باقة، مشترك + لوحة إدارة Next.js.
- [x] `GET /player_api.php` (بدون action + `get_live_categories` + `get_live_streams`) و`GET /get.php` (M3U).
- [x] `streamd` بسيط: تشغيل/إيقاف FFmpeg لقناة Live + heartbeat + تسجيل الحالة + إعادة تشغيل تلقائية.
- [x] nginx edge: توجيه `/api/` و`/live/` و`player_api.php` و`get.php` إلى API، وحجب `/internal/`.
- [x] اختبار E2E: إنشاء مشترك → جلب M3U → تشغيل قناة HLS (تم التحقق عبر curl/ffprobe وعلى خادم Docker فعلي).
- **معيار القبول:** ✅ مستخدم يستطيع تنزيل M3U ومشاهدة قناة حية، والمدير يستطيع إيقاف/تشغيل القناة ورؤية حالتها.

> ملاحظة: تم تنفيذ حد الاتصالات والجلسات النشطة وسجلات التدقيق ضمن المرحلة 1 فعلياً، وليست مؤجلة للمرحلة 2.

## المرحلة 2 — كتالوج وواجهة العملاء ✅ (منجزة ومختبرة)
- [x] VOD + Series + الفئات والمواسم والحلقات.
- [x] EPG: استيراد XMLTV + `xmltv.php` + `get_short_epg` + `get_simple_data_table`.
- [x] `player_api.php` كامل: VOD/series info.
- [x] لوحة الإدارة الكاملة (Next.js): جداول، بحث، فلاتر، نماذج، صلاحيات.
- [x] منطقة الريسلر: مستخدمون، أرصدة، باقات، تذاكر.
- [x] `panel_api.php`.
- **معيار القبول:** تطبيق مثل TiviMate يعمل مع كل أفعال player_api وM3U وEPG.

## المرحلة 3 — البث المتقدم والأجهزة ✅ (منجزة ومختبرة)
- [x] LB متعدد السيرفرات: إسناد القنوات لسيرفر (`server_id`)، heartbeat/تليمتري (CPU/ذاكرة/شبكة/جلسات)، `max_streams`/`weight`، واختبار اتصال (`POST /api/v1/servers/{id}/test`).
  - ملاحظة: القلب التلقائي لقناة إلى سيرفر آخر عند فشل السيرفر غير منفّذ بعد؛ إعادة تشغيل FFmpeg محلياً داخل `streamd` مع Backoff.
- [x] RTMP/HTTP-FLV + nginx-rtmp + auth hooks (بروفايل Compose اختياري `rtmp`؛ يتطلب ضبط `internal_token` و`rtmp.publish_token`).
- [x] Timeshift / TV Archive: خرج HLS ثانٍ في `HLS_DIR/timeshift/<streamID>` وتسليم `/timeshift/<user>/<pass>/<duration>/<file>`.
- [x] Transcoding profiles + on-demand + always-on: `transcoding_profiles` CRUD، تطبيق `-c:v/-preset/-b:v/-vf/-c:a/-b:a`، تشغيل عند الطلب عبر ملف الطلب ومهلة خمول `ON_DEMAND_IDLE_TIMEOUT`.
- [x] MAG/Stalker (`portal.php`) + إدارة الأجهزة: Handshake + توكن مخزّن مجزّأً، `get_profile`, `get_account_info`, `get_genres`, `get_all_channels`, `get_ordered_list`, `create_link`, VOD/Series/EPG، تغليف `{js:...}`.
- [x] Enigma2 (`enigma2.php`) + إدارة الأجهزة: HTTP Basic أو `username/password`، تتبّع `device_key`، أفعال Live/VOD/Series بصيغة XML.
- [x] كشف المشاركة/Flood/Block IP/UA + ISP/Geo: `security.*` settings، `blocked_entities`، `security_events`، عدّادات في `/metrics` وملخص أمني.
- [x] مراقبة: Prometheus `/metrics` + لوحة صحة (`/api/v1/health`) تعرض السيرفرات والعمليات والجلسات.
- **معيار القبول:** ✅ بث يعمل عبر أكثر من سيرفر LB (إسناد + heartbeat + تليمتري مُتحقق في E2E)، وعميل MAG محاكى يسجّل ويكمل Handshake ويتصفح القنوات وينشئ رابط تشغيل، واختبار E2E للمرحلة 3 (`TestEndToEndPhase3`) أخضر.

## المرحلة 4 — الترحيل والتشغيل الإنتاجي (2–3 أسابيع)
- [x] أداة `migrate` مع dry-run/apply وتقارير JSON، idempotent عبر `legacy_id` (مختبرة على قاعدة fixture شاملة بما فيها ترقية كلمات المرور).
- [ ] اختبار ترحيل نسخة حقيقية من `xtream_iptvpro` (يتطلب نسخة DB القديمة من الخادم).
- [x] نسخ احتياطي/استعادة + cron/Scheduler: `scripts/backup.sh`، `scripts/restore.sh`، وتوثيق الجدولة في `docs/08-operations.md`.
- [x] سكربت تثبيت إنتاجي + وثائق نشر + مراقبة: `scripts/install.sh`، `scripts/update.sh`، `docs/08-operations.md` (صحة/مقاييس/تنبيهات).
- [x] اختبارات حمل (آلاف الاتصالات) واختبارات أمنية: `cmd/loadtest` + `TestEndToEndPhase4SecurityHardening` (كوكي/CSRF/أدوار/مسارات داخلية/ثقة الوكيل/حقن/اجتياز مسارات).
- [x] اختبارات عقد (Golden) لكل استجابات التوافق: `TestGoldenLegacyContracts` + `internal/api/testdata/golden/` (player_api، panel_api، get.php، xmltv، portal، enigma2، التحويلات).
- [x] تشديد أمني إضافي: ثقة `X-Forwarded-For`/`X-Real-IP` مقصورة على `TRUSTED_PROXIES` مع تجاهل مدخلات العميل المزيفة، وتغطية اختبارات وحدة وتكامل.
- **معيار القبول:** الانتقال من نظام قديم إلى الجديد مع الحفاظ على المستخدمين والقنوات والقدرة على الرجوع.

## المرحلة 5 — استكمال تكافؤ الخصائص مع Xtream UI ⏳ (مؤجلة للتنفيذ لاحقاً)
**الهدف:** تغطية الخصائص الإدارية/التشغيلية الثانوية في لوحة Xtream UI القديمة التي لم تدخل في المراحل 0–4.
التفاصيل الكاملة (الوصف، المطلوب، معايير القبول، الترتيب المقترح) في [`10-feature-parity.md`](10-feature-parity.md).

- [ ] **FP-01** التعديل والحذف الجماعي للمشتركين والقنوات والأفلام والمسلسلات والحلقات (P1).
- [ ] **FP-02** صفحة إعدادات النظام الشاملة فوق `/api/v1/settings` (P1).
- [ ] **FP-03** لوحة الريسلر المستقلة: رصيد، سجل أرصدة، إدارة مشتركيه وتذاكره (P1).
- [ ] **FP-04** صفحات سجلات النشاط والاتصالات واستخدام IP وسجل التدقيق (P1).
- [ ] **FP-05** ترتيب القنوات وعناصر الباقات وانعكاسه على M3U/API (P1).
- [ ] **FP-06** أدوات القنوات (استبدال DNS جماعي، نقل بين السيرفرات) وسجلات البث (P1).
- [ ] **FP-07** مراقبة عمليات FFmpeg لكل سيرفر والتحكم بها (P1).
- [ ] **FP-08** الملف الشخصي وتغيير كلمة المرور والمصادقة الثنائية TOTP (P1).
- [ ] **FP-09** حظر ISP/ASN وقائمة IP المسموحة لنشر RTMP (P1).
- [ ] **FP-10** الريسلر الفرعي والتسلسل الهرمي متعدد المستويات (P2).
- [ ] **FP-11** Folder Watch للاستيراد التلقائي للأفلام والمسلسلات (P2).
- [ ] **FP-12** تكامل TMDB لجلب البيانات الوصفية والأغلفة (P2).
- [ ] **FP-13** القلب التلقائي والموازنة بين السيرفرات عند الفشل (P2).
- [ ] **FP-14** جدولة المهام الدورية (EPG، نسخ احتياطي، تنظيف السجلات) (P2).
- [x] **FP-15** محطات الراديو كوحدة مستقلة (P2) — منفّذ: نوع `radio`، جدول `radio_tracks`، API `/api/v1/radio`، تطبيع المقاطع إلى AAC مخزَّن ثم بث `/radio/` عبر `streamd` بقائمة concat متكررة، صفحة `/radio`، رفع أغلفة/صوتيات `/uploads/`، وترحيل الراديوهات القديمة إلى `radio`.
- [ ] **FP-16** تسجيل المستخدمين الذاتي (P3 — يتطلب بريداً وسياسة مكافحة إساءة).
- [ ] **FP-17** أدوات النسخ الاحتياطي/الاستعادة من اللوحة (P3 — تُغطّى حالياً بالسكربتات).

## أفكار لاحقة (خارج النطاق الحالي)
- تطبيق إدارة موبايل، إشعارات، تقارير مالية متقدمة، رب multi-tenant، سوق إضافات.
