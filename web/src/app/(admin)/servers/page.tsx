"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { Server, ServerTestResult } from "@/lib/types";

export default function ServersPage() {
  const [servers, setServers] = useState<Server[]>([]);
  const [name, setName] = useState("");
  const [host, setHost] = useState("");
  const [httpPort, setHttpPort] = useState("8080");
  const [httpsPort, setHttpsPort] = useState("8443");
  const [rtmpPort, setRtmpPort] = useState("8880");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [testingId, setTestingId] = useState<number | null>(null);
  const [testResults, setTestResults] = useState<Record<number, ServerTestResult>>({});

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

  async function testServer(id: number) {
    setTestingId(id);
    setError("");
    setNotice("");
    try {
      const result = await api<ServerTestResult>(`/servers/${id}/test`, { method: "POST" });
      setTestResults((prev) => ({ ...prev, [id]: result }));
      setNotice(
        result.reachable
          ? `السيرفر يستجيب (آخر نبضة منذ ${Math.round(result.heartbeat_age_seconds ?? 0)} ثانية)`
          : result.tcp_reachable
            ? "منفذ HTTP مفتوح لكن لا توجد نبضة حديثة من streamd"
            : "السيرفر غير قابل للوصول (TCP)",
      );
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر اختبار السيرفر");
    } finally {
      setTestingId(null);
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
        <p className="mt-1 text-sm text-slate-500">عُقد البث التي يشغّلها streamd مع القياس عن بُعد (CPU / ذاكرة / شبكة)</p>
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
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">العُقد ({servers.length})</h2>
          <button onClick={load} className="btn-ghost btn-sm">
            تحديث
          </button>
        </div>
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>#</th>
                <th>الاسم</th>
                <th>العنوان</th>
                <th>الحالة</th>
                <th>CPU %</th>
                <th>Load</th>
                <th>Mem %</th>
                <th>Net Mbps</th>
                <th>بث / عملاء</th>
                <th>الإصدار</th>
                <th>آخر نبضة</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {servers.map((s) => {
                const test = testResults[s.id];
                return (
                  <tr key={s.id}>
                    <td className="text-slate-400">{s.id}</td>
                    <td className="font-semibold text-slate-800">
                      {s.name} {s.is_main && <span className="badge-slate mr-1">رئيسي</span>}
                    </td>
                    <td dir="ltr" className="text-slate-600">
                      {s.host}
                      <div className="text-[11px] text-slate-400">
                        {s.http_port} / {s.https_port} / {s.rtmp_port}
                      </div>
                    </td>
                    <td>
                      {s.status === "online" ? <span className="badge-green">متصل</span> : <span className="badge-red">غير متصل</span>}
                      {test && (
                        <div className="mt-1 text-[11px] text-slate-500">
                          {test.tcp_reachable ? "TCP متاح" : "TCP مغلق"}
                        </div>
                      )}
                    </td>
                    <td dir="ltr" className="text-xs text-slate-600">
                      {s.cpu_percent.toFixed(1)}
                    </td>
                    <td dir="ltr" className="text-xs text-slate-600">
                      {s.load_avg.toFixed(2)}
                    </td>
                    <td dir="ltr" className="text-xs text-slate-600">
                      {s.mem_percent.toFixed(1)}
                    </td>
                    <td dir="ltr" className="text-xs text-slate-600">
                      {s.net_mbps.toFixed(2)}
                    </td>
                    <td dir="ltr" className="text-xs text-slate-600">
                      {s.active_streams} / {s.active_clients}
                      <div className="text-[11px] text-slate-400">
                        وزن {s.weight} · حد {s.max_streams > 0 ? s.max_streams : "∞"}
                      </div>
                    </td>
                    <td dir="ltr" className="text-xs text-slate-500">
                      {s.agent_version || "—"}
                    </td>
                    <td dir="ltr" className="text-xs text-slate-500">
                      {s.last_heartbeat_at ? new Date(s.last_heartbeat_at).toLocaleString("ar") : "—"}
                    </td>
                    <td>
                      <div className="flex flex-wrap gap-1.5">
                        <button
                          className="btn-ghost btn-sm"
                          disabled={testingId === s.id}
                          onClick={() => testServer(s.id)}
                        >
                          {testingId === s.id ? "جارٍ الاختبار..." : "اختبار"}
                        </button>
                        {!s.is_main && (
                          <button className="btn-danger btn-sm" onClick={() => removeServer(s.id)}>
                            حذف
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
