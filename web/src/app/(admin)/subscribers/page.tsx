"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Package, Subscriber } from "@/lib/types";

type CreateResult = {
  subscriber: Subscriber;
  generated_password?: string;
};

export default function SubscribersPage() {
  const [subscribers, setSubscribers] = useState<Subscriber[]>([]);
  const [packages, setPackages] = useState<Package[]>([]);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [packageId, setPackageId] = useState<string>("");
  const [maxConnections, setMaxConnections] = useState("1");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    try {
      const [s, p] = await Promise.all([api<Subscriber[]>("/subscribers"), api<Package[]>("/packages")]);
      setSubscribers(s);
      setPackages(p);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل المشتركين");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function createSubscriber(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setNotice("");
    try {
      const payload: Record<string, unknown> = {
        username,
        max_connections: Number(maxConnections) || 1,
      };
      if (password) payload.password = password;
      if (packageId) payload.package_id = Number(packageId);
      const res = await api<CreateResult>("/subscribers", { method: "POST", body: payload });
      const creds = res.generated_password
        ? ` — كلمة المرور المولّدة: ${res.generated_password} (احفظها الآن)`
        : "";
      setNotice(`تم إنشاء المشترك «${res.subscriber.username}»${creds}`);
      setUsername("");
      setPassword("");
      setPackageId("");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء المشترك");
    }
  }

  async function toggleActive(sub: Subscriber) {
    try {
      await api<Subscriber>(`/subscribers/${sub.id}`, {
        method: "PUT",
        body: { active: !sub.active },
      });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الحالة");
    }
  }

  async function removeSubscriber(id: number) {
    if (!confirm("حذف المشترك نهائياً؟")) return;
    try {
      await api(`/subscribers/${id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف المشترك");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">المشتركون</h1>
        <p className="mt-1 text-sm text-slate-500">حسابات العملاء التي تستخدم player_api.php و M3U و HLS</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm leading-6 text-emerald-700">{notice}</p>}

      <form onSubmit={createSubscriber} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-6">
        <div>
          <label className="label">اسم المستخدم</label>
          <input className="input" dir="ltr" value={username} onChange={(e) => setUsername(e.target.value)} required />
        </div>
        <div>
          <label className="label">كلمة المرور (اختياري)</label>
          <input className="input" dir="ltr" value={password} onChange={(e) => setPassword(e.target.value)} placeholder="توليد تلقائي" />
        </div>
        <div>
          <label className="label">الحزمة</label>
          <select className="input" value={packageId} onChange={(e) => setPackageId(e.target.value)}>
            <option value="">بدون حزمة</option>
            {packages.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className="label">أقصى اتصالات</label>
          <input className="input" type="number" min={1} value={maxConnections} onChange={(e) => setMaxConnections(e.target.value)} />
        </div>
        <div className="flex items-end xl:col-span-2">
          <button className="btn-primary w-full">إضافة مشترك</button>
        </div>
      </form>

      <div className="card overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>المستخدم</th>
                <th>الحزمة</th>
                <th>الانتهاء</th>
                <th>الاتصالات</th>
                <th>الحالة</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {subscribers.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-slate-400">
                    لا يوجد مشتركون بعد
                  </td>
                </tr>
              )}
              {subscribers.map((sub) => (
                <tr key={sub.id}>
                  <td className="text-slate-400">{sub.id}</td>
                  <td className="font-semibold text-slate-800" dir="ltr">
                    {sub.username}
                  </td>
                  <td className="text-slate-600">{sub.package_name ?? "—"}</td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {sub.expires_at ? new Date(sub.expires_at).toLocaleDateString("ar") : "بلا انتهاء"}
                  </td>
                  <td>{sub.max_connections}</td>
                  <td>
                    {sub.active ? <span className="badge-green">نشط</span> : <span className="badge-red">معطّل</span>}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" onClick={() => toggleActive(sub)}>
                        {sub.active ? "تعطيل" : "تفعيل"}
                      </button>
                      <button className="btn-danger btn-sm" onClick={() => removeSubscriber(sub.id)}>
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
