# 01 — المعمارية

## 1. نظرة عامة

```text
                       ┌──────────────────────────┐
                       │        Next.js           │
                       │  Admin Panel / Reseller   │
                       │  / Client Area            │
                       └────────────┬─────────────┘
                                    │ HTTPS / REST
                                    ▼
┌─────────────────────────────────────────────────────────────────┐
│                         Go API (api)                            │
│  /api/v1/*  (إدارة)                                             │
│  /player_api.php /panel_api.php /get.php /xmltv.php             │
│  /portal.php /enigma2.php  (توافق العملاء)                      │
│  /stream-auth/*  (hooks من nginx)                               │
└───────┬───────────────┬──────────────────────┬─────────────────┘
        │               │                      │
        ▼               ▼                      ▼
   ┌──────────┐   ┌────────────┐      ┌────────────────────┐
   │ MariaDB  │   │   Redis    │      │   streamd (LB)     │
   │ 11.x LTS │   │ cache /    │      │  agent per server  │
   │          │   │ presence / │      │  FFmpeg manager    │
   │          │   │ queues     │      └─────────┬──────────┘
   └──────────┘   └────────────┘                │ local control
                                                 ▼
                                    ┌────────────────────────┐
                                    │ nginx + nginx-rtmp /   │
                                    │ http-flv / HLS / TS    │
                                    └───────────┬────────────┘
                                                │
                                          Clients (IPTV)
```

## 2. المكوّنات

| المكوّن | التقنية | المسؤولية |
|---|---|---|
| `web` | Next.js (App Router) + TypeScript + Tailwind | لوحة الإدارة، منطقة الريسلر/العميل، استدعاء `/api/v1` |
| `api` | Go (net/http أو chi/router خفيف) | REST للإدارة، طبقة توافق العملاء، مصادقة، hooks للبث، مهام خفيفة |
| `streamd` | Go agent | يعمل على كل سيرفر بث/MAIN: تشغيل/إيقاف FFmpeg، heartbeat، جمع المقاييس، تنظيف العمليات اليتيمة |
| `mariadb` | MariaDB 11.x LTS | المصدر الوحيد للحقيقة (SoT) |
| `redis` | Redis 7+ | جلسات مؤقتة، Presence للاتصالات، Pub/Sub، أقفال موزعة، Rate limiting |
| `edge` | nginx | TLS، reverse proxy، تقديم HLS/TS، rewrite لروابط `.ts` |
| `rtmp` | nginx + nginx-rtmp / nginx-http-flv | استقبال/إعادة بث RTMP وFLV |
| `worker` (داخل api) | Scheduler Go | مهام EPG، انتهاء الاشتراكات، تنظيف الجلسات، النسخ الاحتياطي، التقارير |

> ملاحظة: يمكن دمج `streamd` مع `api` في MVP للتطوير المحلي، مع إبقاء العقد بينهما واضحاً (gRPC/HTTP + Redis Streams) لتسهيل فصلهما لاحقاً.

## 3. تدفقات رئيسية

### 3.1 دخول الإدارة
1. `web` يرسل بيانات الدخول إلى `POST /api/v1/auth/login`.
2. `api` يتحقق بـ Argon2id، ينشئ جلسة في MariaDB/Redis ويضع كوكي HttpOnly + CSRF.
3. الطلبات اللاحقة تمر عبر Middleware: جلسة ← صلاحيات RBAC ← Rate limit ← Audit.

### 3.2 إضافة قناة وتشغيلها
1. المدير ينشئ Stream (مصدر، فئة، EPG، باقة/بوكيه).
2. عند أول طلب مشاهدة (أو تشغيل دائم)، `api` يختار سيرفر LB مناسباً حسب السعة والموقع.
3. `api` يرسل أمر `start(stream_id)` إلى `streamd` على السيرفر المختار.
4. `streamd` ينشئ عملية FFmpeg (بلا shell) ويكتب الحالة في `stream_instances` + heartbeat في Redis.
5. العميل يُوجَّه إلى سيرفر LB ويُتحقق من صلاحيته عبر hook (`/stream-auth/...`) قبل السماح بالبث.

### 3.3 مشاهدة عبر Xtream API
1. العميل يطلب `player_api.php?username=&password=&action=get_live_streams`.
2. `api` يتحقق من الحساب والصلاحية والباقة، ثم يعيد JSON بنفس حقول Xtream.
3. العميل يطلب `get.php?...&type=m3u_plus&output=ts` فيحصل على قائمة M3U.
4. عند التشغيل يُسجَّل النشاط في `user_activity`/`user_sessions` ويُفرض حد الاتصالات عبر Redis + MariaDB.

