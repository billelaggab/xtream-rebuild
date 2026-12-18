"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { HealthResponse } from "@/lib/types";

function formatUptime(seconds: number) {
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  return [d ? `${d} ي` : "", h ? `${h} س` : "", `${m} د`].filter(Boolean).join(" ");
}

function statusBadge(status: string) {
  if (status === "running") return <span className="badge-green">يعمل</span>;
  if (status === "starting") return <span className="badge-amber">بدء</span>;
  if (status === "error") return <span className="badge-red">خطأ</span>;
  return <span className="badge-slate">متوقف</span>;
}

export default function HealthPage() {
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      setHealth(await api<HealthResponse>("/health"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل صحة النظام");
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, [load]);

  const counts = health?.instance_counts ?? {};

  return (
    <div>
      <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-slate-900">صحة النظام والمراقبة</h1>
          <p className="mt-1 text-sm text-slate-500">
            {health ? `الإصدار ${health.version} · مدة التشغيل ${formatUptime(health.uptime_seconds)}` : "جارٍ التحميل..."}
          </p>
        </div>
        <button onClick={load} className="btn-ghost btn-sm">
          تحديث
        </button>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">السيرفرات المتصلة</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">
            {health?.servers_online ?? 0} / {health?.servers_total ?? 0}
          </div>
          <div className="mt-1 text-xs text-slate-400">نبضة خلال 15 ثانية</div>
        </div>
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">القنوات الحية</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{health?.streams.live ?? 0}</div>
          <div className="mt-1 text-xs text-slate-400">مفعّلة: {health?.streams.live_enabled ?? 0}</div>
        </div>
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">عمليات FFmpeg</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">
            {counts.running ?? 0} <span className="text-base font-semibold text-slate-400">/ {counts.error ?? 0} خطأ</span>
          </div>
          <div className="mt-1 text-xs text-slate-400">startup/starting: {counts.starting ?? 0}</div>
        </div>
        <div className="card p-5">
          <div className="text-xs font-semibold text-slate-500">الجلسات النشطة</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{health?.active_sessions ?? 0}</div>
          <div className="mt-1 text-xs text-slate-400">آخر 30 ثانية</div>
        </div>
      </div>

      <div className="card mt-6 overflow-hidden">
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">السيرفرات والقياس عن بُعد</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>الاسم</th>
                <th>الحالة</th>
                <th>CPU %</th>
                <th>Load</th>
                <th>Mem %</th>
                <th>Net Mbps</th>
                <th>بث / عملاء</th>
                <th>الحد الأقصى</th>
                <th>الإصدار</th>
              </tr>
            </thead>
            <tbody>
              {(health?.servers ?? []).length === 0 && (
                <tr>
                  <td colSpan={9} className="py-8 text-center text-slate-400">
                    لا توجد سيرفرات
                  </td>
                </tr>
              )}
              {(health?.servers ?? []).map((s) => (
                <tr key={s.id}>
                  <td className="font-semibold text-slate-800">
                    {s.name} {s.is_main && <span className="badge-slate mr-1">رئيسي</span>}
                  </td>
                  <td>{s.status === "online" ? <span className="badge-green">متصل</span> : <span className="badge-red">غير متصل</span>}</td>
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
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {s.max_streams > 0 ? s.max_streams : "∞"}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {s.agent_version || "—"}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="card mt-6 overflow-hidden">
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">عمليات البث ({health?.instances.length ?? 0})</h2>
        </div>
        <div className="max-h-[480px] overflow-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>القناة</th>
                <th>السيرفر</th>
                <th>الحالة</th>
                <th>PID</th>
                <th>Bitrate (kbps)</th>
                <th>إعادات التشغيل</th>
                <th>آخر نبضة</th>
                <th>آخر خطأ</th>
              </tr>
            </thead>
            <tbody>
              {(health?.instances ?? []).length === 0 && (
                <tr>
                  <td colSpan={8} className="py-8 text-center text-slate-400">
                    لا توجد عمليات بث مسجّلة
                  </td>
                </tr>
              )}
              {(health?.instances ?? []).map((inst) => (
                <tr key={inst.id}>
                  <td className="font-semibold text-slate-800">
                    {inst.stream_name || `#${inst.stream_id}`}
                  </td>
                  <td className="text-slate-600">{inst.server_name || `#${inst.server_id}`}</td>
                  <td>{statusBadge(inst.status)}</td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {inst.pid ?? "—"}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-600">
                    {inst.bitrate_kbps || "—"}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-600">
                    {inst.restart_count}
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {inst.last_heartbeat_at ? new Date(inst.last_heartbeat_at).toLocaleString("ar") : "—"}
                  </td>
                  <td className="max-w-[220px] truncate text-xs text-red-500" title={inst.last_error ?? ""}>
                    {inst.last_error || "—"}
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
