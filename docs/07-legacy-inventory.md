# 07 — جرد النظام القديم (نتائج الفحص)

هذا الملف يلخّص نتائج فحص المستودع الأصلي `emre1393/xtreamui_mirror` وأصول Releases التابعة له، ويعمل كمرجع للفريق أثناء إعادة البناء.

## 1. المستودع

| البند | القيمة |
|---|---|
| المستودع | `github.com/emre1393/xtreamui_mirror` |
| الوصف | Installation mirror for Xtream UI |
| الترخيص | GPL-3.0 |
| الالتزامات | 102 commit (2020-04-05 → 2025-06-12) |
| الهيكل | `install.py`, `balancer.py`, `withmariadb/` (نسخة تجريبية MariaDB + systemd), `README.md`, `LICENSE`, `.gitignore` |
| الوسوم | `latest` (Release واحد، آخر تحديث 2025-06-04) |

**ملاحظة:** المستودع لا يحتوي كود التطبيق؛ كل البرمجيات الفعلية في Releases.

## 2. أصول Releases (`latest`)

| الأصل | الحجم | SHA1/SHA256 | المحتوى |
|---|---:|---|---|
| `main.tar.gz` | 142,581,513 | SHA1 `532B63EA…A4E9` | سيرفر MAIN كامل: `iptv_xtream_codes/` (~370 MB، 5,695 عنصراً) |
| `LB.tar.gz` | 106,674,151 | SHA1 `5F8A7643…3870` | نسخة LB بدون لوحة إدارة (`wwwdir` 21 ملفاً) |
| `release_22f.zip` | 20,559,589 | SHA1 `95471A7E…9983` | لوحة الإدارة (`XtreamUI-master/`، 643 عنصراً، 134 PHP) |
| `newstuff.zip` | 12,652,474 | SHA1 `F107CF66…32E3` | تحديثات لوحة + nginx/rtmp جديدان + إعدادات |
| `nginx` | 15,734,640 | SHA256 `aaf0af81…` | nginx 1.27.0 static x86_64 |
| `nginx_rtmp` | 15,758,464 | SHA256 `6d5ac17b…` | nginx 1.27.0 + nginx-http-flv-module |
| `pid_monitor.php` | 2,516 | SHA256 `ddf3611e…` | يقتل عمليات FFmpeg اليتيمة |
| `GeoLite2.mmdb` | 9,363,974 | SHA256 `b847a31d…` | قاعدة GeoIP2 أحدث |

> ⚠️ `newstuff.zip` الحالي لا يطابق الـ SHA1 المذكور في README (`AE46E6FE…ACAB`).
> ⚠️ `install.py` لا يتحقق من الـ hashes عند التنزيل.

## 3. محتويات `main.tar.gz`

```text
iptv_xtream_codes/
  bin/            ffmpeg, ffprobe (stripped، FFmpeg 4.x/libavcodec 58.x), youtube (yt-dlp)
  crons/          10 مهام (كلها ionCube)
  tools/          7 أدوات (كلها ionCube)
  nginx/          nginx 1.14.0 + إعدادات (SSL قديم، rewrite، admin_panel.conf)
  nginx_rtmp/     nginx-rtmp 1.7.7 + conf
  php/            PHP 7.2.3 CLI + FPM + 3 pools (CWcfSP, JdlJXm, VaiIb8) + php.ini
  wwwdir/         4,813 ملفاً: player_api, panel_api, portal, enigma2, xmltv, streaming, includes, c/
  database.sql    53 جدولاً + بيانات أولية (access_output, settings, admin...)
  GeoLite2.mmdb   3.85 MB
  start_services.sh, kill_pids, xfirewall.php (goto-obfuscated), signals/free-sans.ttf
```

- **PHP 7.2.3** مع `ioncube_loader_lin_7.2.so`, `opcache.so`, `geoip.so`, `mcrypt.so`، `memory_limit=512M`.
- **تعمية:** 24 من 37 ملف PHP أساسي في `wwwdir` محمية بـ `goto` obfuscation (`player_api`, `api`, `portal`, `includes/stream.php`, `includes/functions.php`, `streaming/clients_live.php`, ...)، و`crons`/`tools` محمية بـ ionCube.
- **لوحة الإدارة** في `release_22f.zip` (134 ملف PHP) غير مبهَمة، وهي المرجع الأفضل لفهم الوظائف.

## 4. محتويات `release_22f.zip` و`newstuff.zip`

- `release_22f`: `admin/` (524 ملفاً: 134 PHP + assets/data/icons/standalone)، `crons/` (6)، `pytools/` (`balancer.py`, `config.py`, `release.py`, `PTN`), `adtools/`, `isp/`, `nginx/sbin/nginx` 1.16.1، `nginx_rtmp/`، `php/lib/php.ini`، `GeoLite2.mmdb`، `permissions.sh`.
- `newstuff`: تحديث جزئي: 9 ملفات PHP في `admin/` + 247 أصلاً، `crons/auto_backup.php`, `crons/pid_monitor.php`, إعدادات nginx (`admin_panel.conf`, `cloudflare.conf`, `ssl.conf`, `nginx_isp_api.conf`, `dhparam.pem`)، `nginx`/`nginx_rtmp` 1.27.0 (نفس أصول Release)، `pytools/balancer.py`، و6 ملفات `wwwdir` محدّثة.

## 5. آلية التثبيت القديمة (ملخص)

- `install.py` (Python 2، Ubuntu 16.04/18.04 فقط) يثبّت الحزم، ينشئ `xtreamcodes`، ينزّل `main.tar.gz`/`LB.tar.gz`، يعدّل MySQL (منفذ 7999)، يستورد `database.sql`، ينشئ admin/admin، ينزّل `release_22f.zip` + `newstuff.zip` + `nginx` + `nginx_rtmp` + `pid_monitor.php` + `GeoLite2.mmdb`، يضبط nginx/iptables/sudoers/fstab/crontab/hosts، ويمسح `database.sql`.
- `withmariadb/` نسخة تجريبية: MariaDB 10.5 + systemd + 4 pools PHP-FPM بأسماء `1..4.sock` + `sysctl` BBR/fq + `youtube-dl` + تنزيل `admin-modified` من `emre1393/xtreamui-things`.

## 6. فجوات أمنية/تشغيلية في القديم (لا تُنقل)

- Python 2 + Ubuntu 16/18 + `libcurl3` + `libpng12` (روابط خارجية قد تموت).
- تشفير `config` = Base64(XOR) بمفتاح ثابت.
- `admin/admin` افتراضياً، `chmod -R 0777`.
- اعتماد على `pgrep`/`kill -9` لإدارة العمليات.
- PHP 7.2.3 وnginx 1.14/1.16 منتهية الدعم داخل الأرشيفات (تُستبدل لاحقاً بـ 1.27).
- لا تحقق من سلامة الملفات المنزَّلة.

## 7. مصادر الفحص

- مستودع محلي: `C:\Users\Billel\Desktop\opencode git\xtreamui_mirror`
- أصول منزَّلة ومستخرجة: `C:\Users\Billel\AppData\Local\Temp\opencode\xtreamui_analysis\artifacts\extracted\`
- سكربتات الفحص: `schema_dump.py`, `inspect_tree.py`, `inspect2.py`, `decode_php_strings.py` في نفس مجلد التحليل.
