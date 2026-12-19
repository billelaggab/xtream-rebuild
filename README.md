# Xtream Rebuild

إعادة بناء حديثة (Clean-room) لمنظومة **Xtream UI / Xtream Codes Reborn** مع الحفاظ على توافق كامل مع العملاء القدامى.

> **الحالة:** المراحل 0–4 **منجزة ومختبرة محلياً** (التحقق النهائي على نسخة DB قديمة حقيقية مؤجّل حتى توفر الخادم): لوحة إدارة Next.js، API بـ Go، `streamd` مع FFmpeg، MariaDB، وnginx. يشمل ذلك توافق العملاء (`player_api.php`، `get.php`، `xmltv.php`، `portal.php` لـ MAG، `enigma2.php`)، VOD/Series/EPG مع **متصفح ملفات من الخادم** لاختيار أفلام VOD وحلقات المسلسلات وبثّها محلياً بدعم Range، لوحة الإدارة الكاملة ومنطقة الريسلر، تعدد سيرفرات LB مع تليمتري، بروفايلات ترميز، on-demand، TV Archive/timeshift، أمان (حظر IP/UA، Flood، مكافحة المشاركة، ثقة `X-Forwarded-For` محدودة بالوسطاء الموثوقين)، `/metrics` + لوحة صحة، أداة الترحيل `cmd/migrate` (dry-run/apply/idempotent/ترقية كلمات المرور إلى Argon2id)، سكربتات النسخ الاحتياطي/الاستعادة/التثبيت/التحديث، اختبارات عقد Golden لكل واجهات التوافق، واختبارات أمان وحمل (`cmd/loadtest`) — انظر [`docs/05-migration.md`](docs/05-migration.md)، [`docs/06-roadmap.md`](docs/06-roadmap.md) و[`docs/08-operations.md`](docs/08-operations.md).

---

## القرارات المعتمدة

| المحور | القرار |
|---|---|
| النطاق | بديل كامل على مراحل (لوحة إدارة + API + محرك بث + مثبت حديث) |
| الخادم | **Go** |
| الواجهة | **React / Next.js** |
| قاعدة البيانات | **MariaDB** |
| التشغيل | **Docker Compose** |
| التوافق | عملاء Xtream + M3U + XMLTV + Stalker/MAG + Enigma2 + ترحيل قاعدة البيانات القديمة |

## مبادئ المشروع

1. **Clean-room:** لا نعيد استخدام أي كود PHP مبهم (`goto`/ionCube) ولا أي ثنائيات قديمة (PHP 7.2.3، nginx 1.14/1.16، FFmpeg قديم). تُستخرج المواصفات فقط ثم يُكتب الكود من الصفر.
2. **توافق العميل أولاً:** شكل استجابات `player_api.php` و`get.php` و`xmltv.php` و`portal.php` هو العقد الثابت، وليس شكل قاعدة البيانات القديمة.
3. **الأمان افتراضياً:** كلمات مرور حديثة، صلاحيات دقيقة، أسرار خارج الكود، بلا مفاتيح XOR ثابتة، وبلا أوامر shell قابلة للحقن.
4. **الرصد والاسترجاع:** كل عملية بث لها حالة وheartbeat وحدود موارد، وكل تغيير إداري يُسجَّل في Audit Log.
5. **شرائح عمودية:** كل مرحلة تنتج شيئاً يعمل من طرف إلى طرف وقابلاً للاختبار.

---

## خريطة الوثائق

