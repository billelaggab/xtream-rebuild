# Xtream Rebuild

إعادة بناء حديثة (Clean-room) لمنظومة **Xtream UI / Xtream Codes Reborn** مع الحفاظ على توافق كامل مع العملاء القدامى.

> **الحالة:** المرحلة 0 — المواصفات والمعمارية. لا يوجد كود تشغيل بعد.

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

## الهيكل المستقبلي للمستودع

```text
xtream-rebuild/
├── cmd/
│   ├── api/          # خادم HTTP: API الإدارة + واجهات التوافق + Auth hooks
│   ├── streamd/      # Agent يعمل على كل سيرفر بث ويدير FFmpeg محلياً
│   └── migrate/      # أداة ترحيل من Xtream القديم
├── internal/
│   ├── auth/
│   ├── accounts/
│   ├── catalog/
│   ├── streaming/
│   ├── devices/
│   ├── billing/
│   ├── settings/
│   └── platform/
├── web/              # Next.js: لوحة الإدارة + منطقة العميل/الريسلر
├── migrations/       # ترحيلات MariaDB
├── deploy/
│   ├── compose/      # Docker Compose للتطوير/الإنتاج
│   └── nginx/        # قوالب edge و rtmp
├── docs/
└── tests/
```

## الخطوة التالية

المرحلة 1 — **MVP عمودي**: Docker Compose + قاعدة بيانات + دخول إدارة + إدارة أساسية (قنوات/باقات/مستخدم) + `player_api.php` و`get.php` متوافقان + بث قناة Live واحدة عبر FFmpeg/nginx. التفاصيل في [`docs/06-roadmap.md`](docs/06-roadmap.md).
