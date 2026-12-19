"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import ImageInput from "@/components/ImageInput";
import type { Category, Server, Stream, TranscodingProfile } from "@/lib/types";

export default function StreamsPage() {
  const [streams, setStreams] = useState<Stream[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [servers, setServers] = useState<Server[]>([]);
  const [profiles, setProfiles] = useState<TranscodingProfile[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<number | null>(null);
  const [editId, setEditId] = useState<number | null>(null);

  const [name, setName] = useState("");
  const [streamType, setStreamType] = useState<"live" | "vod">("live");
  const [categoryId, setCategoryId] = useState("");
  const [sourceUrl, setSourceUrl] = useState("");
  const [logoUrl, setLogoUrl] = useState("");
  const [epgId, setEpgId] = useState("");
  const [serverId, setServerId] = useState("");
  const [profileId, setProfileId] = useState("");
  const [onDemand, setOnDemand] = useState(false);
  const [tvArchive, setTvArchive] = useState(false);
  const [archiveDays, setArchiveDays] = useState("7");
  const [enabled, setEnabled] = useState(true);
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const [st, cats, srvs, profs] = await Promise.all([
        api<Stream[]>("/streams"),
        api<Category[]>("/categories"),
        api<Server[]>("/servers").catch(() => [] as Server[]),
        api<TranscodingProfile[]>("/transcoding").catch(() => [] as TranscodingProfile[]),
      ]);
      setStreams(st.filter((item) => item.type === "live" || item.type === "vod"));
      setCategories(cats);
      setServers(srvs);
      setProfiles(profs);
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

  function resetForm() {
    setName("");
    setStreamType("live");
    setCategoryId("");
    setSourceUrl("");
    setLogoUrl("");
    setEpgId("");
    setServerId("");
    setProfileId("");
    setOnDemand(false);
    setTvArchive(false);
    setArchiveDays("7");
    setEnabled(true);
    setEditId(null);
  }

  function startEdit(s: Stream) {
    setEditId(s.id);
    setName(s.name);
    setStreamType(s.type === "vod" ? "vod" : "live");
    setCategoryId(s.category_id ? String(s.category_id) : "");
    setSourceUrl(s.source_url);
    setLogoUrl(s.logo_url ?? "");
    setEpgId(s.epg_channel_id ?? "");
    setServerId(s.server_id ? String(s.server_id) : "");
    setProfileId(s.transcode_profile_id ? String(s.transcode_profile_id) : "");
    setOnDemand(s.on_demand);
    setTvArchive(s.tv_archive);
    setArchiveDays(String(s.tv_archive_duration || 7));
    setEnabled(s.enabled);
    setNotice("");
    setError("");
  }

  async function saveStream(e: React.FormEvent) {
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
        on_demand: onDemand,
        tv_archive: tvArchive,
        tv_archive_duration: Number(archiveDays) || 0,
        enabled,
      };
      payload.logo_url = logoUrl.trim() ? logoUrl.trim() : null;
      payload.epg_channel_id = epgId.trim() ? epgId.trim() : null;
      if (serverId) {
        payload.server_id = Number(serverId);
      } else if (editId) {
        payload.clear_server = true;
      }
      if (profileId) {
        payload.transcode_profile_id = Number(profileId);
      } else if (editId) {
        payload.clear_profile = true;
      }
      if (editId) {
        await api<Stream>(`/streams/${editId}`, { method: "PUT", body: payload });
        setNotice("تم تحديث القناة بنجاح");
      } else {
        const created = await api<Stream>("/streams", { method: "POST", body: payload });
        setNotice(`تمت إضافة القناة «${created.name}» بنجاح`);
      }
      resetForm();
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حفظ القناة");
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
        if (editId === id) resetForm();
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

  const isLive = streamType === "live";

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">القنوات والبث</h1>
        <p className="mt-1 text-sm text-slate-500">إدارة مصادر القنوات، السيرفر المخصّص، ملفات التحويل، On-demand وأرشيف TV</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={saveStream} className="card mb-6 grid gap-4 p-5 md:grid-cols-2 xl:grid-cols-4">
        <div className="flex items-center justify-between xl:col-span-4">
          <h2 className="font-bold text-slate-800">{editId ? `تعديل القناة #${editId}` : "إضافة قناة جديدة"}</h2>
          {editId && (
            <button type="button" className="btn-ghost btn-sm" onClick={resetForm}>
              إلغاء التعديل
            </button>
          )}
        </div>
        <div>
          <label className="label">اسم القناة</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required placeholder="مثال: قناة الأخبار" />
        </div>
        <div>
          <label className="label">النوع</label>
          <select className="input" value={streamType} onChange={(e) => { setStreamType(e.target.value as "live" | "vod"); setCategoryId(""); }}>
            <option value="live">Live</option>
            <option value="vod">VOD</option>
          </select>
        </div>
        <div>
          <label className="label">التصنيف (اختياري)</label>
          <select className="input" value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
            <option value="">بدون تصنيف</option>
            {categories.filter((c) => c.type === streamType).map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className="label">الحالة</label>
          <select className="input" value={enabled ? "1" : "0"} onChange={(e) => setEnabled(e.target.value === "1")}>
            <option value="1">مفعّلة</option>
            <option value="0">معطّلة</option>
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
          <p className="mt-1 text-xs text-slate-400">يجب أن يكون رابط مصدر صالحاً (http/https أو بروتوكول بث)؛ لا تُقبل القيم الفارغة أو #.</p>
        </div>
        <ImageInput label="شعار القناة (اختياري)" value={logoUrl} onChange={setLogoUrl} hint="رابط أو رفع صورة" />
        <div>
          <label className="label">معرّف EPG (اختياري)</label>
          <input className="input" dir="ltr" value={epgId} onChange={(e) => setEpgId(e.target.value)} placeholder="channel.id" />
        </div>

        {isLive && (
          <>
            <div>
              <label className="label">سيرفر البث (LB)</label>
              <select className="input" value={serverId} onChange={(e) => setServerId(e.target.value)}>
                <option value="">الافتراضي (الرئيسي)</option>
                {servers.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ({s.status === "online" ? "متصل" : "غير متصل"})
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="label">ملف التحويل (Transcoding)</label>
              <select className="input" value={profileId} onChange={(e) => setProfileId(e.target.value)}>
                <option value="">بدون تحويل (نسخ المصدر)</option>
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} ({p.video_codec} {p.video_bitrate_kbps}k)
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="label">مدة أرشيف TV (أيام)</label>
              <input
                className="input"
                dir="ltr"
                type="number"
                min={1}
                max={30}
                value={archiveDays}
                disabled={!tvArchive}
                onChange={(e) => setArchiveDays(e.target.value)}
              />
            </div>
            <div className="flex flex-wrap items-center gap-5 md:col-span-2 xl:col-span-4">
              <label className="flex items-center gap-2 text-sm text-slate-700">
                <input type="checkbox" checked={onDemand} onChange={(e) => setOnDemand(e.target.checked)} />
                On-demand (يبدأ البث عند أول مشاهد)
              </label>
              <label className="flex items-center gap-2 text-sm text-slate-700">
                <input type="checkbox" checked={tvArchive} onChange={(e) => setTvArchive(e.target.checked)} />
                TV Archive / Timeshift
              </label>
            </div>
          </>
        )}

        <div className="flex items-end xl:col-span-4">
          <button type="submit" className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : editId ? "تحديث القناة" : "إضافة القناة"}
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
                <th>السيرفر / التحويل</th>
                <th>الخصائص</th>
                <th>الحالة</th>
                <th>PID</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {!loading && streams.length === 0 && (
                <tr>
                  <td colSpan={10} className="py-10 text-center text-slate-400">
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
                  <td className="max-w-[200px] truncate text-slate-500" dir="ltr" title={s.source_url}>
                    {s.source_url}
                  </td>
                  <td className="text-xs text-slate-600">
                    <div>{s.server_name ?? "الرئيسي"}</div>
                    {s.transcode_profile_name && (
                      <div className="mt-0.5 text-slate-400">{s.transcode_profile_name}</div>
                    )}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1">
                      {s.on_demand && <span className="badge-amber">On-demand</span>}
                      {s.tv_archive && <span className="badge-green">Archive {s.tv_archive_duration}ي</span>}
                      {!s.on_demand && !s.tv_archive && <span className="text-xs text-slate-400">—</span>}
                    </div>
                  </td>
                  <td>{statusBadge(s)}</td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {s.pid ?? "—"}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" disabled={busyId === s.id} onClick={() => startEdit(s)}>
                        تعديل
                      </button>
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