### 3.4 موازنة الأحمال (LB)
- كل سيرفر LB يشغّل `streamd` ويسجّل نفسه دورياً (`POST /internal/servers/heartbeat`) مع: CPU، الذاكرة، عدد العمليات، Bandwidth، حالة الشبكة.
- خوارزمية التوزيع: تصفية السيرفرات الصحية/المسموحة (ISP/Geo/ForceServer) ثم اختيار الأقل حملاً مع وزن للقنوات المثبتة مسبقاً (Stickiness).
- عند فشل سيرفر: تُعلَّم جلساته وتُعاد محاولة التوجيه لسيرفر بديل.

## 4. بنية المستودع (Go)

```text
cmd/
  api/main.go        # wiring, config, graceful shutdown
  streamd/main.go     # agent
  migrate/main.go     # legacy migration CLI
internal/
  domain/             # كيانات وقواعد العمل النقية
  auth/               # sessions, hashing, rbac, 2fa
  accounts/           # users, resellers, packages, credits
  catalog/            # streams, vod, series, epg, bouquets
  streaming/          # scheduler, ffmpeg builder, stream state, LB
  devices/            # mag, enigma2
  compat/             # player_api, get.php, portal, enigma2 handlers
  settings/           # typed settings + defaults
  platform/           # db, redis, config, logging, metrics, http middleware
```
- **Dependency rule:** `domain` لا يعتمد على شيء؛ `platform` طبقة تقنية؛ `api`/`handlers` يركّبون الحزم. الواجهات تُعرَّف عند المستهلك.
- كل goroutine لها `context.Context` وشرط إيقاف؛ إيقاف لطيف (graceful shutdown) لكل خدمة.

## 5. Docker Compose (مخطط)

| الخدمة | الصورة/البناء | المنافذ | ملاحظات |
|---|---|---|---|
| `db` | `mariadb:11.4` | 3306 داخلي | Volume دائم، Healthcheck |
| `redis` | `redis:7-alpine` | داخلي | AOF اختياري |
| `api` | build `./` (target api) | 8080 | يعتمد على db/redis، healthcheck |
| `streamd` | build `./` (target streamd) | 8090 داخلي | في الإنتاج على كل سيرفر LB |
| `web` | build `./web` | 3000 | Next.js standalone |
| `edge` | `nginx:alpine` + قوالب | 80/443/8080/8443 | TLS، proxy، HLS/TS |
| `rtmp` | build nginx-rtmp | 8880/1935/31210 | RTMP + HTTP-FLV |
| `ffmpeg` | ثنائي داخل صورة `streamd`/`rtmp` | — | إصدار حديث مثبت |

- الشبكة: `frontend` و`backend` (db/redis لا تُعرض للخارج).
- الأسرار عبر `.env` (للتطوير) أو Docker secrets/Vault (للإنتاج).
- Volumes: `db_data`, `hls_data`, `archive_data`, `logs`.

## 6. الأمان

- **كلمات المرور:** Argon2id (أو bcrypt cost≥12) للإدارة والمشتركين، مع ترقية تدريجية من صيغ النظام القديم.
- **الجلسات:** كوكي `HttpOnly; Secure; SameSite=Lax` + CSRF token؛ JWT قصير فقط للـ API الاختياري.
- **RBAC:** صلاحيات على مستوى الصفحة/الإجراء (`allowed_pages`, `can_delete`, ...) مبسطة إلى Policy واضحة.
- **الأسرار:** `ssh_password` لسيرفرات LB يُشفَّر في قاعدة البيانات بمفتاح من env/KMS، ولا يُرسل للواجهة.
- **SQL:** استعلامات مُعدّة فقط (Prepared Statements) عبر `database/sql`/sqlc.
- **FFmpeg:** تشغيل عبر `exec.CommandContext` بلا shell، والتحقق من صحة عناوين المصادر ومنع SSRF للشبكات الداخلية.
- **HTTP:** headers أمنية، CSP، Rate limiting، حد حجم الطلب، اعتبار `X-Forwarded-For` فقط من proxies موثوقة.
- **Audit Log:** كل إجراء إداري حسّاس (إنشاء/حذف/تعديل مستخدم أو سيرفر أو إعدادات) يُسجَّل بفاعل ووقت وقيم قبل/بعد.
- **الإعدادات:** لا مفاتيح XOR ثابتة؛ تشفير الحقول الحساسة (SMTP password، tokens) بمفتاح env.

## 7. قابلية التوسّع

- `api` بلا حالة (Stateless) → تعدد نسخ خلف Load Balancer.
- حالة البث اللحظية في Redis + MariaDB؛ `streamd` محلي لكل سيرفر بث.
- فصل سيرفرات LB أفقياً: كل سيرفر يسجّل نفسه تلقائياً عبر heartbeat.
- مهام ثقيلة (EPG import، backup، stats) في worker منفصل مع قائمة مهام (Redis Streams).
