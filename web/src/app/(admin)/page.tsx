"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { api, ApiError } from "@/lib/api";
import type { DashboardStats, Server, ActiveSession } from "@/lib/types";

function PageHeader({ title, subtitle }: { title: string; subtitle?: string }) {
  return (
    <div className="mb-6">
      <h1 className="text-2xl font-bold text-slate-900">{title}</h1>
      {subtitle && <p className="mt-1 text-sm text-slate-500">{subtitle}</p>}
    </div>
  );
}

function StatCard({ label, value, hint, accent }: { label: string; value: number; hint: string; accent: string }) {
  return (
    <div className="card p-5">
      <div className="flex items-start justify-between">
        <div>
          <div className="text-xs font-semibold text-slate-500">{label}</div>
          <div className="mt-2 text-3xl font-extrabold text-slate-900">{value}</div>
          <div className="mt-1 text-xs text-slate-400">{hint}</div>
        </div>
        <div className={`flex h-10 w-10 items-center justify-center rounded-xl text-lg ${accent}`}>●</div>
      </div>
    </div>
  );
}

export default function DashboardPage() {
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [servers, setServers] = useState<Server[]>([]);
  const [sessions, setSessions] = useState<ActiveSession[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      try {
        const [s, srv, ses] = await Promise.all([
          api<DashboardStats>("/dashboard"),
          api<Server[]>("/servers"),
          api<ActiveSession[]>("/sessions"),
        ]);
        if (cancelled) return;
        setStats(s);
        setServers(srv);
        setSessions(ses);
        setError("");
      } catch (err) {
        if (cancelled) return;
        setError(err instanceof ApiError ? err.message : "تعذّر تحميل البيانات");
      }
    };
    load();
    const timer = setInterval(load, 5000);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, []);

  return (
    <div>
      <PageHeader title="لوحة القيادة" subtitle="نظرة عامة مباشرة على حالة المنصة" />

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard label="القنوات" value={stats?.streams ?? 0} hint="كل القنوات المسجلة" accent="bg-blue-50 text-blue-600" />
        <StatCard label="المشتركون" value={stats?.subscribers ?? 0} hint="إجمالي الحسابات" accent="bg-emerald-50 text-emerald-600" />
        <StatCard label="السيرفرات المتصلة" value={stats?.servers_online ?? 0} hint="نبضة خلال 15 ثانية" accent="bg-amber-50 text-amber-600" />
        <StatCard label="الجلسات النشطة" value={stats?.active_sessions ?? 0} hint="مشاهدات جارية الآن" accent="bg-violet-50 text-violet-600" />
      </div>

      <div className="mt-6 grid gap-6 xl:grid-cols-2">
        <section className="card overflow-hidden">
          <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
            <h2 className="font-bold text-slate-800">السيرفرات</h2>
            <Link href="/servers" className="text-xs font-semibold text-brand-600 hover:underline">
              إدارة السيرفرات
            </Link>
          </div>
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>الاسم</th>
                  <th>العنوان</th>
                  <th>الحالة</th>
                  <th>آخر نبضة</th>
                </tr>
              </thead>
              <tbody>
                {servers.length === 0 && (
                  <tr>
                    <td colSpan={4} className="py-8 text-center text-slate-400">
                      لا توجد سيرفرات
                    </td>
                  </tr>
                )}
                {servers.map((s) => (
                  <tr key={s.id}>
                    <td className="font-semibold text-slate-800">
                      {s.name} {s.is_main && <span className="badge-slate mr-1">رئيسي</span>}
                    </td>
                    <td className="text-slate-600" dir="ltr">
                      {s.host}:{s.http_port}
                    </td>
                    <td>
                      <span className={s.status === "online" ? "badge-green" : "badge-red"}>
                        {s.status === "online" ? "متصل" : "غير متصل"}
                      </span>
                    </td>
                    <td className="text-xs text-slate-500" dir="ltr">
                      {s.last_heartbeat_at ? new Date(s.last_heartbeat_at).toLocaleString("ar") : "—"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>

        <section className="card overflow-hidden">
          <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
            <h2 className="font-bold text-slate-800">آخر الجلسات النشطة</h2>
            <Link href="/sessions" className="text-xs font-semibold text-brand-600 hover:underline">
              عرض الكل
            </Link>
          </div>
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>المستخدم</th>
                  <th>القناة</th>
                  <th>IP</th>
                  <th>آخر نشاط</th>
                </tr>
              </thead>
              <tbody>
                {sessions.length === 0 && (
                  <tr>
                    <td colSpan={4} className="py-8 text-center text-slate-400">
                      لا توجد جلسات نشطة حالياً
                    </td>
                  </tr>
                )}
                {sessions.slice(0, 6).map((ses) => (
                  <tr key={ses.id}>
                    <td className="font-semibold text-slate-800">{ses.username}</td>
                    <td className="text-slate-600">{ses.stream_name ?? "—"}</td>
                    <td className="text-slate-600" dir="ltr">
                      {ses.client_ip}
                    </td>
                    <td className="text-xs text-slate-500" dir="ltr">
                      {new Date(ses.last_seen_at).toLocaleTimeString("ar")}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      </div>
    </div>
  );
}
