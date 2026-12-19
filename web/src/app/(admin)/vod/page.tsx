"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import ImageInput from "@/components/ImageInput";
import MediaBrowser from "@/components/MediaBrowser";
import type { Category, MediaEntry, VOD } from "@/lib/types";

export default function VODPage() {
  const [items, setItems] = useState<VOD[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const [name, setName] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [sourceUrl, setSourceUrl] = useState("");
  const [logoUrl, setLogoUrl] = useState("");
  const [backdropUrl, setBackdropUrl] = useState("");
  const [container, setContainer] = useState("mp4");
  const [releaseDate, setReleaseDate] = useState("");
  const [plot, setPlot] = useState("");
  const [browserOpen, setBrowserOpen] = useState(false);

  function pickMedia(entry: MediaEntry) {
    if (entry.source_url) setSourceUrl(entry.source_url);
    if (entry.extension) setContainer(entry.extension);
    if (!name.trim()) {
      setName(entry.name.replace(/\.[^.]+$/, ""));
    }
    setNotice(`تم اختيار الملف «${entry.name}» من الخادم`);
  }

  const load = useCallback(async () => {
    try {
      const [vods, cats] = await Promise.all([
        api<VOD[]>("/vod"),
        api<Category[]>("/categories"),
      ]);
      setItems(vods);
      setCategories(cats.filter((c) => c.type === "vod"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل الأفلام");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const created = await api<VOD>("/vod", {
        method: "POST",
        body: {
          name,
          category_id: categoryId ? Number(categoryId) : null,
          source_url: sourceUrl,
          logo_url: logoUrl,
          backdrop_url: backdropUrl,
          container_extension: container || "mp4",
          release_date: releaseDate,
          plot,
        },
      });
      setNotice(`تمت إضافة الفيلم «${created.name}»`);
      setName("");
      setSourceUrl("");
      setLogoUrl("");
      setBackdropUrl("");
      setReleaseDate("");
      setPlot("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة الفيلم");
    } finally {
      setSaving(false);
    }
  }

  async function toggle(item: VOD) {
    try {
      await api(`/vod/${item.id}`, { method: "PUT", body: { enabled: !item.enabled } });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الحالة");
    }
  }

  async function remove(id: number) {
    if (!confirm("حذف هذا الفيلم نهائياً؟")) return;
    try {
      await api(`/vod/${id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الفيلم");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الأفلام (VOD)</h1>
        <p className="mt-1 text-sm text-slate-500">مكتبة الأفلام المتاحة عبر player_api.php و /movie/</p>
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
        <div className="sm:col-span-2">
          <label className="label">رابط المصدر أو ملف من الخادم</label>
          <div className="flex gap-2">
            <input
              className="input min-w-0 flex-1"
              dir="ltr"
              value={sourceUrl}
              onChange={(e) => setSourceUrl(e.target.value)}
              placeholder="http://... أو اختر ملفاً من الخادم"
              required
            />
            <button type="button" className="btn-ghost shrink-0" onClick={() => setBrowserOpen(true)}>
              اختيار من الخادم
            </button>
          </div>
          {sourceUrl.startsWith("file:") && (
            <p className="mt-1 text-xs text-emerald-600">ملف محلي على الخادم — يُبَث مباشرةً عبر /movie/ دون تحويل.</p>
          )}
        </div>
        <ImageInput label="بوستر الفيلم (Logo)" value={logoUrl} onChange={setLogoUrl} hint="رابط أو رفع صورة" />
        <ImageInput label="صورة الخلفية (Backdrop)" value={backdropUrl} onChange={setBackdropUrl} hint="رابط أو رفع صورة" />
        <div>
          <label className="label">الصيغة</label>
          <input className="input" dir="ltr" value={container} onChange={(e) => setContainer(e.target.value)} />
        </div>
        <div>
          <label className="label">تاريخ الإصدار</label>
          <input className="input" dir="ltr" value={releaseDate} onChange={(e) => setReleaseDate(e.target.value)} placeholder="2024-01-01" />
        </div>
        <div>
          <label className="label">القصة</label>
          <input className="input" value={plot} onChange={(e) => setPlot(e.target.value)} />
        </div>
        <div className="flex items-end xl:col-span-4">
          <button className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة فيلم"}
          </button>
        </div>
      </form>

      <div className="card overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>الاسم</th>
                <th>التصنيف</th>
                <th>الصيغة</th>
                <th>التاريخ</th>
                <th>الحالة</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {items.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-slate-400">
                    لا توجد أفلام بعد
                  </td>
                </tr>
              )}
              {items.map((v) => (
                <tr key={v.id}>
                  <td className="text-slate-400">{v.id}</td>
                  <td className="font-semibold text-slate-800">{v.name}</td>
                  <td className="text-slate-600">{v.category_name || "—"}</td>
                  <td className="text-slate-500">{v.container_extension}</td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {v.release_date || "—"}
                  </td>
                  <td>{v.enabled ? <span className="badge-green">مفعّل</span> : <span className="badge-red">معطّل</span>}</td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" onClick={() => toggle(v)}>
                        {v.enabled ? "تعطيل" : "تفعيل"}
                      </button>
                      <button className="btn-danger btn-sm" onClick={() => remove(v.id)}>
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

      <MediaBrowser
        open={browserOpen}
        title="اختيار ملف الفيلم من الخادم"
        onClose={() => setBrowserOpen(false)}
        onSelect={pickMedia}
      />
    </div>
  );
}
