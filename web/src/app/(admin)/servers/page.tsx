"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Server } from "@/lib/types";

export default function ServersPage() {
  const [servers, setServers] = useState<Server[]>([]);
  const [name, setName] = useState("");
  const [host, setHost] = useState("");
  const [httpPort, setHttpPort] = useState("8080");
  const [httpsPort, setHttpsPort] = useState("8443");
  const [rtmpPort, setRtmpPort] = useState("8880");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    try {
      setServers(await api<Server[]>("/servers"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل السيرفرات");
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, 10000);
    return () => clearInterval(timer);
  }, [load]);

  async function createServer(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setNotice("");
    try {
      await api<Server>("/servers", {
        method: "POST",
        body: {
          name,
          host,
          http_port: Number(httpPort) || 8080,
          https_port: Number(httpsPort) || 8443,
          rtmp_port: Number(rtmpPort) || 8880,
          is_main: false,
        },
      });
      setName("");
      setHost("");
      setNotice("تمت إضافة السيرفر — سيظهر متصلاً بعد أول نبضة من streamd");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر إنشاء السيرفر");
    }
  }

  async function removeServer(id: number) {
    if (!confirm("حذف السيرفر؟")) return;
    setError("");
    try {
      await api(`/servers/${id}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف السيرفر");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">السيرفرات</h1>
        <p className="mt-1 text-sm text-slate-500">عُقد البث التي يشغّلها streamd</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={createServer} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-6">
        <div className="xl:col-span-2">
          <label className="label">اسم السيرفر</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required />
        </div>
        <div>
          <label className="label">المضيف / IP</label>
          <input className="input" dir="ltr" value={host} onChange={(e) => setHost(e.target.value)} required />
        </div>
        <div>
          <label className="label">HTTP</label>
          <input className="input" type="number" value={httpPort} onChange={(e) => setHttpPort(e.target.value)} />
        </div>
        <div>
          <label className="label">HTTPS</label>
          <input className="input" type="number" value={httpsPort} onChange={(e) => setHttpsPort(e.target.value)} />
        </div>
        <div className="flex items-end">
          <button className="btn-primary w-full">إضافة</button>
        </div>
      </form>

      <div className="card overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>الاسم</th>
                <th>العنوان</th>
                <th>المنافذ (HTTP / HTTPS / RTMP)</th>
                <th>الحالة</th>
                <th>آخر نبضة</th>
                <th>إجراء</th>
              </tr>
            </thead>
            <tbody>
              {servers.map((s) => (
                <tr key={s.id}>
                  <td className="text-slate-400">{s.id}</td>
                  <td className="font-semibold text-slate-800">
                    {s.name} {s.is_main && <span className="badge-slate mr-1">رئيسي</span>}
                  </td>
                  <td dir="ltr" className="text-slate-600">
                    {s.host}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {s.http_port} / {s.https_port} / {s.rtmp_port}
                  </td>
                  <td>
                    {s.status === "online" ? <span className="badge-green">متصل</span> : <span className="badge-red">غير متصل</span>}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {s.last_heartbeat_at ? new Date(s.last_heartbeat_at).toLocaleString("ar") : "—"}
                  </td>
                  <td>
                    {!s.is_main && (
                      <button className="btn-danger btn-sm" onClick={() => removeServer(s.id)}>
                        حذف
                      </button>
                    )}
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