| الملف | المحتوى |
|---|---|
| [`docs/00-spec.md`](docs/00-spec.md) | نطاق المنتج، الشخصيات، المتطلبات الوظيفية وغير الوظيفية |
| [`docs/01-architecture.md`](docs/01-architecture.md) | المعمارية العامة، المكوّنات، تدفقات الطلبات، Docker Compose، الأمان |
| [`docs/02-data-model.md`](docs/02-data-model.md) | نموذج البيانات الجديد وجرد جداول النظام القديم (53 جدولاً) |
| [`docs/03-api.md`](docs/03-api.md) | عقود API للعملاء القدامى + واجهة الإدارة الجديدة |
| [`docs/04-streaming.md`](docs/04-streaming.md) | محرك البث، FFmpeg، nginx-rtmp، موازنة الأحمال، المراقبة |
| [`docs/05-migration.md`](docs/05-migration.md) | الترحيل من `xtream_iptvpro` وملف `config` القديم |
| [`docs/06-roadmap.md`](docs/06-roadmap.md) | المراحل، معايير القبول، والمخرجات |
| [`docs/07-legacy-inventory.md`](docs/07-legacy-inventory.md) | نتائج فحص المستودع الأصلي وملفات Releases |
| [`docs/08-operations.md`](docs/08-operations.md) | التثبيت الإنتاجي، التحديث، النسخ الاحتياطي/الاستعادة، المراقبة، الأمان، واختبار الحمل |

---

## التشغيل السريع (Docker Compose)

المتطلبات: Docker Engine + Docker Compose v2 فقط.

```bash
cp .env.example .env
# عدّل الأسرار في .env قبل أي نشر حقيقي
docker compose up -d --build
```

ثم:

| الخدمة | العنوان |
|---|---|
| لوحة الإدارة | `http://localhost:8080/` (يحوّل إلى `/login`) |
| تسجيل الدخول الافتراضي | `admin` / قيمة `BOOTSTRAP_ADMIN_PASSWORD` في `.env` |
| `player_api.php` | `http://localhost:8080/player_api.php?username=...&password=...` |
| `get.php` (M3U) | `http://localhost:8080/get.php?username=...&password=...&type=m3u_plus&output=m3u8` |
| بث HLS | `http://localhost:8080/live/<user>/<pass>/<stream_id>.m3u8` |
| فحص الصحة | `http://localhost:8080/healthz` و`/readyz` |

> إذا كان المنفذ `8080` مستخدماً على الخادم، غيّر `EDGE_HTTP_PORT` و`PUBLIC_HTTP_PORT` معاً في `.env` (مثلاً `8090`) وأعد `docker compose up -d`. يجب أن يبقى `PUBLIC_HOST` هو عنوان الخادم الذي سيستخدمه العملاء.

### خطوات أول اختبار بث

1. من اللوحة: **التصنيفات** ← أنشئ تصنيفاً (مثلاً News / live).
2. **الباقات (Bouquets)** ← أنشئ باقة وأضف إليها القناة.
3. **الحزم** ← أنشئ حزمة (عدد اتصالات + المدة) واربط الباقة بها.
4. **القنوات والبث** ← أضف قناة Live برابط مصدر (مثل `http://example.com/live.m3u8` أو ملف محلي داخل حاوية `streamd`) ثم اضغط **تشغيل**؛ سيستلم `streamd` الأمر عبر `/internal/streamd/desired` ويشغّل FFmpeg ويبث مقاطع HLS إلى مسار مشترك.
5. **المشتركون** ← أنشئ مشتركاً واربطه بالحزمة (تُولَّد كلمة مرور إن لم تُدخل واحدة).
6. شغّل الرابط في VLC أو أي عميل Xtream، وراقب **الجلسات النشطة** و**لوحة القيادة**.

> ملاحظة: `streamd` يدير مصادر الشبكة (HTTP/HLS/RTMP) أو مسارات ملفات محلية داخل حاويته. أي مسار ملف محلي يجب أن يكون متاحاً داخل حاوية `streamd`.

### اختيار ملفات الأفلام والمسلسلات من الخادم

يمكن اختيار مصدر الفيلم أو حلقة المسلسل من ملفات موجودة على الخادم بدلاً من كتابة رابط، تماماً كما في Xtream UI:

