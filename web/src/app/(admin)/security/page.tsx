"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { BlockedEntity, SecurityEvent, SecuritySummary } from "@/lib/types";

const EVENT_KINDS = [
  { value: "", label: "كل الأنواع" },
  { value: "anti_share", label: "مشاركة الحساب" },
  { value: "flood", label: "Flood" },
  { value: "unauthorized_stream", label: "قناة غير مصرّحة" },
  { value: "blocked_play", label: "محاولة محظورة" },
  { value: "publish_denied", label: "رفض نشر RTMP" },
];

function kindLabel(kind: string) {
  return EVENT_KINDS.find((k) => k.value === kind)?.label ?? kind;
}

export default function SecurityPage() {
  const [summary, setSummary] = useState<SecuritySummary | null>(null);
  const [blocked, setBlocked] = useState<BlockedEntity[]>([]);
  const [events, setEvents] = useState<SecurityEvent[]>([]);
  const [kindFilter, setKindFilter] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [kind, setKind] = useState<"ip" | "ua">("ip");
  const [pattern, setPattern] = useState("");
  const [reason, setReason] = useState("");
  const [expires, setExpires] = useState("");

  const [antiShareEnabled, setAntiShareEnabled] = useState(true);
  const [maxIPs, setMaxIPs] = useState("2");
  const [floodLimit, setFloodLimit] = useState("0");
  const [blockMessage, setBlockMessage] = useState("Access denied");
  const [savingSettings, setSavingSettings] = useState(false);

  const load = useCallback(async () => {
    try {
      const [sum, blk, evs] = await Promise.all([
        api<SecuritySummary>("/security/summary"),
        api<BlockedEntity[]>("/security/blocked"),
        api<SecurityEvent[]>(`/security/events${kindFilter ? `?kind=${encodeURIComponent(kindFilter)}&limit=200` : "?limit=200"}`),
      ]);
      setSummary(sum);
      setBlocked(blk);
      setEvents(evs);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل بيانات الأمان");
    }
  }, [kindFilter]);

  const loadSettings = useCallback(async () => {
    try {
      const settings = await api<Record<string, unknown>>("/settings");
      if (typeof settings["security.anti_share_enabled"] === "boolean") {
        setAntiShareEnabled(settings["security.anti_share_enabled"] as boolean);
      }
      if (typeof settings["security.anti_share_max_ips"] === "number") {
        setMaxIPs(String(settings["security.anti_share_max_ips"]));
      }
      if (typeof settings["security.flood_limit_per_minute"] === "number") {
        setFloodLimit(String(settings["security.flood_limit_per_minute"]));
      }
      if (typeof settings["security.block_message"] === "string") {
        setBlockMessage(settings["security.block_message"] as string);
      }
    } catch {
      // settings are optional when the account lacks settings.read
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, 10000);
    return () => clearInterval(timer);
  }, [load]);

  useEffect(() => {
    loadSettings();
  }, [loadSettings]);

  async function addBlock(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setNotice("");
    try {
      const body: Record<string, unknown> = { kind, pattern: pattern.trim(), reason: reason.trim() };
      if (expires.trim()) {
        const mins = Number(expires);
        if (Number.isFinite(mins) && mins > 0) body.expires_in_minutes = mins;
      }
      await api("/security/blocked", { method: "POST", body });
      setPattern("");
      setReason("");
      setExpires("");
      setNotice("تمت إضافة الحظر");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة الحظر");
    }
  }

  async function removeBlock(id: number) {
    setError("");
    setNotice("");
    try {
      await api(`/security/blocked/${id}`, { method: "DELETE" });
      setNotice("تم رفع الحظر");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر رفع الحظر");
    }
  }

  async function saveSettings(e: React.FormEvent) {
    e.preventDefault();
    setSavingSettings(true);
    setError("");
    setNotice("");
    try {
      await Promise.all([
        api("/settings/security.anti_share_enabled", { method: "PUT", body: antiShareEnabled }),
        api("/settings/security.anti_share_max_ips", { method: "PUT", body: Number(maxIPs) || 0 }),
        api("/settings/security.flood_limit_per_minute", { method: "PUT", body: Number(floodLimit) || 0 }),
        api("/settings/security.block_message", { method: "PUT", body: blockMessage }),
      ]);
      setNotice("تم حفظ إعدادات الحماية");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حفظ الإعدادات");
    } finally {
      setSavingSettings(false);
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الأمان ومكافحة المشاركة</h1>
        <p className="mt-1 text-sm text-slate-500">حظر عناوين IP وUser-Agents، حدود Flood، ورصد أحداث المشاركة</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">حالات الحظر النشطة</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{summary?.blocked_total ?? 0}</div>
          <div className="mt-1 text-xs text-slate-400">
            IP: {summary?.blocked_ip ?? 0} · UA: {summary?.blocked_ua ?? 0}
          </div>
        </div>
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">اكتشافات المشاركة (Anti-Share)</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{summary?.anti_share.hits_total ?? 0}</div>
          <div className="mt-1 text-xs text-slate-400">
            {summary?.anti_share.enabled ? `مفعّل — الحد ${summary.anti_share.max_ips} IP` : "معطّل"}
          </div>
        </div>
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">حجوزات Flood</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{summary?.flood.blocks_total ?? 0}</div>
          <div className="mt-1 text-xs text-slate-400">
            الحد/دقيقة: {summary?.flood.limit_per_minute || "غير محدود"}
          </div>
        </div>
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">فشل المصادقة</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{summary?.auth_failures_total ?? 0}</div>
          <div className="mt-1 text-xs text-slate-400">منذ إقلاع الخادم</div>
        </div>
      </div>

      <div className="mt-6 grid gap-6 xl:grid-cols-2">
        <form onSubmit={addBlock} className="card grid gap-4 p-5 sm:grid-cols-2">
          <h2 className="font-bold text-slate-800 sm:col-span-2">إضافة حظر جديد</h2>
          <div>
            <label className="label">النوع</label>
            <select className="input" value={kind} onChange={(e) => setKind(e.target.value as "ip" | "ua")}>
              <option value="ip">IP (عنوان أو نمط بـ %)</option>
              <option value="ua">User-Agent (نمط LIKE)</option>
            </select>
          </div>
          <div>
            <label className="label">النمط (Pattern)</label>
            <input className="input" dir="ltr" value={pattern} onChange={(e) => setPattern(e.target.value)} required placeholder={kind === "ip" ? "1.2.3.4 أو 1.2.3.%" : "%VLC%"} />
          </div>
          <div>
            <label className="label">السبب</label>
            <input className="input" value={reason} onChange={(e) => setReason(e.target.value)} placeholder="اختياري" />
          </div>
          <div>
            <label className="label">مدة الحظر (دقائق، فارغ = دائم)</label>
            <input className="input" dir="ltr" type="number" min={1} value={expires} onChange={(e) => setExpires(e.target.value)} placeholder="مثال: 60" />
          </div>
          <div className="flex items-end sm:col-span-2">
            <button type="submit" className="btn-primary">
              إضافة الحظر
            </button>
          </div>
        </form>

        <form onSubmit={saveSettings} className="card grid gap-4 p-5 sm:grid-cols-2">
          <h2 className="font-bold text-slate-800 sm:col-span-2">إعدادات الحماية</h2>
          <label className="flex items-center gap-2 text-sm text-slate-700">
            <input type="checkbox" checked={antiShareEnabled} onChange={(e) => setAntiShareEnabled(e.target.checked)} />
            تفعيل اكتشاف مشاركة الحساب (Anti-Share)
          </label>
          <div>
            <label className="label">الحد الأقصى لعناوين IP لكل مشترك</label>
            <input className="input" dir="ltr" type="number" min={0} value={maxIPs} onChange={(e) => setMaxIPs(e.target.value)} />
          </div>
          <div>
            <label className="label">حد الطلبات/دقيقة لكل IP (0 = غير محدود)</label>
            <input className="input" dir="ltr" type="number" min={0} value={floodLimit} onChange={(e) => setFloodLimit(e.target.value)} />
          </div>
          <div>
            <label className="label">رسالة الحظر</label>
            <input className="input" dir="ltr" value={blockMessage} onChange={(e) => setBlockMessage(e.target.value)} />
          </div>
          <div className="flex items-end sm:col-span-2">
            <button type="submit" className="btn-primary" disabled={savingSettings}>
              {savingSettings ? "جارٍ الحفظ..." : "حفظ الإعدادات"}
            </button>
          </div>
        </form>
      </div>

      <div className="card mt-6 overflow-hidden">
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">قائمة الحظر ({blocked.length})</h2>
          <button onClick={load} className="btn-ghost btn-sm">
            تحديث
          </button>
        </div>
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>النوع</th>
                <th>النمط</th>
                <th>السبب</th>
                <th>ينتهي في</th>
                <th>أُضيف</th>
                <th>إجراء</th>
              </tr>
            </thead>
            <tbody>
              {blocked.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-8 text-center text-slate-400">
                    لا توجد عناصر محظورة
                  </td>
                </tr>
              )}
              {blocked.map((b) => (
                <tr key={b.id}>
                  <td className="text-slate-400">{b.id}</td>
                  <td>
                    <span className={b.kind === "ip" ? "badge-amber" : "badge-slate"}>{b.kind.toUpperCase()}</span>
                  </td>
                  <td dir="ltr" className="font-mono text-xs text-slate-800">
                    {b.pattern}
                  </td>
                  <td className="text-slate-600">{b.reason || "—"}</td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {b.expires_at ? new Date(b.expires_at).toLocaleString("ar") : "دائم"}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {new Date(b.created_at).toLocaleString("ar")}
                  </td>
                  <td>
                    <button className="btn-danger btn-sm" onClick={() => removeBlock(b.id)}>
                      رفع الحظر
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="card mt-6 overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">أحداث الأمان ({events.length})</h2>
          <select className="input max-w-xs" value={kindFilter} onChange={(e) => setKindFilter(e.target.value)}>
            {EVENT_KINDS.map((k) => (
              <option key={k.value} value={k.value}>
                {k.label}
              </option>
            ))}
          </select>
        </div>
        <div className="max-h-[480px] overflow-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>الوقت</th>
                <th>النوع</th>
                <th>المشترك</th>
                <th>IP</th>
                <th>الدولة / ISP</th>
                <th>التفاصيل</th>
                <th>User-Agent</th>
              </tr>
            </thead>
            <tbody>
              {events.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-8 text-center text-slate-400">
                    لا توجد أحداث مسجّلة
                  </td>
                </tr>
              )}
              {events.map((ev) => (
                <tr key={ev.id}>
                  <td dir="ltr" className="whitespace-nowrap text-xs text-slate-500">
                    {new Date(ev.created_at).toLocaleString("ar")}
                  </td>
                  <td>
                    <span className="badge-red">{kindLabel(ev.kind)}</span>
                  </td>
                  <td className="text-slate-700">{ev.username ?? "—"}</td>
                  <td dir="ltr" className="text-xs text-slate-600">
                    {ev.client_ip || "—"}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {[ev.country, ev.isp].filter(Boolean).join(" / ") || "—"}
                  </td>
                  <td className="max-w-[220px] truncate text-xs text-slate-600" title={ev.detail}>
                    {ev.detail || "—"}
                  </td>
                  <td dir="ltr" className="max-w-[180px] truncate text-xs text-slate-400" title={ev.user_agent}>
                    {ev.user_agent || "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
