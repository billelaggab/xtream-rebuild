"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { EnigmaDevice, Subscriber } from "@/lib/types";

export default function EnigmaDevicesPage() {
  const [devices, setDevices] = useState<EnigmaDevice[]>([]);
  const [subscribers, setSubscribers] = useState<Subscriber[]>([]);
  const [subscriberId, setSubscriberId] = useState("");
  const [deviceKey, setDeviceKey] = useState("");
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const [devs, subs] = await Promise.all([
        api<EnigmaDevice[]>("/enigma"),
        api<Subscriber[]>("/subscribers").catch(() => [] as Subscriber[]),
      ]);
      setDevices(devs);
      setSubscribers(subs);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل أجهزة Enigma2");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function createDevice(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await api<EnigmaDevice>("/enigma", {
        method: "POST",
        body: {
          subscriber_id: Number(subscriberId),
          device_key: deviceKey.trim(),
          name: name.trim(),
          status: "active",
        },
      });
      setDeviceKey("");
      setName("");
      setNotice("تمت إضافة جهاز Enigma2 — يستخدم المفتاح عبر /enigma2.php");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة الجهاز");
    } finally {
      setSaving(false);
    }
  }

  async function toggleStatus(d: EnigmaDevice) {
    setError("");
    setNotice("");
    try {
      await api<EnigmaDevice>(`/enigma/${d.id}`, {
        method: "PUT",
        body: { status: d.status === "active" ? "disabled" : "active" },
      });
      setNotice(d.status === "active" ? "تم تعطيل الجهاز" : "تم تنشيط الجهاز");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الجهاز");
    }
  }

  async function remove(d: EnigmaDevice) {
    if (!confirm(`حذف الجهاز ${d.device_key}؟`)) return;
    setError("");
    setNotice("");
    try {
      await api(`/enigma/${d.id}`, { method: "DELETE" });
      setNotice("تم حذف الجهاز");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الجهاز");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">أجهزة Enigma2</h1>
        <p className="mt-1 text-sm text-slate-500">ربط أجهزة الاستقبال (Dreambox/Vu+) بالمشتركين وإدارة مفاتيح الأجهزة</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={createDevice} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div>
          <label className="label">المشترك</label>
          <select className="input" value={subscriberId} onChange={(e) => setSubscriberId(e.target.value)} required>
            <option value="">اختر مشتركاً</option>
            {subscribers.map((s) => (
              <option key={s.id} value={s.id}>
                {s.username}
              </option>
            ))}
          </select>
        </div>
        <div>
          <label className="label">مفتاح الجهاز (Device Key)</label>
          <input className="input" dir="ltr" value={deviceKey} onChange={(e) => setDeviceKey(e.target.value)} required placeholder="STB-SERIAL-001" />
        </div>
        <div>
          <label className="label">الاسم</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="مثال: صالة الجلوس" />
        </div>
        <div className="flex items-end">
          <button type="submit" className="btn-primary w-full" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : "إضافة الجهاز"}
          </button>
        </div>
      </form>

      <div className="card overflow-hidden">
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">الأجهزة ({devices.length})</h2>
          <button onClick={load} className="btn-ghost btn-sm">
            تحديث
          </button>
        </div>
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>المفتاح</th>
                <th>الاسم</th>
                <th>المشترك</th>
                <th>الحالة</th>
                <th>آخر ظهور</th>
                <th>IP</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {devices.length === 0 && (
                <tr>
                  <td colSpan={8} className="py-10 text-center text-slate-400">
                    لا توجد أجهزة Enigma2 مسجلة
                  </td>
                </tr>
              )}
              {devices.map((d) => (
                <tr key={d.id}>
                  <td className="text-slate-400">{d.id}</td>
                  <td dir="ltr" className="font-mono text-xs font-semibold text-slate-800">
                    {d.device_key}
                  </td>
                  <td className="text-slate-700">{d.name || "—"}</td>
                  <td className="text-slate-700">{d.subscriber_username ?? d.subscriber_id}</td>
                  <td>
                    {d.status === "active" ? <span className="badge-green">نشط</span> : <span className="badge-red">معطّل</span>}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {d.last_seen_at ? new Date(d.last_seen_at).toLocaleString("ar") : "—"}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {d.last_ip || "—"}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" onClick={() => toggleStatus(d)}>
                        {d.status === "active" ? "تعطيل" : "تنشيط"}
                      </button>
                      <button className="btn-danger btn-sm" onClick={() => remove(d)}>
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
