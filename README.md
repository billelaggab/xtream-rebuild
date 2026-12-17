# Xtream Rebuild

إعادة بناء حديثة (Clean-room) لمنظومة **Xtream UI / Xtream Codes Reborn** مع الحفاظ على توافق كامل مع العملاء القدامى.

> **الحالة:** المرحلة 1 — **MVP عمودي يعمل من طرف إلى طرف**: لوحة إدارة Next.js، API بـ Go، `streamd` مع FFmpeg، MariaDB، وnginx. التوافق مع `player_api.php` و`get.php` وتشغيل بث Live عبر HLS مُختبر محلياً. المراحل التالية (VOD/Series/EPG، MAG/Stalker، Enigma2، الترحيل من القديم) في [`docs/06-roadmap.md`](docs/06-roadmap.md).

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

### الأسرار والإعدادات

كل شيء يُضبط عبر متغيرات البيئة في `.env` (انظر `.env.example`): كلمة مرور قاعدة البيانات، كلمة مرور المشرف الأولية، `INTERNAL_TOKEN` (بين `api` و`streamd`)، و`PUBLIC_HOST`/`PUBLIC_HTTP_PORT` (العنوان المُعلن لعملاء IPTV). القيم الافتراضية في `docker-compose.yml` **للتطوير فقط**.

### التطوير المحلي بدون Docker

```bash
# API (يتطلب MariaDB 11.x)
go run ./cmd/api
# streamd (يتطلب ffmpeg في PATH)
go run ./cmd/streamd
# الواجهة
cd web && npm install && npm run dev
```

المتغيرات المهمة: `API_ADDR`, `DB_DSN`, `MIGRATIONS_DIR`, `HLS_DIR`, `PUBLIC_HOST`, `PUBLIC_HTTP_PORT`, `INTERNAL_TOKEN`, `BOOTSTRAP_ADMIN_USER`, `BOOTSTRAP_ADMIN_PASSWORD` للـ API؛ و`API_URL`, `INTERNAL_TOKEN`, `HLS_DIR`, `FFMPEG_BIN`, `POLL_INTERVAL`, `HEARTBEAT_INTERVAL` لـ streamd.

### الاختبارات

```bash
go test ./cmd/... ./internal/...        # وحدات Go
go vet ./cmd/... ./internal/...         # تحليل ساكن
# اختبار E2E كامل ضد MariaDB حقيقية (يُعيد تهيئة الجداول في قاعدة الاختبار):
XTREAM_E2E_DSN="xtream:pass@tcp(127.0.0.1:3306)/xtream_test?parseTime=true&multiStatements=true&charset=utf8mb4" \
  go test ./internal/api -run TestEndToEndPhase1 -v
cd web && npm run build                 # بناء الواجهة
```

ما يغطيه اختبار E2E: تسجيل الدخول + CSRF، CRUD للتصنيفات/القنوات/الباقات/الحزم/المشتركين، أوامر التشغيل/الإيقاف، عقد `desired` و`heartbeat` لـ streamd، استجابات `player_api.php` و`get.php`، تسليم `m3u8`/`.ts`، فرض حد الاتصالات، رفض اجتياز المسارات، وإبطال الجلسة عند الخروج.

---

## الهيكل الحالي للمستودع

```text
xtream-rebuild/
├── cmd/
│   ├── api/              # خادم HTTP: REST إداري + واجهات Xtream القديمة + /internal/streamd
│   └── streamd/          # Agent البث: polling للأهداف + heartbeat + إدارة عمليات FFmpeg/HLS
├── internal/
│   ├── api/              # المسارات، الوسائط (auth/CSRF/logging)، المعالجات
│   ├── auth/             # Argon2id، جلسات، رموز
│   ├── domain/           # نماذج المجال
│   └── platform/         # config، db + migrations runner
├── web/                  # Next.js 16 + React 19 + Tailwind v4 (واجهة إدارة عربية RTL)
├── migrations/           # 0001_init.sql (MariaDB 11.4)
├── nginx/edge.conf       # نقطة الدخول: /api، /live، player_api.php، get.php، وواجهة الويب
├── docs/                 # وثائق المرحلة 0 والمعمارية
├── Dockerfile.api
├── Dockerfile.streamd
├── docker-compose.yml
├── Makefile
└── .env.example
```

### ما هو منجز في المرحلة 1

- **API إداري** (`/api/v1/...`): دخول/خروج/`me`، لوحة قيادة، تصنيفات، قنوات (CRUD + تشغيل/إيقاف)، باقات (Bouquets)، حزم، مشتركون، سيرفرات، جلسات نشطة، سجلات تدقيق، إعدادات.
- **أمان**: Argon2id لكلمات مرور المشرفين والمشتركين، جلسات مشرفين مخزّنة كتجزئات SHA-256 مع كوكي `HttpOnly` + `SameSite=Lax`، إلزام `X-CSRF-Token` للطلبات غير GET عند المصادقة بالكوكي، وصلاحيات أدوار.
- **توافق Xtream**: `player_api.php` (بيانات الحساب، تصنيفات/قنوات Live، VOD/Series/EPG كأشكال فارغة مؤقتاً)، `get.php` (M3U/M3U Plus)، تسليم `/live/<user>/<pass>/<id>.m3u8|.ts` مع مصادقة المشترك، تحديد الاتصالات، وتحويل `.ts` إلى `.m3u8`.
- **البث**: `streamd` يستعلم API، يشغّل FFmpeg (نسخ بدون إعادة ترميز لمصادر Live، إعادة معدل للملفات المحلية)، يعيد التشغيل بتراجع أسي عند الفشل، يوقف العمليات بأمان، ويرسل نبضات مع حالة كل عملية.
- **الواجهة**: تسجيل دخول عربي RTL + لوحة قيادة + صفحات القنوات، التصنيفات، الباقات، الحزم، المشتركين، السيرفرات، الجلسات النشطة.

### غير مشمول بعد (مراحل لاحقة)

- محتوى VOD/Series/EPG حقيقي، نقاط Xtream كاملة لبقية الإجراءات.
- بروتوكول MAG/Stalker (`portal.php`) وEnigma2 (`enigma2.php`).
- RTMP ingest عبر nginx-rtmp، موازنة أحمال متعددة السيرفرات، EPG/XMLTV، الترحيل من قاعدة `xtream_iptvpro` القديمة، الفواتير، منطقة الريسلر.

التفاصيل الكاملة في [`docs/06-roadmap.md`](docs/06-roadmap.md).
