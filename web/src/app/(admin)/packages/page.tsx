"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Bouquet, Package } from "@/lib/types";

export default function PackagesPage() {
  const [packages, setPackages] = useState<Package[]>([]);
  const [bouquets, setBouquets] = useState<Bouquet[]>([]);
  const [name, setName] = useState("");
  const [maxConnections, setMaxConnections] = useState("1");
  const [durationDays, setDurationDays] = useState("30");
  const [isTrial, setIsTrial] = useState(false);
  const [selectedPackage, setSelectedPackage] = useState<number | "">("");
  const [selectedBouquet, setSelectedBouquet] = useState<number | "">("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    try {
      const [p, b] = await Promise.all([api<Package[]>("/packages"), api<Bouquet[]>("/bouquets")]);
      setPackages(p);
      setBouquets(b);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل الحزم");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function createPackage(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setNotice("");
    try {
      await api<Package>("/packages", {
        method: "POST",
        body: {
          name,
          max_connections: Number(maxConnections) || 1,
          duration_days: Number(durationDays) || 30,
          is_trial: isTrial,
        },
      });
      setName("");
      setNotice("تم إنشاء الحزمة");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء الحزمة");
    }
  }

  async function addBouquet(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedPackage || !selectedBouquet) return;
    setError("");
    try {
      await api<Package>(`/packages/${selectedPackage}/bouquets`, {
        method: "POST",
        body: { bouquet_id: Number(selectedBouquet) },
      });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر ربط الباقة");
    }
  }

  async function removeBouquet(packageId: number, bouquetId: number) {
    try {
      await api<Package>(`/packages/${packageId}/bouquets/${bouquetId}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر فصل الباقة");
    }
  }

  async function removePackage(id: number) {
    if (!confirm("حذف الحزمة؟")) return;
    try {
      await api(`/packages/${id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الحزمة");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الحزم</h1>
        <p className="mt-1 text-sm text-slate-500">حدود الاتصالات والمدة والباقات المضمّنة لكل حزمة اشتراك</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={createPackage} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-5">
        <div className="xl:col-span-2">
          <label className="label">اسم الحزمة</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required placeholder="مثال: شهرية VIP" />
        </div>
        <div>
          <label className="label">أقصى اتصالات</label>
          <input className="input" type="number" min={1} value={maxConnections} onChange={(e) => setMaxConnections(e.target.value)} />
        </div>
        <div>
          <label className="label">المدة (أيام)</label>
          <input className="input" type="number" min={1} value={durationDays} onChange={(e) => setDurationDays(e.target.value)} />
        </div>
        <div className="flex flex-col justify-end gap-2">
          <label className="flex items-center gap-2 text-sm text-slate-600">
            <input type="checkbox" checked={isTrial} onChange={(e) => setIsTrial(e.target.checked)} />
            حزمة تجريبية
          </label>
          <button className="btn-primary">إنشاء حزمة</button>
        </div>
      </form>

      <form onSubmit={addBouquet} className="card mb-6 flex flex-wrap items-end gap-3 p-5">
        <div className="min-w-[160px] flex-1">
          <label className="label">الحزمة</label>
          <select className="input" value={selectedPackage} onChange={(e) => setSelectedPackage(e.target.value ? Number(e.target.value) : "")}>
            <option value="">اختر حزمة</option>
            {packages.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </div>
        <div className="min-w-[160px] flex-1">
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
        <button className="btn-ghost">ربط الباقة بالحزمة</button>
      </form>

      <div className="grid gap-4 lg:grid-cols-2">
        {packages.length === 0 && (
          <div className="card col-span-full p-10 text-center text-slate-400">لا توجد حزم بعد</div>
        )}
        {packages.map((p) => (
          <div key={p.id} className="card p-5">
            <div className="mb-3 flex items-start justify-between">
              <div>
                <h2 className="font-bold text-slate-800">
                  {p.name} {p.is_trial && <span className="badge-amber mr-1">تجريبية</span>}
                </h2>
                <div className="mt-1 text-xs text-slate-500">
                  {p.max_connections} اتصال · {p.duration_days} يوم
                </div>
              </div>
              <button className="btn-danger btn-sm" onClick={() => removePackage(p.id)}>
                حذف
              </button>
            </div>
            <div className="flex flex-wrap gap-2">
              {p.bouquets.length === 0 && (
                <span className="text-sm text-amber-600">بدون باقات — ستكون القنوات غير مقيّدة لهذه الحزمة</span>
              )}
              {p.bouquets.map((b) => (
                <span key={b.id} className="inline-flex items-center gap-1 rounded-full bg-brand-50 py-1 pr-3 pl-1 text-xs font-semibold text-brand-700">
                  {b.name}
                  <button
                    onClick={() => removeBouquet(p.id, b.id)}
                    className="flex h-5 w-5 items-center justify-center rounded-full text-brand-400 hover:bg-red-100 hover:text-red-600"
                    title="فصل"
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
