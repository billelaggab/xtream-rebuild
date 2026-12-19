# 09 — قائمة التحقق عند عودة الاتصال بالخادم (Go-Live)

هذه القائمة تُنفَّذ على الخادم `192.168.0.110` فور توفّر الاتصال بالشبكة المحلية،
وتغطي نشر آخر التحديثات (بما فيها متصفح ملفات الخادم) ثم الترحيل الحقيقي.

> المستودع على الخادم: `~/.local/share/xtream-rebuild` — المستخدم: `billel` — منفذ اللوحة: `8090`.

## 1. النشر والتحقق من الخدمات

```bash
# من جهاز على نفس الشبكة
ssh billel@192.168.0.110
cd ~/.local/share/xtream-rebuild

# نسخة احتياطية ثم سحب الكود وإعادة البناء وانتظار الجهوزية
scripts/update.sh

# التحقق من الحاويات والصحة
docker compose ps
curl -fsS http://127.0.0.1:8090/readyz
curl -fsS http://127.0.0.1:8090/api/v1/health
```

> ملاحظتان تشغيليتان:
> - `scripts/update.sh` يعيد إنشاء حاوية `edge` تلقائياً بعد كل تحديث (لأن إعدادات
>   nginx المثبّتة bind-mounted تُقرأ عند الإقلاع، ولأن عناوين `api`/`web` قد تتغير).
>   إن أعدت إنشاء `api` أو `web` يدوياً فأعد إنشاء `edge` كذلك:
>   `docker compose up -d --force-recreate --no-deps edge`.
> - حاوية `api` تعمل بمستخدم `app` (uid 10001) وتشارك مجلدي `uploads_data` و`hls_data`.
>   الصورة الجديدة تضبط ملكيتهما عند إنشاء الحجم لأول مرة؛ إن كان الحجم قديماً نفّذ مرة:
>   `docker compose run --rm --user 0 --entrypoint sh api -c 'chown -R app:app /var/lib/xtream/uploads /var/lib/xtream/hls'`.

## 2. تفعيل مكتبة الوسائط واختبار الاختيار من الخادم

```bash
mkdir -p media/movies media/series
# ضع ملفات الفيديو في المجلدين ثم:
sudo chmod -R a+rX media

# أضف إلى .env (أو عدّل MEDIA_ROOTS حسب بنيتك):
#   MEDIA_HOST_DIR=./media
#   MEDIA_ROOTS=movies=/media/movies,series=/media/series
docker compose up -d api

# التحقق من أن الحاوية ترى المجلدات (للقراءة فقط)
docker compose exec api ls -la /media
```

- من اللوحة `http://192.168.0.110:8090/` ← **الأفلام (VOD)** أو **المسلسلات** ←
  **اختيار من الخادم**: يجب أن تظهر المجلدات والملفات.
- اختر فيلماً/حلقة ثم تحقق من البث المحلي مع `Range`:

```bash
# استبدل <user>/<pass>/<id>.<ext> ببيانات مشترك وملف حقيقي
curl -i -r 0-1023 "http://192.168.0.110:8090/movie/<user>/<pass>/<id>.mp4"
# المتوقع: 206 Partial Content مع Content-Range و Content-Type صحيح
```

- تأكد من أن الروابط البعيدة القديمة ما زالت تُعيد `302` كما كانت.

## 3. الترحيل الحقيقي من Xtream UI القديم

```bash
# 1) خذ نسخة احتياطية من قاعدة الهدف قبل أي تعديل:
scripts/backup.sh

# 2) اضبط MIGRATE_SOURCE_DSN في .env (أو صدّره في الجلسة) لعنوان قاعدة legacy
#    كما تراه حاوية migrate (استخدم IP الخادم 192.168.0.110 أو اسم مضيف/حاوية
#    يمكن الوصول إليه من شبكة Compose، وليس 127.0.0.1):
export MIGRATE_SOURCE_DSN='legacy_user:legacy_pass@tcp(192.168.0.110:3306)/xtream_iptvpro?parseTime=true&charset=utf8mb4&loc=UTC'
# قاعدة الهدف تُضبط تلقائياً في docker-compose.yml انطلاقاً من DB_PASSWORD،
# أو مرّر MIGRATE_TARGET_DSN بـ المضيف db:3306 إذا احتجت تجاوزها.

# 3) تجربة جافة أولاً (لا تغيّر شيئاً) ومراجعة التقرير:
docker compose --profile tools run --rm migrate --dry-run --json --report /reports/migrate-dryrun.json

# 4) عند نجاح dry-run (Failed = 0 لكل الأقسام) طبّق فعلياً:
docker compose --profile tools run --rm migrate --apply --json --report /reports/migrate-apply.json

# 5) إعادة التشغيل للتأكد من idempotency (اختياري لكن مستحسن):
docker compose --profile tools run --rm migrate --dry-run
```

> بديل عند تعذّر وصول حاوية migrate لقاعدة legacy: خذ `mysqldump` من الخادم القديم،
> استورد النسخة إلى قاعدة مؤقتة (مثلاً `legacy_import`) على `db:3306` ثم وجّه
> `MIGRATE_SOURCE_DSN` إليها. التقارير تُكتب في مجلد `./reports` على المضيف.

- إذا فشل قسم ما (رمز الخروج 1) راجع `/reports/migrate-dryrun.json` وأصلح السبب قبل `--apply`.
- قبل `--apply` خذ نسخة احتياطية من قاعدة الهدف أيضاً: `scripts/backup.sh`.
- بعد الترحيل: سجّل الدخول بحساب قديم للتحقق من ترقية كلمة المرور (md5/sha/bcrypt → Argon2id)،
  وتأكد من ظهور القنوات/الأفلام/المسلسلات/الباقات/المشتركين في اللوحة ومن عمل `player_api.php` و`get.php`.

## 4. بعد النجاح

```bash
# جدولة النسخ الاحتياطي اليومي (crontab -e)
30 3 * * * cd ~/.local/share/xtream-rebuild && scripts/backup.sh >> backups/backup.log 2>&1
```

- غيّر كلمة مرور المشرف الافتراضية إن لم تكن قد غيّرتها.
- راقب `docker compose logs -f api streamd` و`/metrics` بعد أول استخدام حقيقي.
