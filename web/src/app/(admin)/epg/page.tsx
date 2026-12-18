"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { EPGChannel, EPGProgramme, EPGSource } from "@/lib/types";

export default function EPGPage() {
  const [sources, setSources] = useState<EPGSource[]>([]);
  const [channels, setChannels] = useState<EPGChannel[]>([]);
  const [programmes, setProgrammes] = useState<EPGProgramme[]>([]);
  const [selectedChannel, setSelectedChannel] = useState("");
  const [channelQuery, setChannelQuery] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busyId, setBusyId] = useState<number | null>(null);
  const [saving, setSaving] = useState(false);

  const [name, setName] = useState("");
  const [url, setUrl] = useState("");

  const loadSources = useCallback(async () => {
    try {
      setSources(await api<EPGSource[]>("/epg/sources"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل مصادر EPG");
    }
  }, []);

  const loadChannels = useCallback(async (q: string) => {
    try {
      const path = q.trim() ? `/epg/channels?q=${encodeURIComponent(q.trim())}` : "/epg/channels";
      setChannels(await api<EPGChannel[]>(path));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل القنوات");
    }
  }, []);

  const loadProgrammes = useCallback(async (channelId: string) => {
    try {
      const path = channelId ? `/epg/programmes?channel_id=${encodeURIComponent(channelId)}` : "/epg/programmes";
      setProgrammes(await api<EPGProgramme[]>(path));
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل البرامج");
    }
  }, []);

  useEffect(() => {
    loadSources();
    loadChannels("");
    loadProgrammes("");
  }, [loadSources, loadChannels, loadProgrammes]);

  async function createSource(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await api<EPGSource>("/epg/sources", { method: "POST", body: { name, url } });
      setName("");
      setUrl("");
      setNotice("تمت إضافة مصدر EPG");
      await loadSources();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة المصدر");
    } finally {
      setSaving(false);
    }
  }

  async function importSource(id: number) {
    setBusyId(id);
    setError("");
    setNotice("");
    try {
      const res = await api<{ channels?: number; programmes?: number }>(`/epg/sources/${id}/import`, { method: "POST" });
      setNotice(`تم الاستيراد: ${res.channels ?? 0} قناة و ${res.programmes ?? 0} برنامج`);
      await loadSources();
      await loadChannels(channelQuery);
      await loadProgrammes(selectedChannel);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر استيراد الملف");
    } finally {
      setBusyId(null);
    }
  }

  async function removeSource(id: number) {
    if (!confirm("حذف المصدر وكل قنواته وبرامجه؟")) return;
    try {
      await api(`/epg/sources/${id}`, { method: "DELETE" });
      await loadSources();
      await loadChannels(channelQuery);
      await loadProgrammes(selectedChannel);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف المصدر");
    }
  }

  async function pickChannel(xmltvId: string) {
    const next = selectedChannel === xmltvId ? "" : xmltvId;
    setSelectedChannel(next);
    await loadProgrammes(next);
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">دليل البرامج (EPG)</h1>
        <p className="mt-1 text-sm text-slate-500">استيراد ملفات XMLTV وعرض القنوات والبرامج المتاحة عبر xmltv.php</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={createSource} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div>
          <label className="label">اسم المصدر</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div className="xl:col-span-2">
          <label className="label">رابط XMLTV (اختياري للاستيراد اليدوي)</label>
          <input className="input" dir="ltr" value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://example.com/epg.xml" />
        </div>
        <div className="flex items-end">
          <button className="btn-primary w-full" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة مصدر"}
          </button>
        </div>
      </form>

      <div className="card mb-6 overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>الاسم</th>
                <th>الرابط</th>
                <th>القنوات</th>
                <th>البرامج</th>
                <th>آخر استيراد</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {sources.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-slate-400">
                    لا توجد مصادر EPG بعد
                  </td>
                </tr>
              )}
              {sources.map((s) => (
                <tr key={s.id}>
                  <td className="text-slate-400">{s.id}</td>
                  <td className="font-semibold text-slate-800">{s.name}</td>
                  <td className="max-w-xs truncate text-xs text-slate-500" dir="ltr">
                    {s.url || "—"}
                  </td>
                  <td>{s.channel_count}</td>
                  <td>{s.programme_count}</td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {s.last_imported_at ? new Date(s.last_imported_at).toLocaleString("ar") : "—"}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" disabled={busyId === s.id || !s.url} onClick={() => importSource(s.id)}>
                        {busyId === s.id ? "جارٍ الاستيراد..." : "استيراد"}
                      </button>
                      <button className="btn-danger btn-sm" onClick={() => removeSource(s.id)}>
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

      <div className="grid gap-6 xl:grid-cols-2">
        <div className="card overflow-hidden">
          <div className="flex flex-wrap items-end gap-3 border-b border-slate-200 p-4">
            <div className="flex-1">
              <label className="label">بحث في القنوات</label>
              <input
                className="input"
                value={channelQuery}
                onChange={(e) => setChannelQuery(e.target.value)}
                placeholder="xmltv id أو الاسم"
              />
            </div>
            <button className="btn-ghost" onClick={() => loadChannels(channelQuery)}>
              بحث
            </button>
          </div>
          <div className="max-h-[420px] overflow-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>XMLTV ID</th>
                  <th>الاسم</th>
                  <th>البرامج</th>
                </tr>
              </thead>
              <tbody>
                {channels.length === 0 && (
                  <tr>
                    <td colSpan={3} className="py-10 text-center text-slate-400">
                      لا توجد قنوات
                    </td>
                  </tr>
                )}
                {channels.map((c) => (
                  <tr
                    key={c.id}
                    className={`cursor-pointer ${selectedChannel === c.xmltv_id ? "bg-brand-50/60" : ""}`}
                    onClick={() => pickChannel(c.xmltv_id)}
                  >
                    <td className="text-xs text-slate-500" dir="ltr">
                      {c.xmltv_id}
                    </td>
                    <td className="font-medium text-slate-800">{c.display_name || "—"}</td>
                    <td>{c.programme_count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        <div className="card overflow-hidden">
          <div className="flex items-center justify-between border-b border-slate-200 p-4">
            <div className="font-semibold text-slate-700">
              {selectedChannel ? `برامج القناة: ${selectedChannel}` : "أحدث البرامج"}
            </div>
            {selectedChannel && (
              <button className="btn-ghost btn-sm" onClick={() => pickChannel(selectedChannel)}>
                إلغاء التصفية
              </button>
            )}
          </div>
          <div className="max-h-[420px] overflow-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>البداية</th>
                  <th>النهاية</th>
                  <th>العنوان</th>
                </tr>
              </thead>
              <tbody>
                {programmes.length === 0 && (
                  <tr>
                    <td colSpan={3} className="py-10 text-center text-slate-400">
                      لا توجد برامج
                    </td>
                  </tr>
                )}
                {programmes.map((p) => (
                  <tr key={p.id}>
                    <td className="whitespace-nowrap text-xs text-slate-500" dir="ltr">
                      {new Date(p.start_at).toLocaleString("ar")}
                    </td>
                    <td className="whitespace-nowrap text-xs text-slate-500" dir="ltr">
                      {new Date(p.stop_at).toLocaleString("ar")}
                    </td>
                    <td>
                      <div className="font-medium text-slate-800">{p.title}</div>
                      {selectedChannel && <div className="text-xs text-slate-400">{p.epg_channel_id}</div>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>
  );
}
