# 06 — خطة التنفيذ

## المرحلة 0 — المواصفات والمعمارية ✅ (الحالية)
- [x] فحص المستودع الأصلي وملفات Releases.
- [x] توثيق النطاق، المعمارية، نموذج البيانات، API، البث، الترحيل.
- [ ] مراجعة/اعتماد الوثائق قبل بدء الكود.

## المرحلة 1 — MVP عمودي (2–3 أسابيع)
**الهدف:** قناة IPTV واحدة تعمل من طرف إلى طرف عبر Docker Compose.

- [ ] تهيئة المستودع: `go.mod`, هيكل `cmd/` و`internal/`, `web/` Next.js, `.gitignore`, `Makefile`.
- [ ] `docker-compose.yml`: db (MariaDB)، redis، api، web، edge (nginx).
- [ ] ترحيلات MariaDB الأولى: roles/staff/subscribers/packages/bouquets/streams/servers/sessions/settings.
- [ ] Auth ++ RBAC أساسي + جلسات.
- [ ] CRUD إداري: سيرفر، فئة، قناة (Stream)، بوكيه، باقة، مشترك.
- [ ] `GET /player_api.php` (بدون action + `get_live_categories` + `get_live_streams`) و`GET /get.php` (M3U).
- [ ] `streamd` بسيط: تشغيل/إيقاف FFmpeg لقناة Live + heartbeat + تسجيل الحالة.
- [ ] nginx edge: rewrite روابط البث + auth hook.
- [ ] اختبار E2E: إنشاء مستخدم → جلب M3U → تشغيل قناة في VLC.
- **معيار القبول:** مستخدم يستطيع تنزيل M3U ومشاهدة قناة حية، والمدير يستطيع إيقاف/تشغيل القناة ورؤية حالتها.

## المرحلة 2 — كتالوج وواجهة العملاء (3–4 أسابيع)
- [ ] VOD + Series + الفئات والمواسم والحلقات.
- [ ] EPG: استيراد XMLTV + `xmltv.php` + `get_short_epg` + `get_simple_data_table`.
- [ ] `player_api.php` كامل: VOD/series info.
- [ ] لوحة الإدارة الكاملة (Next.js): جداول، بحث، فلاتر، نماذج، صلاحيات.
- [ ] منطقة الريسلر: مستخدمون، أرصدة، باقات، تذاكر.
- [ ] حد الاتصالات + الجلسات النشطة + سجلات.
- [ ] `panel_api.php`.
- **معيار القبول:** تطبيق مثل TiviMate يعمل مع كل أفعال player_api وM3U وEPG.

## المرحلة 3 — البث المتقدم والأجهزة (3–5 أسابيع)
- [ ] LB متعدد السيرفرات + جدولة + قلب عند الفشل.
- [ ] RTMP/HTTP-FLV + nginx-rtmp + auth hooks.
- [ ] Timeshift / TV Archive / Delay.
- [ ] Transcoding profiles + on-demand + always-on.
- [ ] MAG/Stalker (`portal.php`) + إدارة الأجهزة.
- [ ] Enigma2 (`enigma2.php`) + إدارة الأجهزة.
- [ ] كشف المشاركة/Flood/Block IP/UA + ISP/Geo.
- [ ] مراقبة: Prometheus metrics + لوحة صحة.
- **معيار القبول:** بث يعمل عبر أكثر من سيرفر LB، وعميل MAG حقيقي/محاكى يسجّل ويكمل Handshake ويتصفح القنوات.

## المرحلة 4 — الترحيل والتشغيل الإنتاجي (2–3 أسابيع)
- [ ] أداة `migrate` مع dry-run وتقارير.
- [ ] اختبار ترحيل نسخة حقيقية من `xtream_iptvpro`.
- [ ] نسخ احتياطي/استعادة + cron/Scheduler.
- [ ] سكربت تثبيت إنتاجي + وثائق نشر + مراقبة.
- [ ] اختبارات حمل (آلاف الاتصالات) واختبارات أمنية.
- [ ] اختبارات عقد (Golden) لكل استجابات التوافق.
- **معيار القبول:** الانتقال من نظام قديم إلى الجديد مع الحفاظ على المستخدمين والقنوات والقدرة على الرجوع.

## أفكار لاحقة (خارج النطاق الحالي)
- تطبيق إدارة موبايل، إشعارات، تقارير مالية متقدمة، رب multi-tenant، سوق إضافات.
