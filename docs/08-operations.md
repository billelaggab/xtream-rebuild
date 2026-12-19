# 08 — التشغيل الإنتاجي والنسخ الاحتياطي والمراقبة

## 1. متطلبات الخادم

- Linux (Ubuntu 22.04+/Debian 12+ أو ما يعادلها) مع Docker Engine 24+ وDocker Compose v2.
- ذاكرة موصى بها: 2 GB للوحة + API + DB (تُضاف موارد FFmpeg حسب عدد القنوات المتزامنة).
- منافذ: منفذ عام واحد `EDGE_HTTP_PORT` (افتراضياً 8080)؛ MariaDB/Redis/API/streamd لا تُنشر خارج شبكة Compose.
- `PUBLIC_HOST` يجب أن يكون العنوان الذي سيستخدمه العملاء (IP أو نطاق) وليس `localhost` في الإنتاج.

## 2. التثبيت الإنتاجي

```bash
git clone https://github.com/billelaggab/xtream-rebuild.git /opt/xtream-rebuild
cd /opt/xtream-rebuild
sudo scripts/install.sh --host 203.0.113.10 --port 8080
```

- عند غياب `.env` يُنشئ السكربت `.env` (صلاحيات 600) بأسرار عشوائية: `DB_PASSWORD`، `DB_ROOT_PASSWORD`، `INTERNAL_TOKEN`، `BOOTSTRAP_ADMIN_PASSWORD`، ويكتب `PUBLIC_HOST`/`PUBLIC_HTTP_PORT`/`EDGE_HTTP_PORT`.
- إن كان `.env` موجوداً يستخدمه كما هو دون استبدال الأسرار.
- ثم يبني الصور ويشغّل `docker compose up -d --build` وينتظر `/readyz`.
- **كلمات المرور الافتراضية للتطوير فقط**؛ لا تنشر `.env.example` كما هو.
- بعد أول دخول: غيّر كلمة مرور المشرف. `BOOTSTRAP_ADMIN_PASSWORD` يُستخدم فقط عند أول تهيئة (عندما يكون `staff_accounts` فارغاً).

### التحديث

```bash
cd /opt/xtream-rebuild
scripts/update.sh            # نسخة احتياطية ثم git pull --ff-only ثم build/up ثم انتظار readyz
scripts/update.sh --skip-backup
```

- عند بدء `api` تُطبَّق تلقائياً ملفات `migrations/` الجديدة.
- إن فشل التحديث: `scripts/restore.sh backups/<timestamp> --yes` ثم `git checkout <previous-tag>` و`docker compose up -d --build`.

### مكتبة الوسائط واختيار ملفات VOD والمسلسلات من الخادم

بدلاً من إدخال رابط المصدر يدوياً، يمكن اختيار ملف الفيلم أو الحلقة من مجلدات على الخادم:

```env
# .env
MEDIA_HOST_DIR=./media                       # مجلد المضيف الذي يُربط للقراءة فقط على /media
MEDIA_ROOTS=movies=/media/movies,series=/media/series
# MEDIA_EXTENSIONS=mp4,mkv,avi,mov,webm,ts,mp3
```

```bash
cd /opt/xtream-rebuild
mkdir -p media/movies media/series
# ضع الملفات ثم تأكد أن مستخدم الحاوية (uid 10001) يستطيع قراءتها
sudo chmod -R a+rX media
docker compose up -d api
```

