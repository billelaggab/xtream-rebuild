"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Bouquet, Series, Stream } from "@/lib/types";

export default function BouquetsPage() {
  const [bouquets, setBouquets] = useState<Bouquet[]>([]);
  const [streams, setStreams] = useState<Stream[]>([]);
  const [seriesList, setSeriesList] = useState<Series[]>([]);
  const [name, setName] = useState("");
  const [selectedBouquet, setSelectedBouquet] = useState<number | "">("");
  const [selectedStream, setSelectedStream] = useState<number | "">("");
  const [selectedSeries, setSelectedSeries] = useState<number | "">("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    try {
      const [b, st, se] = await Promise.all([
        api<Bouquet[]>("/bouquets"),
        api<Stream[]>("/streams"),
        api<Series[]>("/series"),
      ]);
      setBouquets(b);
      setStreams(st.filter((s) => s.type === "live" || s.type === "vod" || s.type === "radio"));
      setSeriesList(se);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل الباقات");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function createBouquet(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setNotice("");
    try {
      await api<Bouquet>("/bouquets", { method: "POST", body: { name } });
      setName("");
      setNotice("تم إنشاء الباقة");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء الباقة");
    }
  }

  async function addItem(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedBouquet || !selectedStream) return;
    setError("");
    setNotice("");
    try {
      await api<Bouquet>(`/bouquets/${selectedBouquet}/items`, {
        method: "POST",
        body: { stream_id: Number(selectedStream) },
      });
      setNotice("تمت إضافة القناة إلى الباقة");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّرت إضافة القناة");
    }
  }

  async function addSeries(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedBouquet || !selectedSeries) return;
    setError("");
    setNotice("");
    try {
      await api(`/bouquets/${selectedBouquet}/series`, {
        method: "POST",
        body: { series_id: Number(selectedSeries) },
      });
      setNotice("تمت إضافة المسلسل إلى الباقة");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّرت إضافة المسلسل");
    }
  }

  async function removeItem(bouquetId: number, streamId: number) {
    try {
      await api<Bouquet>(`/bouquets/${bouquetId}/items/${streamId}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّرت إزالة القناة");
    }
  }

  async function removeSeries(bouquetId: number, seriesId: number) {
    try {
      await api(`/bouquets/${bouquetId}/series/${seriesId}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّرت إزالة المسلسل");
    }
  }

  async function removeBouquet(id: number) {
    if (!confirm("حذف الباقة؟")) return;
    try {
      await api(`/bouquets/${id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الباقة");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الباقات (Bouquets)</h1>
        <p className="mt-1 text-sm text-slate-500">مجموعات القنوات والأفلام والمسلسلات التي تُمنح للمشتركين عبر الحزم</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <div className="mb-6 grid gap-4 lg:grid-cols-2">
        <form onSubmit={createBouquet} className="card flex items-end gap-3 p-5">
          <div className="flex-1">
            <label className="label">اسم باقة جديدة</label>
            <input className="input" value={name} onChange={(e) => setName(e.target.value)} required placeholder="مثال: باقة الرياضة" />
          </div>
          <button className="btn-primary">إنشاء</button>
        </form>

        <form onSubmit={addItem} className="card flex flex-wrap items-end gap-3 p-5">
          <div className="min-w-[140px] flex-1">
            <label className="label">الباقة</label>
            <select className="input" value={selectedBouquet} onChange={(e) => setSelectedBouquet(e.target.value ? Number(e.target.value) : "")}>
              <option value="">اختر باقة</option>
              {bouquets.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </select>
          </div>
          <div className="min-w-[160px] flex-1">
            <label className="label">القناة / الفيلم / الإذاعة</label>
            <select className="input" value={selectedStream} onChange={(e) => setSelectedStream(e.target.value ? Number(e.target.value) : "")}>
              <option value="">اختر عنصراً</option>
              {streams.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name} ({s.type})
                </option>
              ))}
            </select>
          </div>
          <button className="btn-primary">إضافة</button>
        </form>

        <form onSubmit={addSeries} className="card flex flex-wrap items-end gap-3 p-5 lg:col-span-2">
          <div className="min-w-[140px] flex-1">
            <label className="label">الباقة</label>
            <select className="input" value={selectedBouquet} onChange={(e) => setSelectedBouquet(e.target.value ? Number(e.target.value) : "")}>
              <option value="">اختر باقة</option>
              {bouquets.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </select>
          </div>
          <div className="min-w-[180px] flex-1">
            <label className="label">المسلسل</label>
            <select className="input" value={selectedSeries} onChange={(e) => setSelectedSeries(e.target.value ? Number(e.target.value) : "")}>
              <option value="">اختر مسلسلاً</option>
              {seriesList.map((se) => (
                <option key={se.id} value={se.id}>
                  {se.name} ({se.episode_count} حلقة)
                </option>
              ))}
            </select>
          </div>
          <button className="btn-primary">إضافة مسلسل</button>
        </form>
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        {bouquets.length === 0 && (
          <div className="card col-span-full p-10 text-center text-slate-400">لا توجد باقات بعد</div>
        )}
        {bouquets.map((b) => (
          <div key={b.id} className="card p-5">
            <div className="mb-3 flex items-center justify-between">
              <div>
                <h2 className="font-bold text-slate-800">{b.name}</h2>
                <div className="text-xs text-slate-400">
                  {b.items.length} قناة · {(b.series ?? []).length} مسلسل
                </div>
              </div>
              <button className="btn-danger btn-sm" onClick={() => removeBouquet(b.id)}>
                حذف الباقة
              </button>
            </div>

            <div className="mb-2 text-xs font-semibold text-slate-500">القنوات والأفلام والإذاعات</div>
            <div className="mb-4 flex flex-wrap gap-2">
              {b.items.length === 0 && <span className="text-sm text-slate-400">لا توجد عناصر في هذه الباقة</span>}
              {b.items.map((item) => (
                <span key={item.id} className="inline-flex items-center gap-1 rounded-full bg-slate-100 py-1 pr-3 pl-1 text-xs font-medium text-slate-700">
                  {item.name}
                  <button
                    onClick={() => removeItem(b.id, item.id)}
                    className="flex h-5 w-5 items-center justify-center rounded-full text-slate-400 hover:bg-red-100 hover:text-red-600"
                    title="إزالة"
                  >
                    ×
                  </button>
                </span>
              ))}
            </div>

            <div className="mb-2 text-xs font-semibold text-slate-500">المسلسلات</div>
            <div className="flex flex-wrap gap-2">
              {(b.series ?? []).length === 0 && <span className="text-sm text-slate-400">لا توجد مسلسلات في هذه الباقة</span>}
              {(b.series ?? []).map((se) => (
                <span key={se.id} className="inline-flex items-center gap-1 rounded-full bg-brand-50 py-1 pr-3 pl-1 text-xs font-medium text-brand-700">
                  {se.name}
                  <button
                    onClick={() => removeSeries(b.id, se.id)}
                    className="flex h-5 w-5 items-center justify-center rounded-full text-brand-400 hover:bg-red-100 hover:text-red-600"
                    title="إزالة"
                  >
                    ×
                  </button>
                </span>
              ))}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