1. ضع ملفات الوسائط في مجلد على المضيف (افتراضياً `./media` بجوار `docker-compose.yml`)، ويُربَط هذا المجلد **للقراءة فقط** داخل حاوية `api` على `/media`.
2. اضبط `MEDIA_ROOTS` في `.env` بصيغة `مفتاح=مسار[...]`، مثل `MEDIA_ROOTS=movies=/media/movies,series=/media/series` (أو ابقَ على `media=/media` لعرض كل المجلد). يمكن تقييد الامتدادات عبر `MEDIA_EXTENSIONS`.
3. من اللوحة: **الأفلام (VOD)** أو نموذج إضافة حلقة في **المسلسلات** ← اضغط **اختيار من الخادم** ← تنقّل بين المجلدات واختر الملف. يُملأ حقل المصدر تلقائياً بصيغة `file://…` وتُضبط الصيغة والاسم من الملف.
4. عند التشغيل عبر `/movie/<user>/<pass>/<id>.<ext>` أو `/series/<user>/<pass>/<id>.<ext>`: الملفات المحلية تُبَثّ مباشرةً من الـ API مع دعم `Range` و`HEAD` (بدون تحويل)، بينما الروابط البعيدة تُعيد التحويل `302` كما سابقاً. المتصفح يحصر الوصول داخل `MEDIA_ROOTS` ويرفض `..` وأي رابط رمزي يخرج خارج الجذر.

### الترحيل من Xtream UI القديم

أداة `cmd/migrate` تستورد قاعدة `xtream_iptvpro` دون تعديلها، مع تقرير dry-run افتراضي وتشغيل idempotent عبر `legacy_id`، وترقية كلمات المرور القديمة إلى Argon2id عند أول دخول ناجح:

```bash
# dry-run (لا يكتب شيئاً) — أضف --migrate-target لتطبيق migrations الهدف أولاً
go run ./cmd/migrate --source-dsn "..." --target-dsn "..." --migrate-target --dry-run --report reports/migration.json
# apply
go run ./cmd/migrate --source-dsn "..." --target-dsn "..." --apply --source-label prod-2026-12
# أو عبر Docker (بروفايل tools)
docker compose --profile tools run --rm migrate --dry-run --report /reports/migration.json
```

التفاصيل الكاملة (خريطة التحويل، الصيغ المدعومة، المخاطر) في [`docs/05-migration.md`](docs/05-migration.md).

### الأسرار والإعدادات

كل شيء يُضبط عبر متغيرات البيئة في `.env` (انظر `.env.example`): كلمة مرور قاعدة البيانات، كلمة مرور المشرف الأولية، `INTERNAL_TOKEN` (بين `api` و`streamd`)، و`PUBLIC_HOST`/`PUBLIC_HTTP_PORT` (العنوان المُعلن لعملاء IPTV)، و`MEDIA_ROOTS`/`MEDIA_HOST_DIR`/`MEDIA_EXTENSIONS` لمكتبة الوسائط. القيم الافتراضية في `docker-compose.yml` **للتطوير فقط**.

### التطوير المحلي بدون Docker

```bash
# API (يتطلب MariaDB 11.x)
go run ./cmd/api
# streamd (يتطلب ffmpeg في PATH)
go run ./cmd/streamd
# الواجهة
cd web && npm install && npm run dev
```

المتغيرات المهمة: `API_ADDR`, `DB_DSN`, `MIGRATIONS_DIR`, `HLS_DIR`, `PUBLIC_HOST`, `PUBLIC_HTTP_PORT`, `INTERNAL_TOKEN`, `BOOTSTRAP_ADMIN_USER`, `BOOTSTRAP_ADMIN_PASSWORD`, `TRUSTED_PROXIES`, `MEDIA_ROOTS`, `MEDIA_EXTENSIONS` للـ API؛ و`API_URL`, `INTERNAL_TOKEN`, `HLS_DIR`, `FFMPEG_BIN`, `POLL_INTERVAL`, `HEARTBEAT_INTERVAL` لـ streamd.

### الاختبارات