- الربط في `docker-compose.yml` للقراءة فقط: `${MEDIA_HOST_DIR:-./media}:/media:ro`؛ الـ API لا يكتب في مكتبة الوسائط أبداً.
- `MEDIA_ROOTS` بصيغة `مفتاح=مسار` مفصولة بفواصل (المسارات داخل حاوية `api`). إن كان المسار الافتراضي `media=/media` يعرض كل المجلد.
- من اللوحة: صفحة **الأفلام (VOD)** أو نموذج **إضافة حلقة** ← زر **اختيار من الخادم** ← تصفّح واختر ملفاً. يُخزَّن المصدر كـ `file:///...` وتُضبط الصيغة والاسم تلقائياً.
- البث المحلي يمر عبر `/movie/<user>/<pass>/<id>.<ext>` و`/series/<user>/<pass>/<id>.<ext>` مع دعم `Range` و`HEAD` (مناسب للمشغلات التي تقدّم/تؤخّر). الروابط البعيدة تبقى تُعيد `302`.
- الأمان: المتصفح يرفض `..` والمسارات المطلقة، ويستبعد أي رابط رمزي (symlink) يشير خارج `MEDIA_ROOTS`؛ كما يُتحقق من الاحتواء بعد `EvalSymlinks` عند البث. لا تضع مجلدات نظام حساسة ضمن `MEDIA_ROOTS`، ولا تضف إلا امتدادات الوسائط المطلوبة في `MEDIA_EXTENSIONS`.
- الملفات الكبيرة تُبَثّ بدون تخزين مؤقت (`proxy_buffering off`) وبمهلة قراءة 300 ثانية في `nginx/edge.conf`. إن كنت تستخدم حافة أمامية أخرى فاسمح بـ `Range` وارفع مهلة القراءة للمسارات `/movie/` و`/series/`.
- للتحقق: `curl -s http://127.0.0.1:8080/api/v1/media/roots -H "Authorization: Bearer <token>"` أو `curl -r 0-1023 -I http://.../movie/<user>/<pass>/<id>.mp4`.

### HTTPS (اختياري عبر Reverse Proxy خارجي)

ضع Caddy/Nginx/Traefik أمام منفذ الحافة `EDGE_HTTP_PORT` مع شهادة TLS، ومرّر الرؤوس `Host` و`X-Real-IP`/`X-Forwarded-For`. `nginx/edge.conf` يعيد كتابة `X-Real-IP` بعنوان العميل الحقيقي، و`docker-compose.yml` يضبط `TRUSTED_PROXIES` افتراضياً على نطاقات Docker الخاصة وloopback. إن أضفت Proxy خارجياً أمام الحافة فحدّد شبكته/عنوانه في `TRUSTED_PROXIES`، وإن وصل العملاء إلى API مباشرة دون Proxy فاضبط `TRUSTED_PROXIES=none`. لا تُثق برؤوس الوكيل من شبكة غير موثوقة، وحدّد منفذ 8080 على `127.0.0.1` عبر `EDGE_HTTP_PORT=127.0.0.1:8080:8080` في override عند الحاجة.

## 3. النسخ الاحتياطي والاستعادة

### النسخ الاحتياطي

```bash
cd /opt/xtream-rebuild
scripts/backup.sh                    # backups/<UTC timestamp>/{db.sql.gz,env.backup,SHA256SUMS,MANIFEST}
scripts/backup.sh --keep-days 30
```

- يستخدم `mariadb-dump --single-transaction --quick --routines --triggers --events` داخل حاوية `db` (بدون إيقاف الخدمة).
- ينسخ `.env` أيضاً (يحتوي أسراراً — النسخ بصلاحيات 600).
- يدور النسخ الأقدم من `BACKUP_RETENTION_DAYS` (افتراضياً 14 يوماً)؛ يمكن ضبط `BACKUP_DIR` و`BACKUP_RETENTION_DAYS` من البيئة.
- **لا تُنسخ** ملفات HLS المؤقتة (تُعاد توليدها) ولا صور Docker.

### الجدولة عبر cron

```cron
# نسخ احتياطي يومي 03:30
30 3 * * * cd /opt/xtream-rebuild && scripts/backup.sh >> backups/backup.log 2>&1

# فحص الجاهزية كل 5 دقائق وتسجيل الفشل فقط
*/5 * * * * curl -fsS --max-time 10 http://127.0.0.1:8080/readyz >/dev/null || echo "$(date -Is) xtream readyz FAILED" >> /var/log/xtream-health.log
```

- يفضّل نسخ `backups/` دورياً إلى تخزين خارجي (rsync/restic/S3) وتجربة استعادة دورية على بيئة اختبار.

### الاستعادة

