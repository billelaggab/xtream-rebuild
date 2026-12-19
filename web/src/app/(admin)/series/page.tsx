"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import ImageInput from "@/components/ImageInput";
import MediaBrowser from "@/components/MediaBrowser";
import type { Category, MediaEntry, Series } from "@/lib/types";

export default function SeriesPage() {
  const [items, setItems] = useState<Series[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [selected, setSelected] = useState<Series | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const [name, setName] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [coverUrl, setCoverUrl] = useState("");
  const [backdropUrl, setBackdropUrl] = useState("");
  const [plot, setPlot] = useState("");
  const [releaseDate, setReleaseDate] = useState("");

  const [seasonNumber, setSeasonNumber] = useState("1");
  const [seasonCover, setSeasonCover] = useState("");
  const [seasonCoverBig, setSeasonCoverBig] = useState("");
  const [epSeason, setEpSeason] = useState("1");
  const [epNumber, setEpNumber] = useState("1");
  const [epTitle, setEpTitle] = useState("");
  const [epUrl, setEpUrl] = useState("");
  const [epLogo, setEpLogo] = useState("");
  const [epContainer, setEpContainer] = useState("mp4");
  const [browserOpen, setBrowserOpen] = useState(false);

  function pickEpisodeMedia(entry: MediaEntry) {
    if (entry.source_url) setEpUrl(entry.source_url);
    if (entry.extension) setEpContainer(entry.extension);
    if (!epTitle.trim()) {
      setEpTitle(entry.name.replace(/\.[^.]+$/, ""));
    }
    setNotice(`تم اختيار ملف الحلقة «${entry.name}» من الخادم`);
  }

  const load = useCallback(async () => {
    try {
      const [list, cats] = await Promise.all([
        api<Series[]>("/series"),
        api<Category[]>("/categories"),
      ]);
      setItems(list);
      setCategories(cats.filter((c) => c.type === "series"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل المسلسلات");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function open(id: number) {
    try {
      setSelected(await api<Series>(`/series/${id}`));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل المسلسل");
    }
  }

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const created = await api<Series>("/series", {
        method: "POST",
        body: {
          name,
          category_id: categoryId ? Number(categoryId) : null,
          cover_url: coverUrl,
          backdrop_url: backdropUrl,
          plot,
          release_date: releaseDate,
        },
      });
      setNotice(`تمت إضافة المسلسل «${created.name}»`);
      setName("");
      setCoverUrl("");
      setBackdropUrl("");
      setPlot("");
      setReleaseDate("");
      await load();
      await open(created.id);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة المسلسل");
    } finally {
      setSaving(false);
    }
  }

  async function removeSeries(id: number) {
    if (!confirm("حذف هذا المسلسل وجميع مواسمه وحلقاته؟")) return;
    try {
      await api(`/series/${id}`, { method: "DELETE" });
      if (selected?.id === id) setSelected(null);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف المسلسل");
    }
  }

  async function addSeason(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setError("");
    setNotice("");
    try {
      const updated = await api<Series>(`/series/${selected.id}/seasons`, {
        method: "POST",
        body: {
          season_number: Number(seasonNumber) || 1,
          cover_url: seasonCover,
          cover_big_url: seasonCoverBig,
        },
      });
      setSelected(updated);
      setSeasonNumber(String((Number(seasonNumber) || 1) + 1));
      setSeasonCover("");
      setSeasonCoverBig("");
      setNotice("تمت إضافة الموسم");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة الموسم");
    }
  }

  async function removeSeason(id: number) {
    if (!selected) return;
    if (!confirm("حذف الموسم وجميع حلقاته؟")) return;
    try {
      await api(`/seasons/${id}`, { method: "DELETE" });
      await open(selected.id);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الموسم");
    }
  }

  async function addEpisode(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setError("");
    setNotice("");
    try {
      await api(`/series/${selected.id}/episodes`, {
        method: "POST",
        body: {
          season_number: Number(epSeason) || 1,
          episode_num: Number(epNumber) || 1,
          title: epTitle,
          source_url: epUrl,
          container_extension: epContainer || "mp4",
          logo_url: epLogo,
        },
      });
      setEpTitle("");
      setEpUrl("");
      setEpLogo("");
      setEpContainer("mp4");
      setEpNumber(String((Number(epNumber) || 1) + 1));
      setNotice("تمت إضافة الحلقة");
      await open(selected.id);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة الحلقة");
    }
  }

  async function removeEpisode(id: number) {
    if (!selected) return;
    if (!confirm("حذف هذه الحلقة؟")) return;
    try {
      await api(`/episodes/${id}`, { method: "DELETE" });
      await open(selected.id);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الحلقة");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">المسلسلات</h1>
        <p className="mt-1 text-sm text-slate-500">إدارة المسلسلات والمواسم والحلقات المتاحة عبر /series/</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={create} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div>
          <label className="label">الاسم</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div>
          <label className="label">التصنيف</label>
          <select className="input" value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
            <option value="">بدون تصنيف</option>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
        <ImageInput label="غلاف المسلسل (Cover)" value={coverUrl} onChange={setCoverUrl} hint="رابط أو رفع صورة" />
        <ImageInput label="صورة الخلفية (Backdrop)" value={backdropUrl} onChange={setBackdropUrl} hint="رابط أو رفع صورة" />
        <div>
          <label className="label">تاريخ الإصدار</label>
          <input className="input" dir="ltr" value={releaseDate} onChange={(e) => setReleaseDate(e.target.value)} placeholder="2024-01-01" />
        </div>
        <div className="sm:col-span-2 xl:col-span-3">
          <label className="label">القصة</label>
          <input className="input" value={plot} onChange={(e) => setPlot(e.target.value)} />
        </div>
        <div className="flex items-end">
          <button className="btn-primary w-full" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة مسلسل"}
          </button>
        </div>
      </form>

      <div className="grid gap-6 xl:grid-cols-2">
        <div className="card overflow-hidden">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>#</th>
                  <th>الاسم</th>
                  <th>التصنيف</th>
                  <th>المواسم</th>
                  <th>الحلقات</th>
                  <th>إجراءات</th>
                </tr>
              </thead>
              <tbody>
                {items.length === 0 && (
                  <tr>
                    <td colSpan={6} className="py-10 text-center text-slate-400">
                      لا توجد مسلسلات بعد
                    </td>
                  </tr>
                )}
                {items.map((se) => (
                  <tr key={se.id} className={selected?.id === se.id ? "bg-brand-50/40" : undefined}>
                    <td className="text-slate-400">{se.id}</td>
                    <td className="font-semibold text-slate-800">{se.name}</td>
                    <td className="text-slate-600">{se.category_name || "—"}</td>
                    <td>{se.season_count}</td>
                    <td>{se.episode_count}</td>
                    <td>
                      <div className="flex flex-wrap gap-1.5">
                        <button className="btn-ghost btn-sm" onClick={() => open(se.id)}>
                          إدارة
                        </button>
                        <button className="btn-danger btn-sm" onClick={() => removeSeries(se.id)}>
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

        {selected && (
          <div className="card p-5">
            <div className="mb-4 flex items-center justify-between gap-3">
              <h2 className="text-lg font-bold text-slate-900">{selected.name}</h2>
              <button className="btn-ghost btn-sm" onClick={() => setSelected(null)}>
                إغلاق
              </button>
            </div>

            <form onSubmit={addSeason} className="mb-5 space-y-3 rounded-xl border border-slate-200 p-3">
              <div className="flex flex-wrap items-end gap-3">
                <div>
                  <label className="label">رقم الموسم</label>
                  <input className="input w-28" type="number" min={1} value={seasonNumber} onChange={(e) => setSeasonNumber(e.target.value)} />
                </div>
                <button className="btn-primary btn-sm">إضافة موسم</button>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <ImageInput label="غلاف الموسم (Cover)" value={seasonCover} onChange={setSeasonCover} hint="رابط أو رفع صورة" />
                <ImageInput label="غلاف الموسم الكبير (Cover Big)" value={seasonCoverBig} onChange={setSeasonCoverBig} hint="رابط أو رفع صورة" />
              </div>
            </form>

            <div className="mb-5 space-y-3">
              {(selected.seasons ?? []).length === 0 && (
                <p className="text-sm text-slate-400">لا توجد مواسم بعد.</p>
              )}
              {(selected.seasons ?? []).map((sn) => (
                <div key={sn.id} className="rounded-xl border border-slate-200 p-3">
                  <div className="mb-2 flex items-center justify-between">
                    <div className="font-semibold text-slate-800">
                      الموسم {sn.season_number}
                      <span className="ms-2 text-xs font-normal text-slate-400">({(sn.episodes ?? []).length} حلقة)</span>
                    </div>
                    <button className="btn-danger btn-sm" onClick={() => removeSeason(sn.id)}>
                      حذف الموسم
                    </button>
                  </div>
                  {(sn.episodes ?? []).length > 0 && (
                    <table className="table-base">
                      <thead>
                        <tr>
                          <th>#</th>
                          <th>العنوان</th>
                          <th>الصيغة</th>
                          <th>إجراء</th>
                        </tr>
                      </thead>
                      <tbody>
                        {(sn.episodes ?? []).map((ep) => (
                          <tr key={ep.id}>
                            <td className="text-slate-400">{ep.episode_num}</td>
                            <td className="font-medium text-slate-700">{ep.title}</td>
                            <td className="text-slate-500">{ep.container_extension}</td>
                            <td>
                              <button className="btn-danger btn-sm" onClick={() => removeEpisode(ep.id)}>
                                حذف
                              </button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
              ))}
            </div>

            <form onSubmit={addEpisode} className="grid gap-3 border-t border-slate-200 pt-4 sm:grid-cols-2">
              <div className="sm:col-span-2 text-sm font-semibold text-slate-700">إضافة حلقة</div>
              <div>
                <label className="label">الموسم</label>
                <input className="input" type="number" min={1} value={epSeason} onChange={(e) => setEpSeason(e.target.value)} />
              </div>
              <div>
                <label className="label">رقم الحلقة</label>
                <input className="input" type="number" min={1} value={epNumber} onChange={(e) => setEpNumber(e.target.value)} />
              </div>
              <div className="sm:col-span-2">
                <label className="label">العنوان</label>
                <input className="input" value={epTitle} onChange={(e) => setEpTitle(e.target.value)} required />
              </div>
              <div className="sm:col-span-2">
                <label className="label">رابط المصدر أو ملف من الخادم</label>
                <div className="flex gap-2">
                  <input
                    className="input min-w-0 flex-1"
                    dir="ltr"
                    value={epUrl}
                    onChange={(e) => setEpUrl(e.target.value)}
                    placeholder="http://... أو اختر ملفاً من الخادم"
                    required
                  />
                  <button type="button" className="btn-ghost shrink-0" onClick={() => setBrowserOpen(true)}>
                    اختيار من الخادم
                  </button>
                </div>
                {epUrl.startsWith("file:") && (
                  <p className="mt-1 text-xs text-emerald-600">
                    ملف محلي على الخادم بصيغة {epContainer} — يُبَث مباشرةً عبر /series/ دون تحويل.
                  </p>
                )}
              </div>
              <div className="sm:col-span-2">
                <ImageInput label="شعار الحلقة (اختياري)" value={epLogo} onChange={setEpLogo} hint="رابط أو رفع صورة" />
              </div>
              <div className="sm:col-span-2">
                <button className="btn-primary btn-sm">إضافة الحلقة</button>
              </div>
            </form>
          </div>
        )}
      </div>

      <MediaBrowser
        open={browserOpen}
        title="اختيار ملف الحلقة من الخادم"
        onClose={() => setBrowserOpen(false)}
        onSelect={pickEpisodeMedia}
      />
    </div>
  );
}
