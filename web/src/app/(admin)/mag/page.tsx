"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { MAGDevice, Subscriber } from "@/lib/types";

export default function MagDevicesPage() {
  const [devices, setDevices] = useState<MAGDevice[]>([]);
  const [subscribers, setSubscribers] = useState<Subscriber[]>([]);
  const [subscriberId, setSubscriberId] = useState("");
  const [mac, setMac] = useState("");
  const [model, setModel] = useState("MAG254");
  const [firmware, setFirmware] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const [devs, subs] = await Promise.all([
        api<MAGDevice[]>("/mag"),
        api<Subscriber[]>("/subscribers").catch(() => [] as Subscriber[]),
      ]);
      setDevices(devs);
      setSubscribers(subs);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل أجهزة MAG");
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
      await api<MAGDevice>("/mag", {
        method: "POST",
        body: {
          subscriber_id: Number(subscriberId),
          mac: mac.trim(),
          model: model.trim(),
          firmware: firmware.trim(),
          status: "active",
        },
      });
      setMac("");
      setFirmware("");
      setNotice("تمت إضافة جهاز MAG — يسجّل الآن عبر /portal.php");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إضافة الجهاز");
    } finally {
      setSaving(false);
    }
  }

  async function toggleStatus(d: MAGDevice) {
    setError("");
    setNotice("");
    try {
      await api<MAGDevice>(`/mag/${d.id}`, {
        method: "PUT",
        body: { status: d.status === "active" ? "disabled" : "active" },
      });
      setNotice(d.status === "active" ? "تم تعطيل الجهاز" : "تم تنشيط الجهاز");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث الجهاز");
    }
  }

  async function resetToken(d: MAGDevice) {
    setError("");
    setNotice("");
    try {
      await api<MAGDevice>(`/mag/${d.id}`, { method: "PUT", body: { reset_token: true } });
      setNotice("تم إبطال الترميز الحالي للجهاز");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إعادة تعيين الترميز");
    }
  }

  async function remove(d: MAGDevice) {
    if (!confirm(`حذف الجهاز ${d.mac}؟`)) return;
    setError("");
    setNotice("");
    try {
      await api(`/mag/${d.id}`, { method: "DELETE" });
      setNotice("تم حذف الجهاز");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الجهاز");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">أجهزة MAG / Stalker</h1>
        <p className="mt-1 text-sm text-slate-500">تسجيل أجهزة MAG وربطها بالمشتركين وإدارة حالة الجهاز عبر portal.php</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={createDevice} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-5">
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
          <label className="label">MAC Address</label>
          <input className="input" dir="ltr" value={mac} onChange={(e) => setMac(e.target.value)} required placeholder="00:1A:79:AB:CD:EF" />
        </div>
        <div>
          <label className="label">الموديل</label>
          <input className="input" dir="ltr" value={model} onChange={(e) => setModel(e.target.value)} placeholder="MAG254" />
        </div>
        <div>
          <label className="label">الإصدار (Firmware)</label>
          <input className="input" dir="ltr" value={firmware} onChange={(e) => setFirmware(e.target.value)} placeholder="اختياري" />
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
                <th>MAC</th>
                <th>المشترك</th>
                <th>الموديل</th>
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
                    لا توجد أجهزة MAG مسجلة
                  </td>
                </tr>
              )}
              {devices.map((d) => (
                <tr key={d.id}>
                  <td className="text-slate-400">{d.id}</td>
                  <td dir="ltr" className="font-mono text-xs font-semibold text-slate-800">
                    {d.mac}
                  </td>
                  <td className="text-slate-700">{d.subscriber_username ?? d.subscriber_id}</td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {d.model || "—"} {d.firmware ? `(${d.firmware})` : ""}
                  </td>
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
                      <button className="btn-ghost btn-sm" onClick={() => resetToken(d)}>
                        إبطال الترميز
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
