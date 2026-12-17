"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Category, Stream } from "@/lib/types";

export default function StreamsPage() {
  const [streams, setStreams] = useState<Stream[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<number | null>(null);

  const [name, setName] = useState("");
  const [streamType, setStreamType] = useState<"live" | "vod" | "series">("live");
  const [categoryId, setCategoryId] = useState("");
  const [sourceUrl, setSourceUrl] = useState("");
  const [logoUrl, setLogoUrl] = useState("");
  const [epgId, setEpgId] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const [st, cats] = await Promise.all([
        api<Stream[]>("/streams"),
        api<Category[]>("/categories"),
      ]);
      setStreams(st);
      setCategories(cats);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل القنوات");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, [load]);

  async function createStream(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const payload: Record<string, unknown> = {
        name,
        type: streamType,
        source_url: sourceUrl,
        category_id: categoryId ? Number(categoryId) : null,
      };
      if (logoUrl.trim()) payload.logo_url = logoUrl.trim();
      if (epgId.trim()) payload.epg_channel_id = epgId.trim();
      const created = await api<Stream>("/streams", { method: "POST", body: payload });
      setNotice(`تمت إضافة القناة «${created.name}» بنجاح`);
      setName("");
      setSourceUrl("");
      setLogoUrl("");
      setEpgId("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء القناة");
    } finally {
      setSaving(false);
    }
  }

  async function action(id: number, kind: "start" | "stop" | "delete") {
    setBusyId(id);
    setError("");
    setNotice("");
    try {
      if (kind === "delete") {
        if (!confirm("هل تريد حذف هذه القناة نهائياً؟")) return;
        await api(`/streams/${id}`, { method: "DELETE" });
        setNotice("تم حذف القناة");
      } else {
        await api<Stream>(`/streams/${id}/${kind}`, { method: "POST" });
        setNotice(kind === "start" ? "تم إرسال أمر تشغيل القناة إلى streamd" : "تم إرسال أمر إيقاف القناة");
      }
      await load();
      setTimeout(load, 2500);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "فشل تنفيذ العملية");
    } finally {
      setBusyId(null);
    }
  }

  function statusBadge(s: Stream) {
    if (s.status === "running") return <span className="badge-green">يعمل</span>;
    if (s.status === "error") return <span className="badge-red">خطأ</span>;
    return s.enabled ? <span className="badge-amber">بانتظار البدء</span> : <span className="badge-slate">متوقف</span>;
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">القنوات والبث</h1>
        <p className="mt-1 text-sm text-slate-500">إدارة مصادر القنوات وتشغيلها عبر streamd</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={createStream} className="card mb-6 grid gap-4 p-5 md:grid-cols-2 xl:grid-cols-3">
        <div>
          <label className="label">اسم القناة</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required placeholder="مثال: قناة الأخبار" />
        </div>
        <div>
          <label className="label">النوع</label>
          <select className="input" value={streamType} onChange={(e) => setStreamType(e.target.value as "live" | "vod" | "series")}>
            <option value="live">Live</option>
            <option value="vod">VOD</option>
            <option value="series">Series</option>
          </select>
        </div>
        <div>
          <label className="label">التصنيف (اختياري)</label>
          <select className="input" value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
            <option value="">بدون تصنيف</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name} ({c.type})
              </option>
            ))}
          </select>
        </div>
        <div className="md:col-span-2">
          <label className="label">رابط المصدر (Source URL)</label>
          <input
            className="input"
            dir="ltr"
            value={sourceUrl}
            onChange={(e) => setSourceUrl(e.target.value)}
            required
            placeholder="http://example.com/stream.m3u8"
          />
        </div>
        <div>
          <label className="label">شعار (اختياري)</label>
          <input className="input" dir="ltr" value={logoUrl} onChange={(e) => setLogoUrl(e.target.value)} placeholder="https://..." />
        </div>
        <div>
          <label className="label">معرّف EPG (اختياري)</label>
          <input className="input" dir="ltr" value={epgId} onChange={(e) => setEpgId(e.target.value)} placeholder="channel.id" />
        </div>
        <div className="flex items-end">
          <button type="submit" className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة القناة"}
          </button>
        </div>
      </form>

      <div className="card overflow-hidden">
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">القنوات ({streams.length})</h2>
          <button onClick={load} className="btn-ghost btn-sm">
            تحديث
          </button>
        </div>
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>الاسم</th>
                <th>النوع</th>
                <th>التصنيف</th>
                <th>المصدر</th>
                <th>الحالة</th>
                <th>PID</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {!loading && streams.length === 0 && (
                <tr>
                  <td colSpan={8} className="py-10 text-center text-slate-400">
                    لا توجد قنوات بعد — أضف أول قناة من النموذج أعلاه
                  </td>
                </tr>
              )}
              {streams.map((s) => (
                <tr key={s.id}>
                  <td className="text-slate-400">{s.id}</td>
                  <td className="font-semibold text-slate-800">
                    {s.name}
                    {s.last_error && (
                      <div className="mt-1 max-w-xs truncate text-[11px] text-red-500" title={s.last_error}>
                        {s.last_error}
                      </div>
                    )}
                  </td>
                  <td>
                    <span className="badge-slate">{s.type}</span>
                  </td>
                  <td className="text-slate-600">{s.category_name ?? "—"}</td>
                  <td className="max-w-[220px] truncate text-slate-500" dir="ltr" title={s.source_url}>
                    {s.source_url}
                  </td>
                  <td>{statusBadge(s)}</td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {s.pid ?? "—"}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      {s.type === "live" &&
                        (s.enabled ? (
                          <button className="btn-ghost btn-sm" disabled={busyId === s.id} onClick={() => action(s.id, "stop")}>
                            إيقاف
                          </button>
                        ) : (
                          <button className="btn-primary btn-sm" disabled={busyId === s.id} onClick={() => action(s.id, "start")}>
                            تشغيل
                          </button>
                        ))}
                      <button className="btn-danger btn-sm" disabled={busyId === s.id} onClick={() => action(s.id, "delete")}>
                        حذف
                      </button>
                    </div>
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
