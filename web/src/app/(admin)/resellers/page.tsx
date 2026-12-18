"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Package, Reseller } from "@/lib/types";

export default function ResellersPage() {
  const [resellers, setResellers] = useState<Reseller[]>([]);
  const [packages, setPackages] = useState<Package[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [credits, setCredits] = useState("0");
  const [packageIds, setPackageIds] = useState<number[]>([]);

  const [selected, setSelected] = useState<Reseller | null>(null);
  const [creditAmount, setCreditAmount] = useState("");
  const [creditReason, setCreditReason] = useState("");
  const [editPackageIds, setEditPackageIds] = useState<number[]>([]);

  const load = useCallback(async () => {
    try {
      const [list, pkgs] = await Promise.all([
        api<Reseller[]>("/resellers"),
        api<Package[]>("/packages"),
      ]);
      setResellers(list);
      setPackages(pkgs);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل الريسلرين");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  function togglePackage(list: number[], id: number): number[] {
    return list.includes(id) ? list.filter((x) => x !== id) : [...list, id];
  }

  async function create(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const created = await api<Reseller>("/resellers", {
        method: "POST",
        body: {
          username,
          password,
          credits: Number(credits) || 0,
          package_ids: packageIds,
        },
      });
      setNotice(`تم إنشاء الريسلر «${created.username}»`);
      setUsername("");
      setPassword("");
      setCredits("0");
      setPackageIds([]);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء الريسلر");
    } finally {
      setSaving(false);
    }
  }

  function pick(rs: Reseller) {
    setSelected(rs);
    setEditPackageIds(rs.packages.map((p) => p.id));
    setCreditAmount("");
    setCreditReason("");
  }

  async function toggleStatus(rs: Reseller) {
    try {
      await api<Reseller>(`/resellers/${rs.id}`, {
        method: "PUT",
        body: { status: rs.status === "active" ? "disabled" : "active" },
      });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الحالة");
    }
  }

  async function remove(rs: Reseller) {
    if (!confirm(`حذف الريسلر «${rs.username}»؟`)) return;
    try {
      await api(`/resellers/${rs.id}`, { method: "DELETE" });
      if (selected?.id === rs.id) setSelected(null);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الريسلر");
    }
  }

  async function addCredits(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    setError("");
    setNotice("");
    try {
      const updated = await api<Reseller>(`/resellers/${selected.id}/credits`, {
        method: "POST",
        body: { amount: Number(creditAmount) || 0, reason: creditReason },
      });
      setSelected(updated);
      setCreditAmount("");
      setCreditReason("");
      setNotice("تم تحديث الرصيد");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تعديل الرصيد");
    }
  }

  async function savePackages() {
    if (!selected) return;
    setError("");
    setNotice("");
    try {
      const updated = await api<Reseller>(`/resellers/${selected.id}/packages`, {
        method: "PUT",
        body: { package_ids: editPackageIds },
      });
      setSelected(updated);
      setNotice("تم تحديث الحزم المسموحة");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الحزم");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الريسلرون</h1>
        <p className="mt-1 text-sm text-slate-500">حسابات الريسلرين، الأرصدة، والحزم المسموح لها بإنشاء مشتركين</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={create} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div>
          <label className="label">اسم المستخدم</label>
          <input className="input" dir="ltr" value={username} onChange={(e) => setUsername(e.target.value)} required />
        </div>
        <div>
          <label className="label">كلمة المرور</label>
          <input className="input" dir="ltr" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required minLength={4} />
        </div>
        <div>
          <label className="label">رصيد ابتدائي</label>
          <input className="input" type="number" step="0.01" value={credits} onChange={(e) => setCredits(e.target.value)} />
        </div>
        <div className="sm:col-span-2 xl:col-span-3">
          <label className="label">الحزم المسموحة</label>
          <div className="flex flex-wrap gap-2">
            {packages.map((p) => (
              <label
                key={p.id}
                className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium ${
                  packageIds.includes(p.id)
                    ? "border-brand-300 bg-brand-50 text-brand-700"
                    : "border-slate-200 bg-white text-slate-600"
                }`}
              >
                <input
                  type="checkbox"
                  className="accent-brand-600"
                  checked={packageIds.includes(p.id)}
                  onChange={() => setPackageIds(togglePackage(packageIds, p.id))}
                />
                {p.name}
              </label>
            ))}
            {packages.length === 0 && <span className="text-sm text-slate-400">لا توجد حزم</span>}
          </div>
        </div>
        <div className="flex items-end sm:col-span-2 xl:col-span-4">
          <button className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة ريسلر"}
          </button>
        </div>
      </form>

      <div className="grid gap-6 xl:grid-cols-3">
        <div className="card overflow-hidden xl:col-span-2">
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>#</th>
                  <th>المستخدم</th>
                  <th>الرصيد</th>
                  <th>الحزم</th>
                  <th>الحالة</th>
                  <th>إجراءات</th>
                </tr>
              </thead>
              <tbody>
                {resellers.length === 0 && (
                  <tr>
                    <td colSpan={6} className="py-10 text-center text-slate-400">
                      لا يوجد ريسلرون بعد
                    </td>
                  </tr>
                )}
                {resellers.map((rs) => (
                  <tr key={rs.id} className={selected?.id === rs.id ? "bg-brand-50/40" : undefined}>
                    <td className="text-slate-400">{rs.id}</td>
                    <td className="font-semibold text-slate-800" dir="ltr">
                      {rs.username}
                    </td>
                    <td className="font-semibold text-slate-700">{rs.credits}</td>
                    <td>
                      <div className="flex flex-wrap gap-1">
                        {rs.packages.map((p) => (
                          <span key={p.id} className="badge-slate">
                            {p.name}
                          </span>
                        ))}
                        {rs.packages.length === 0 && <span className="text-slate-400">—</span>}
                      </div>
                    </td>
                    <td>{rs.status === "active" ? <span className="badge-green">نشط</span> : <span className="badge-red">معطّل</span>}</td>
                    <td>
                      <div className="flex flex-wrap gap-1.5">
                        <button className="btn-ghost btn-sm" onClick={() => pick(rs)}>
                          إدارة
                        </button>
                        <button className="btn-ghost btn-sm" onClick={() => toggleStatus(rs)}>
                          {rs.status === "active" ? "تعطيل" : "تفعيل"}
                        </button>
                        <button className="btn-danger btn-sm" onClick={() => remove(rs)}>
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
          <div className="card space-y-5 p-5">
            <div className="flex items-center justify-between">
              <h2 className="text-lg font-bold text-slate-900" dir="ltr">
                {selected.username}
              </h2>
              <button className="btn-ghost btn-sm" onClick={() => setSelected(null)}>
                إغلاق
              </button>
            </div>

            <div>
              <div className="text-sm text-slate-500">الرصيد الحالي</div>
              <div className="text-2xl font-bold text-slate-900">{selected.credits}</div>
            </div>

            <form onSubmit={addCredits} className="space-y-3 border-t border-slate-200 pt-4">
              <div className="text-sm font-semibold text-slate-700">تعديل الرصيد</div>
              <div>
                <label className="label">المبلغ (سالب للخصم)</label>
                <input className="input" type="number" step="0.01" value={creditAmount} onChange={(e) => setCreditAmount(e.target.value)} required />
              </div>
              <div>
                <label className="label">السبب</label>
                <input className="input" value={creditReason} onChange={(e) => setCreditReason(e.target.value)} placeholder="شحن يدوي" />
              </div>
              <button className="btn-primary btn-sm">تطبيق</button>
            </form>

            <div className="space-y-3 border-t border-slate-200 pt-4">
              <div className="text-sm font-semibold text-slate-700">الحزم المسموحة</div>
              <div className="flex flex-wrap gap-2">
                {packages.map((p) => (
                  <label
                    key={p.id}
                    className={`inline-flex cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium ${
                      editPackageIds.includes(p.id)
                        ? "border-brand-300 bg-brand-50 text-brand-700"
                        : "border-slate-200 bg-white text-slate-600"
                    }`}
                  >
                    <input
                      type="checkbox"
                      className="accent-brand-600"
                      checked={editPackageIds.includes(p.id)}
                      onChange={() => setEditPackageIds(togglePackage(editPackageIds, p.id))}
                    />
                    {p.name}
                  </label>
                ))}
              </div>
              <button className="btn-primary btn-sm" onClick={savePackages}>
                حفظ الحزم
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