```bash
go test ./cmd/... ./internal/...        # وحدات Go
go vet ./cmd/... ./internal/...         # تحليل ساكن
# اختبار E2E كامل ضد MariaDB حقيقية (يُعيد تهيئة الجداول في قاعدة الاختبار):
XTREAM_E2E_DSN="xtream:pass@tcp(127.0.0.1:3306)/xtream_test?parseTime=true&multiStatements=true&charset=utf8mb4" \
  go test ./internal/api -run 'TestEndToEnd|TestGoldenLegacyContracts' -v
# إعادة توليد ملفات العقد الذهبية بعد تغيير مقصود في الاستجابات:
XTREAM_UPDATE_GOLDEN=1 XTREAM_E2E_DSN="..." \
  go test ./internal/api -run TestGoldenLegacyContracts
# اختبار ترحيل كامل (يفرّغ قاعدة الهدف؛ يتطلب نسخة قديمة وقاعدة هدف منفصلة):
XTREAM_MIGRATE_SOURCE_DSN="..." XTREAM_MIGRATE_TARGET_DSN="..." \
  go test ./internal/migrate -run TestRunIntegration -v
# اختبار حمل ضد نشر يعمل (player_api + get.php):
go run ./cmd/loadtest -base http://127.0.0.1:8080 \
  -user demo_viewer -pass demo-pass-123 -mode mixed -concurrency 500 -duration 60s
cd web && npm run build                 # بناء الواجهة
```

ما يغطيه اختبار E2E (`TestEndToEndPhase1/2/3/4`): تسجيل الدخول + CSRF، CRUD للتصنيفات/القنوات/الباقات/الحزم/المشتركين، أوامر التشغيل/الإيقاف، عقد `desired` و`heartbeat` لـ streamd، استجابات `player_api.php` و`get.php`، تسليم `m3u8`/`.ts`، فرض حد الاتصالات، رفض اجتياز المسارات، VOD/Series/EPG/XMLTV، الريسلر والتذاكر، تعدد السيرفرات والتليمتري، بروفايلات الترميز، MAG (`portal.php`) وEnigma2 (`enigma2.php`)، الحظر/Flood/مكافحة المشاركة، `/stream-auth/*` و`/metrics`، ودخول كلمات المرور القديمة (MD5/SHA/bcrypt/plain) مع ترقيتها إلى Argon2id. اختبار `TestEndToEndPhase4SecurityHardening` يغطي أعلام الكوكي، CSRF، غلاف الأخطاء، صلاحيات الأدوار، توكن المسارات الداخلية، ثقة `X-Forwarded-For`/`X-Real-IP`، تسريب المقاييس، والحقن/اجتياز المسارات. اختبار `TestEndToEndMediaSelection` يغطي متصفح ملفات الخادم (`/api/v1/media/roots` و`/api/v1/media/browse`)، رفض اجتياز المسارات، وبثّ VOD والحلقات المحلية مع `Range` و`HEAD`. اختبار `TestGoldenLegacyContracts` يثبّت شكل كل واجهات التوافق في `internal/api/testdata/golden/`. اختبار التكامل `TestRunIntegration` يغطي dry-run وapply وإعادة التشغيل idempotent للترحيل. أداة `cmd/loadtest` تقيس الإنتاجية (RPS) وزمن الاستجابة p50/p95/p99 وتوزيع أكواد الحالة.

---

## الهيكل الحالي للمستودع

```text
xtream-rebuild/
├── cmd/
│   ├── api/              # خادم HTTP: REST إداري + واجهات Xtream القديمة + /internal/streamd
│   ├── loadtest/         # أداة اختبار حمل لعملاء player_api/get.php (RPS + كمون + أكواد حالة)
│   ├── migrate/          # أداة ترحيل xtream_iptvpro (dry-run/apply/idempotent)
│   └── streamd/          # Agent البث: polling للأهداف + heartbeat + إدارة عمليات FFmpeg/HLS
├── internal/
│   ├── api/              # المسارات، الوسائط (auth/CSRF/logging)، المعالجات
│   ├── auth/             # Argon2id + توافق صيغ قديمة (bcrypt/md5/sha1/sha256/plain)، جلسات، رموز
│   ├── domain/           # نماذج المجال
│   ├── migrate/          # خطوات الترحيل والتقارير والتحويلات
│   └── platform/         # config، db + migrations runner
├── web/                  # Next.js 16 + React 19 + Tailwind v4 (واجهة إدارة عربية RTL)
├── migrations/           # 0001_init.sql … 0004_phase4.sql (MariaDB 11.4)
├── nginx/edge.conf       # نقطة الدخول: /api، /live، player_api.php، get.php، واجهة الويب
├── nginx/rtmp.conf       # بروفايل rtmp الاختياري: nginx-rtmp + hooks المصادقة
├── docs/                 # وثائق المرحلة 0 والمعمارية
├── Dockerfile.api
├── Dockerfile.migrate
├── Dockerfile.streamd
├── docker-compose.yml
├── Makefile
└── .env.example
```

