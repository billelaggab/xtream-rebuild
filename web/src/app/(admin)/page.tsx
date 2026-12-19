"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  Clapperboard,
  HeartPulse,
  Plus,
  RadioTower,
  RefreshCw,
  Server as ServerIcon,
  Users,
  type LucideIcon,
} from "lucide-react";
import { api, ApiError } from "@/lib/api";
import type { DashboardStats, Server, ActiveSession } from "@/lib/types";

function StatCard({
  label,
  value,
  hint,
  icon: Icon,
  tone,
  loading,
}: {
  label: string;
  value?: number;
  hint: string;
  icon: LucideIcon;
  tone: string;
  loading: boolean;
}) {
  return (
    <div className="card group relative overflow-hidden p-5 transition duration-200 hover:-translate-y-0.5 hover:shadow-[0_22px_44px_-26px_rgba(15,23,42,0.4)]">
      <div className="flex items-center justify-between gap-3">
        <span className="text-xs font-semibold text-slate-500">{label}</span>
        <span className={`stat-tile ${tone}`}>
          <Icon size={19} strokeWidth={2} />
        </span>
      </div>
      <div className="mt-4">
        {loading ? (
          <div className="skeleton h-9 w-20" />
        ) : (
          <div className="text-[2rem] font-extrabold leading-none tracking-tight text-slate-900 [font-variant-numeric:tabular-nums]">
            {value ?? 0}
          </div>
        )}
        <div className="mt-2 text-[11.5px] text-slate-400">{hint}</div>
      </div>
    </div>
  );
}

