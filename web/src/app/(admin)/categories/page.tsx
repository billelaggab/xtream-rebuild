"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Category } from "@/lib/types";

export default function CategoriesPage() {
  const [categories, setCategories] = useState<Category[]>([]);
  const [name, setName] = useState("");
  const [type, setType] = useState<"live" | "vod" | "series" | "radio">("live");
  const [sortOrder, setSortOrder] = useState("0");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      setCategories(await api<Category[]>("/categories"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل التصنيفات");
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
      await api<Category>("/categories", {
        method: "POST",
        body: { name, type, sort_order: Number(sortOrder) || 0 },
      });
      setName("");
      setSortOrder("0");
      setNotice("تم إنشاء التصنيف");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء التصنيف");
    } finally {
      setSaving(false);
    }
  }

  async function remove(id: number) {
    if (!confirm("حذف هذا التصنيف؟ ستبقى القنوات بدون تصنيف.")) return;
    try {
      await api(`/categories/${id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف التصنيف");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">التصنيفات</h1>
        <p className="mt-1 text-sm text-slate-500">تصنيف القنوات والأفلام والمسلسلات</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={create} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div>
          <label className="label">الاسم</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div>
          <label className="label">النوع</label>
          <select className="input" value={type} onChange={(e) => setType(e.target.value as "live" | "vod" | "series" | "radio")}>
            <option value="live">Live</option>
            <option value="vod">VOD</option>
            <option value="series">Series</option>
            <option value="radio">Radio</option>
          </select>
        </div>
        <div>
          <label className="label">ترتيب العرض</label>
          <input className="input" type="number" value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} />
        </div>
        <div className="flex items-end">
          <button className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة تصنيف"}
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
                <th>النوع</th>
                <th>الترتيب</th>
                <th>إجراء</th>
              </tr>
            </thead>
            <tbody>
              {categories.length === 0 && (
                <tr>
                  <td colSpan={5} className="py-10 text-center text-slate-400">
                    لا توجد تصنيفات
                  </td>
                </tr>
              )}
              {categories.map((c) => (
                <tr key={c.id}>
                  <td className="text-slate-400">{c.id}</td>
                  <td className="font-semibold text-slate-800">{c.name}</td>
                  <td>
                    <span className="badge-slate">{c.type}</span>
                  </td>
                  <td>{c.sort_order}</td>
                  <td>
                    <button className="btn-danger btn-sm" onClick={() => remove(c.id)}>
                      حذف
                    </button>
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
