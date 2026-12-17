"use client";

import { useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { ActiveSession } from "@/lib/types";

export default function SessionsPage() {
  const [sessions, setSessions] = useState<ActiveSession[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      try {
        const data = await api<ActiveSession[]>("/sessions");
        if (!cancelled) {
          setSessions(data);
          setError("");
        }
      } catch (err) {
        if (!cancelled) setError(err instanceof ApiError ? err.message : "تعذّر تحميل الجلسات");
      }
    };
    load();
    const timer = setInterval(load, 4000);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, []);

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الجلسات النشطة</h1>
        <p className="mt-1 text-sm text-slate-500">تحديث تلقائي كل 4 ثوانٍ — الجلسات الخاملة تُؤرشف تلقائياً</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}

      <div className="card overflow-hidden">
        <div className="overflow-x-auto">
          <table className="table-base">
            <thead>
              <tr>
                <th>المستخدم</th>
                <th>القناة</th>
                <th>IP</th>
                <th>الحاوية</th>
                <th>البداية</th>
                <th>آخر نشاط</th>
                <th>User-Agent</th>
              </tr>
            </thead>
            <tbody>
              {sessions.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-slate-400">
                    لا توجد جلسات نشطة الآن
                  </td>
                </tr>
              )}
              {sessions.map((s) => (
                <tr key={s.id}>
                  <td className="font-semibold text-slate-800" dir="ltr">
                    {s.username}
                  </td>
                  <td className="text-slate-600">{s.stream_name ?? "—"}</td>
                  <td className="text-slate-600" dir="ltr">
                    {s.client_ip}
                  </td>
                  <td>
                    <span className="badge-slate">{s.container}</span>
                  </td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {new Date(s.started_at).toLocaleString("ar")}
                  </td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {new Date(s.last_seen_at).toLocaleTimeString("ar")}
                  </td>
                  <td className="max-w-[260px] truncate text-xs text-slate-400" dir="ltr" title={s.user_agent}>
                    {s.user_agent || "—"}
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