```bash
cd /opt/xtream-rebuild
scripts/restore.sh backups/20261218T033000Z          # يطلب كتابة restore للتأكيد
scripts/restore.sh backups/20261218T033000Z --yes    # بدون تفاعل
```

- يتحقق من `SHA256SUMS` إن وُجد، يوقف `api` و`streamd`، يعيد إنشاء قاعدة `xtream`، يستورد النسخة، ثم يشغّل الخدمات وينتظر `/readyz`.
- `api` يطبّق أي migrations أحدث من النسخة تلقائياً عند الإقلاع.
- قارن `backups/<ts>/env.backup` مع `.env` الحالي قبل الاستعادة على خادم مختلف (كلمات مرور DB/MariaDB).
- بعد الاستعادة تحقق من: `docker compose ps`، `/api/v1/health`، دخول لوحة الإدارة، وتشغيل قناة Live.

## 4. المراقبة والصحة

| المسار | الغرض |
|---|---|
| `GET /healthz` | فحص حياة العملية (Liveness) |
| `GET /readyz` | جاهزية API + الاتصال بقاعدة البيانات (Readiness) |
| `GET /metrics` | مقاييس Prometheus (محجوب خارجياً عبر nginx edge؛ يُقرأ من شبكة Compose أو عبر `docker compose exec`) |
| `GET /api/v1/health` | لوحة صحة إدارية: السيرفرات، العمليات، الجلسات، الأجهزة |
| `GET /api/v1/security/summary` | ملخص أحداث الحظر/Flood/مكافحة المشاركة |

- مقاييس Prometheus تشمل عدّادات الطلبات/الأخطاء، جلسات نشطة، عمليات streamd، رفض المصادقة، Flood، ومكافحة مشاركة الحساب.
- مثال قراءة `/metrics` من الخادم: `docker compose exec -T edge wget -qO- http://api:8080/metrics` أو `docker compose exec -T api wget -qO- http://127.0.0.1:8080/metrics`.
- السجلات: `docker compose logs -f api streamd`؛ فعّل تدوير سجلات Docker (`/etc/docker/daemon.json` → `"log-driver":"json-file","log-opts":{"max-size":"20m","max-file":"5"}`).
- تنبيهات مقترحة: `/readyz` غير 200 لدقائق، `xtream_auth_failures_total`/`xtream_anti_share_hits_total` ترتفع بشدة، سيرفر LB بلا heartbeat (`last_heartbeat_at` قديم)، مساحة قرص `db_data` أو `backups` > 80%.

## 5. اختبار الحمل والأمان

### اختبار الحمل

```bash
cd /opt/xtream-rebuild
# عبر الحافة (يشمل nginx): player_api + get.php بمشترك اختبار مخصص
go run ./cmd/loadtest -base http://127.0.0.1:8080 \
  -user loadtest_viewer -pass 'strong-test-pass' \
  -mode mixed -concurrency 500 -duration 60s

# آلاف الاتصالات: ارفع التدريج 500 → 1000 → 2000 وراقب الموارد بينها
go run ./cmd/loadtest -base http://127.0.0.1:8080 \
  -user loadtest_viewer -pass 'strong-test-pass' \
  -mode player -concurrency 2000 -duration 120s -json > reports/load-2000.json
```

- `-mode`: `player` أو `playlist` أو `mixed` أو `health`. `-requests` يحدد عدداً ثابتاً بدل `-duration`.
- المخرجات: RPS، نسبة النجاح/الفشل، كمون p50/p95/p99/max، وتوزيع أكواد الحالة. `-json` للإخراج الآلي.
- يخرج بالرمز 1 إذا تجاوزت نسبة الفشل `-max-error-rate` (افتراضياً 1%).
- راقب أثناء الاختبار: `docker stats`، `xtream_active_sessions` و`xtream_servers_*` في `/metrics`، اتصالات MariaDB (`SHOW PROCESSLIST`)، وحمل FFmpeg. أخطاء 429 المتوقعة تعني أن `security.flood_limit_per_minute` مفعّل — ارفعه أو أوقفه لمشترك الاختبار فقط.
- استخدم مشترك اختبار وباقة مخصصة؛ لا تشغّل الحمل على قاعدة إنتاج حقيقية دون نسخة احتياطية وخطة تراجع.

