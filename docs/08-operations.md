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

### HTTPS (اختياري عبر Reverse Proxy خارجي)

ضع Caddy/Nginx/Traefik أمام منفذ الحافة `EDGE_HTTP_PORT` مع شهادة TLS، ومرّر الرؤوس `Host` و`X-Real-IP`/`X-Forwarded-For`. إعداد `trusted proxies` غير مطلوب حالياً لأن فحص IP يستخدم `RemoteAddr`؛ إن أضفت Proxy خارجياً فاستخدم `network_mode`/قواعد جدار مناسبة وحدّد المنفذ 8080 على `127.0.0.1` عبر `EDGE_HTTP_PORT=127.0.0.1:8080:8080` في override.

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

## 5. الترحيل من النظام القديم

راجع [`05-migration.md`](05-migration.md). باختصار على الخادم الجديد:

```bash
cd /opt/xtream-rebuild
docker compose --profile tools run --rm migrate --source-dsn "..." --dry-run --report /reports/migration.json
docker compose --profile tools run --rm migrate --source-dsn "..." --apply --source-label prod
```

يُفضّل أخذ `scripts/backup.sh` قبل `--apply`، واختبار الترحيل على نسخة من قاعدة الهدف أولاً.

## 6. الأمان التشغيلي

- `.env` بصلاحيات 600 وغير متعقّب في Git (`backups/` أيضاً مستثنى).
- لا تنشر منافذ MariaDB (3306) أو Redis أو API مباشرة للإنترنت؛ نقطة الدخول الوحيدة هي `edge`.
- `nginx/edge.conf` يحجب `/internal/` و`/stream-auth/` و`/metrics` من الخارج؛ المسارات الداخلية تتطلب `X-Internal-Token`.
- بدّل أي أسرار افتراضية في `.env` قبل الإنتاج (`INTERNAL_TOKEN` طويل وعشوائي، كلمات مرور DB قوية).
- راجع سجلات التدقيق (`audit_logs`) وأحداث الأمان (`security_events`) دورياً من اللوحة أو API.

## 7. استكشاف الأخطاء

| العرض | التشخيص |
|---|---|
| `readyz` يفشل | `docker compose logs api db`؛ غالباً DB غير جاهزة أو migration فاشل |
| لوحة الإدارة لا تفتح | تحقق من `EDGE_HTTP_PORT` وتطابق `PUBLIC_HTTP_PORT` و`PUBLIC_HOST` |
| بث Live لا يبدأ | `docker compose logs streamd api`؛ تحقق من `FFMPEG_BIN` ووصول `streamd` لمصدر القناة و`HLS_DIR` المشترك |
| عملاء MAG لا يتصلون | تحقق من `/portal.php` عبر الحافة و`PUBLIC_HOST`؛ التوكن يُصدر عند Handshake |
| استعادة فشلت | تحقق من `SHA256SUMS` وأن الحاوية `db` تعمل وصلاحيات القرص؛ أعد المحاولة دون حذف النسخة |