function SkeletonRows({ rows = 4 }: { rows?: number }) {
  return (
    <>
      {Array.from({ length: rows }).map((_, i) => (
        <tr key={i}>
          <td colSpan={4} className="py-3.5">
            <div className="skeleton h-4 w-full max-w-md" />
          </td>
        </tr>
      ))}
    </>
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

  const loading = stats === null && !error;

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-[1.6rem] font-extrabold leading-tight tracking-tight text-slate-900">لوحة القيادة</h1>
          <p className="mt-1 text-sm text-slate-500">نظرة عامة مباشرة على حالة المنصّة</p>
        </div>
        <span className="inline-flex items-center gap-2 rounded-full border border-slate-200 bg-white px-3 py-1.5 text-[11px] font-semibold text-slate-500">
          <RefreshCw size={12} className="text-brand-500" />
          تحديث تلقائي كل 5 ثوانٍ
        </span>
      </div>

      {error && (
        <div className="flex items-start gap-2.5 rounded-2xl border border-red-200 bg-red-50 px-4 py-3 text-sm font-medium text-red-700">
          <AlertTriangle size={17} className="mt-0.5 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {/* Command panel */}
      <section className="hero-panel on-ink relative overflow-hidden rounded-[1.25rem] border border-white/[0.06] p-6 text-white shadow-[0_28px_60px_-34px_rgba(7,12,24,0.8)] sm:p-7">
        <div className="hero-grid pointer-events-none absolute inset-0" aria-hidden="true" />
        <div
          className="pointer-events-none absolute -bottom-28 -left-20 h-[360px] w-[360px] opacity-80"
          aria-hidden="true"
        >
          <svg viewBox="0 0 360 360" className="h-full w-full">
            <defs>
              <linearGradient id="dashRing" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0" stopColor="#a5b4fc" stopOpacity="0.5" />
                <stop offset="1" stopColor="#22d3ee" stopOpacity="0.06" />
              </linearGradient>
            </defs>
            {[64, 110, 156, 202].map((r) => (
              <circle key={r} cx="180" cy="180" r={r} fill="none" stroke="url(#dashRing)" strokeWidth="1.2" />
            ))}
            <circle cx="180" cy="180" r="28" fill="rgba(91,108,255,0.2)" stroke="rgba(165,174,255,0.4)" strokeWidth="1" />
            <circle
              cx="180"
              cy="180"
              r="34"
              fill="none"
              stroke="rgba(129,139,252,0.4)"
              strokeWidth="1.5"
              className="signal-ping"
              style={{ transformOrigin: "180px 180px" }}
            />
            <circle cx="180" cy="180" r="7" fill="#a5b4fc" />
          </svg>
        </div>

        <div className="relative z-10 max-w-2xl">
          <span className="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/[0.06] px-3 py-1.5 text-[11px] font-semibold text-brand-200">
            <RadioTower size={13} />
            غرفة عمليات البث
          </span>
          <h2 className="mt-4 text-xl font-extrabold leading-snug tracking-tight sm:text-[1.65rem]">
            كل ما يحدث على المنصّة، في شاشة واحدة
          </h2>
          <p className="mt-2 max-w-lg text-[13.5px] leading-7 text-slate-300">
            راقب السيرفرات والجلسات النشطة، وأدر القنوات والأفلام والمشتركين من مركز تحكّم واحد.
          </p>
          <div className="mt-5 flex flex-wrap items-center gap-2.5">
            <Link
              href="/streams"
              className="inline-flex items-center gap-2 rounded-xl bg-white px-4 py-2.5 text-[13px] font-bold text-ink-900 shadow-[0_10px_24px_-12px_rgba(255,255,255,0.55)] transition hover:bg-slate-100 active:scale-[0.98]"
            >
              <Plus size={15} />
              إدارة القنوات
              <ArrowLeft size={14} className="opacity-60" />
            </Link>
            <Link
              href="/subscribers"
              className="inline-flex items-center gap-2 rounded-xl border border-white/15 bg-white/[0.06] px-4 py-2.5 text-[13px] font-semibold text-white transition hover:border-white/25 hover:bg-white/10 active:scale-[0.98]"
            >
              <Users size={15} />
              إضافة مشترك
            </Link>
            <Link
              href="/vod"
              className="inline-flex items-center gap-2 rounded-xl border border-white/15 bg-white/[0.06] px-4 py-2.5 text-[13px] font-semibold text-white transition hover:border-white/25 hover:bg-white/10 active:scale-[0.98]"
            >
              <Clapperboard size={15} />
              مكتبة الأفلام
            </Link>
            <Link
              href="/health"
              className="inline-flex items-center gap-2 rounded-xl px-3 py-2.5 text-[13px] font-semibold text-slate-300 transition hover:text-white"
            >
              <HeartPulse size={15} />
              صحة النظام
            </Link>
          </div>
        </div>
      </section>

      {/* KPIs */}
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          label="القنوات"
          value={stats?.streams}
          hint="كل القنوات المسجّلة"
          icon={RadioTower}
          tone="bg-brand-50 text-brand-600"
          loading={loading}
        />
        <StatCard
          label="المشتركون"
          value={stats?.subscribers}
          hint="إجمالي الحسابات"
          icon={Users}
          tone="bg-emerald-50 text-emerald-600"
          loading={loading}
        />
        <StatCard
          label="السيرفرات المتصلة"
          value={stats?.servers_online}
          hint="نبضة خلال 15 ثانية"
          icon={ServerIcon}
          tone="bg-amber-50 text-amber-600"
          loading={loading}
        />
        <StatCard
          label="الجلسات النشطة"
          value={stats?.active_sessions}
          hint="مشاهدات جارية الآن"
          icon={Activity}
          tone="bg-violet-50 text-violet-600"
          loading={loading}
        />
      </div>

      {/* Panels */}
      <div className="grid gap-5 xl:grid-cols-2">
        <section className="card overflow-hidden">
          <div className="flex items-center justify-between gap-3 border-b border-slate-100 px-5 py-4">
            <div className="flex items-center gap-3">
              <span className="flex h-9 w-9 items-center justify-center rounded-xl bg-amber-50 text-amber-600">
                <ServerIcon size={17} />
              </span>
              <div>
                <h2 className="text-sm font-bold text-slate-800">السيرفرات</h2>
                <p className="text-[11px] text-slate-400">{servers.length} سيرفر مسجّل</p>
              </div>
            </div>
            <Link
              href="/servers"
              className="inline-flex items-center gap-1 text-xs font-semibold text-brand-600 transition hover:gap-1.5"
            >
              إدارة السيرفرات
              <ArrowLeft size={13} />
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
                {loading && <SkeletonRows rows={3} />}
                {!loading && servers.length === 0 && (
                  <tr>
                    <td colSpan={4} className="py-12 text-center">
                      <div className="mx-auto mb-2 flex h-10 w-10 items-center justify-center rounded-xl bg-slate-100 text-slate-400">
                        <ServerIcon size={18} />
                      </div>
                      <p className="text-sm text-slate-400">لا توجد سيرفرات</p>
                    </td>
                  </tr>
                )}
                {servers.map((s) => (
                  <tr key={s.id}>
                    <td className="font-semibold text-slate-800">
                      <span className="inline-flex items-center gap-2">
                        {s.name}
                        {s.is_main && <span className="badge-slate">رئيسي</span>}
                      </span>
                    </td>
                    <td className="font-mono text-xs text-slate-600" dir="ltr">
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
          <div className="flex items-center justify-between gap-3 border-b border-slate-100 px-5 py-4">
            <div className="flex items-center gap-3">
              <span className="flex h-9 w-9 items-center justify-center rounded-xl bg-violet-50 text-violet-600">
                <Activity size={17} />
              </span>
              <div>
                <h2 className="text-sm font-bold text-slate-800">آخر الجلسات النشطة</h2>
                <p className="text-[11px] text-slate-400">{sessions.length} جلسة نشطة الآن</p>
              </div>
            </div>
            <Link
              href="/sessions"
              className="inline-flex items-center gap-1 text-xs font-semibold text-brand-600 transition hover:gap-1.5"
            >
              عرض الكل
              <ArrowLeft size={13} />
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
                {loading && <SkeletonRows rows={3} />}
                {!loading && sessions.length === 0 && (
                  <tr>
                    <td colSpan={4} className="py-12 text-center">
                      <div className="mx-auto mb-2 flex h-10 w-10 items-center justify-center rounded-xl bg-slate-100 text-slate-400">
                        <Activity size={18} />
                      </div>
                      <p className="text-sm text-slate-400">لا توجد جلسات نشطة حالياً</p>
                    </td>
                  </tr>
                )}
                {sessions.slice(0, 6).map((ses) => (
                  <tr key={ses.id}>
                    <td className="font-semibold text-slate-800">{ses.username}</td>
                    <td className="text-slate-600">{ses.stream_name ?? "—"}</td>
                    <td className="font-mono text-xs text-slate-600" dir="ltr">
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