### أبرز ما هو منجز (المراحل 1–3)

- **API إداري** (`/api/v1/...`): دخول/خروج/`me`، لوحة قيادة، تصنيفات، قنوات (CRUD + تشغيل/إيقاف + إسناد سيرفر/بروفايل ترميز/on-demand/أرشيف)، VOD/Series/EPG، **متصفح ملفات الخادم** (`/api/v1/media/roots` و`/api/v1/media/browse`) لاختيار مصادر الأفلام والحلقات وبثّها المحلي مع Range، باقات، حزم، مشتركون، سيرفرات مع تليمتري واختبار اتصال، ريسيلر وتذاكر، أدوار وصلاحيات، أجهزة MAG/Enigma2، حظر وأحداث أمنية، صحة، إعدادات، جلسات نشطة، سجلات تدقيق.
- **أمان**: Argon2id، جلسات مشرفين مخزّنة كتجزئات SHA-256 مع كوكي `HttpOnly` + `SameSite=Lax`، إلزام `X-CSRF-Token` للطلبات غير GET عند المصادقة بالكوكي، صلاحيات أدوار، حظر IP/UA، حد Flood، مكافحة مشاركة الحساب، وتوكن داخلي لمسارات `/internal/*` و`/stream-auth/*`.
- **توافق Xtream**: `player_api.php` كامل، `panel_api.php`، `get.php` (M3U/M3U Plus)، `xmltv.php`، تسليم `/live` و`/movie` و`/series` و`/timeshift`، `portal.php` (MAG/Stalker) و`enigma2.php`.
- **البث**: `streamd` يستعلم API حسب السيرفر، يشغّل FFmpeg (نسخ أو ترميز وفق بروفايل)، يدعم on-demand وTV Archive، يعيد التشغيل بتراجع أسي، يوقف العمليات بأمان، ويرسل نبضات مع تليمتري السيرفر والعمليات. بروفايل `rtmp` اختياري لـ nginx-rtmp مع auth hooks.
- **الواجهة**: عربية RTL بتصميم «غرفة عمليات البث» الحديث (Next.js 16 + Tailwind v4 + أيقونات Lucide): شريط جانبي مجمّع حسب الأقسام، شريط علوي ثابت مع مسار الصفحة، وضع فاتح/داكن بتبديل فوري يُحفظ في المتصفح دون وميض عند التحميل، ومُبدّل خطوط محلي (Cairo افتراضياً، Tajawal، IBM Plex Sans Arabic) مع خط IBM Plex Mono للمسارات والمعرّفات. تشمل الصفحات: لوحة قيادة، القنوات، التصنيفات، الباقات، الحزم، المشتركون، السيرفرات، الترميز، أجهزة MAG/Enigma2، الأمان، الصحة، الجلسات النشطة، الريسلر، التذاكر، ومتصفح ملفات الخادم في صفحات الأفلام والمسلسلات. الخطوط مضمّنة محلياً عبر Fontsource (لا تعتمد على Google Fonts أثناء البناء).

### غير مشمول بعد (المرحلة 4)

- ~~أداة الترحيل من `xtream_iptvpro` مع dry-run~~ ✅ (جاهزة ومختبرة؛ اختبار نسخة حقيقية يتطلب نسخة DB القديمة).
- ~~النسخ الاحتياطي/الاستعادة + cron، سكربت التثبيت الإنتاجي ووثائق النشر، اختبارات الحمل والأمان، واختبارات العقد (Golden)~~ ✅ (منجزة؛ يبقى التحقق النهائي على نسخة DB قديمة حقيقية وعلى الخادم).
- القلب التلقائي للقنوات بين السيرفرات عند فشل السيرفر.

التفاصيل الكاملة في [`docs/06-roadmap.md`](docs/06-roadmap.md).