### الاختبارات الأمنية والعقدية

```bash
# على قاعدة اختبار منفصلة (تُعاد تهيئتها بالكامل)
XTREAM_E2E_DSN="..." go test ./internal/api -run 'TestEndToEndPhase4SecurityHardening|TestGoldenLegacyContracts' -v
```

تغطي: أعلام الكوكي، CSRF، غلاف الأخطاء، صلاحيات الأدوار، توكن `/internal/*` و`/stream-auth/*`، ثقة رؤوس الوكيل، عدم تسريب المقاييس، اجتياز المسارات، وحقن SQL في بيانات الاعتماد. ملفات Golden في `internal/api/testdata/golden/` هي العقد الثابت لواجهات العملاء؛ لا تُحدّثها إلا بعد تغيير مقصود ومراجعة الفرق.

## 6. الترحيل من النظام القديم

راجع [`05-migration.md`](05-migration.md). باختصار على الخادم الجديد:

```bash
cd /opt/xtream-rebuild
docker compose --profile tools run --rm migrate --source-dsn "..." --dry-run --report /reports/migration.json
docker compose --profile tools run --rm migrate --source-dsn "..." --apply --source-label prod
```

يُفضّل أخذ `scripts/backup.sh` قبل `--apply`، واختبار الترحيل على نسخة من قاعدة الهدف أولاً.

## 7. الأمان التشغيلي

- `.env` بصلاحيات 600 وغير متعقّب في Git (`backups/` أيضاً مستثنى).
- لا تنشر منافذ MariaDB (3306) أو Redis أو API مباشرة للإنترنت؛ نقطة الدخول الوحيدة هي `edge`.
- `nginx/edge.conf` يحجب `/internal/` و`/stream-auth/` و`/metrics` من الخارج؛ المسارات الداخلية تتطلب `X-Internal-Token`.
- `TRUSTED_PROXIES` يحدد من يُسمح له بتحديد عنوان العميل عبر `X-Forwarded-For`/`X-Real-IP`؛ الافتراضي نطاقات Docker وloopback، و`none` يعطّل الرؤوس تماماً. لا تضف نطاقات عامة.
- بدّل أي أسرار افتراضية في `.env` قبل الإنتاج (`INTERNAL_TOKEN` طويل وعشوائي، كلمات مرور DB قوية).
- راجع سجلات التدقيق (`audit_logs`) وأحداث الأمان (`security_events`) دورياً من اللوحة أو API.

## 8. استكشاف الأخطاء

| العرض | التشخيص |
|---|---|
| `readyz` يفشل | `docker compose logs api db`؛ غالباً DB غير جاهزة أو migration فاشل |
| لوحة الإدارة لا تفتح | تحقق من `EDGE_HTTP_PORT` وتطابق `PUBLIC_HTTP_PORT` و`PUBLIC_HOST` |
| بث Live لا يبدأ | `docker compose logs streamd api`؛ تحقق من `FFMPEG_BIN` ووصول `streamd` لمصدر القناة و`HLS_DIR` المشترك |
| عملاء MAG لا يتصلون | تحقق من `/portal.php` عبر الحافة و`PUBLIC_HOST`؛ التوكن يُصدر عند Handshake |
| اختيار من الخادم يعرض "لا توجد مجلدات وسائط" | تحقق من `MEDIA_ROOTS` ووجود المجلدات داخل حاوية `api` (`docker compose exec api ls -la /media`) وصلاحيات القراءة |
| فيلم/حلقة محلية ترجع 404 أو 403 | تأكد أن الملف داخل أحد `MEDIA_ROOTS` وأن امتداده ضمن `MEDIA_EXTENSIONS` وأنه ليس symlink خارج الجذر؛ راجع `docker compose logs api` |
| استعادة فشلت | تحقق من `SHA256SUMS` وأن الحاوية `db` تعمل وصلاحيات القرص؛ أعد المحاولة دون حذف النسخة |
