"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  Activity,
  CalendarClock,
  ChevronLeft,
  Clapperboard,
  Handshake,
  HeartPulse,
  KeyRound,
  Layers,
  LayoutDashboard,
  LifeBuoy,
  Loader2,
  LogOut,
  Menu,
  MonitorPlay,
  MonitorSmartphone,
  Package,
  Radio,
  RadioTower,
  Server,
  ShieldAlert,
  SlidersHorizontal,
  Tags,
  Tv,
  Users,
  X,
  type LucideIcon,
} from "lucide-react";
import AppearanceControls from "@/components/AppearanceControls";
import BrandMark from "@/components/BrandMark";
import { api, ApiError, setCsrfToken } from "@/lib/api";
import type { MeResponse } from "@/lib/types";

type NavItem = {
  href: string;
  label: string;
  icon: LucideIcon;
  perm: string;
};

type NavGroup = {
  title: string;
  items: NavItem[];
};

const navGroups: NavGroup[] = [
  {
    title: "نظرة عامة",
    items: [{ href: "/", label: "لوحة القيادة", icon: LayoutDashboard, perm: "dashboard.read" }],
  },
  {
    title: "الكتالوج والبث",
    items: [
      { href: "/streams", label: "القنوات والبث", icon: RadioTower, perm: "catalog.read" },
      { href: "/vod", label: "الأفلام (VOD)", icon: Clapperboard, perm: "catalog.read" },
      { href: "/series", label: "المسلسلات", icon: MonitorPlay, perm: "catalog.read" },
      { href: "/radio", label: "الإذاعات", icon: Radio, perm: "radio.read" },
      { href: "/epg", label: "دليل البرامج (EPG)", icon: CalendarClock, perm: "epg.read" },
      { href: "/categories", label: "التصنيفات", icon: Tags, perm: "catalog.read" },
      { href: "/bouquets", label: "الباقات (Bouquets)", icon: Layers, perm: "catalog.read" },
    ],
  },
  {
    title: "الاشتراكات",
    items: [
      { href: "/packages", label: "الحزم", icon: Package, perm: "catalog.read" },
      { href: "/subscribers", label: "المشتركون", icon: Users, perm: "subscribers.read" },
      { href: "/resellers", label: "الريسلرون", icon: Handshake, perm: "resellers.read" },
      { href: "/tickets", label: "تذاكر الدعم", icon: LifeBuoy, perm: "tickets.read" },
    ],
  },
  {
    title: "الإدارة",
    items: [
      { href: "/roles", label: "الأدوار والصلاحيات", icon: KeyRound, perm: "roles.read" },
      { href: "/servers", label: "السيرفرات", icon: Server, perm: "servers.read" },
      { href: "/transcoding", label: "ملفات التحويل", icon: SlidersHorizontal, perm: "settings.read" },
      { href: "/mag", label: "أجهزة MAG", icon: Tv, perm: "devices.read" },
      { href: "/enigma", label: "أجهزة Enigma2", icon: MonitorSmartphone, perm: "devices.read" },
    ],
  },
  {
    title: "الحماية والنظام",
    items: [
      { href: "/security", label: "الأمان والحظر", icon: ShieldAlert, perm: "security.read" },
      { href: "/health", label: "صحة النظام", icon: HeartPulse, perm: "dashboard.read" },
      { href: "/sessions", label: "الجلسات النشطة", icon: Activity, perm: "dashboard.read" },
    ],
  },
];

export default function AdminLayout({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const [username, setUsername] = useState<string>("");
  const [roleName, setRoleName] = useState<string>("");
  const [permissions, setPermissions] = useState<string[]>([]);
  const [ready, setReady] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api<MeResponse>("/auth/me")
      .then((res) => {
        if (cancelled) return;
        setCsrfToken(res.csrf_token);
        setUsername(res.user.username);
        setRoleName(res.user.role_name);
        setPermissions(res.user.permissions ?? []);
        setReady(true);
      })
      .catch((err) => {
        if (cancelled) return;
        if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
          router.replace("/login");
        } else {
          setReady(true);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [router]);

  useEffect(() => {
    setMobileOpen(false);
  }, [pathname]);

  useEffect(() => {
    if (!mobileOpen) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") setMobileOpen(false);
    }
    document.addEventListener("keydown", onKey);
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = previous;
    };
  }, [mobileOpen]);

  const logout = useCallback(async () => {
    try {
      await api("/auth/logout", { method: "POST" });
    } catch {
      // ignore network errors on logout
    }
    setCsrfToken("");
    router.replace("/login");
  }, [router]);

  const visibleGroups = useMemo(
    () =>
      navGroups
        .map((group) => ({
          ...group,
          items: group.items.filter((item) => permissions.includes("*") || permissions.includes(item.perm)),
        }))
        .filter((group) => group.items.length > 0),
    [permissions],
  );

  const currentItem = useMemo(() => {
    const all = navGroups.flatMap((g) => g.items);
    return (
      all.find((item) => item.href === "/" && pathname === "/") ??
      all.filter((item) => item.href !== "/").find((item) => pathname === item.href || pathname.startsWith(`${item.href}/`)) ??
      null
    );
  }, [pathname]);

  if (!ready) {
    return (
      <div className="flex min-h-screen flex-col items-center justify-center gap-4 bg-[var(--app-bg)] text-[var(--text-2)]">
        <BrandMark size="lg" />
        <div className="flex items-center gap-2 text-sm font-medium">
          <Loader2 size={16} className="animate-spin text-brand-500" />
          جارٍ تجهيز لوحة التحكم...
        </div>
      </div>
    );
  }

  return (
    <div className="workspace-bg min-h-screen">
      {/* Mobile overlay */}
      <div
        className={`fixed inset-0 z-40 bg-[#03060d]/65 backdrop-blur-sm transition-opacity duration-300 lg:hidden ${
          mobileOpen ? "opacity-100" : "pointer-events-none opacity-0"
        }`}
        onClick={() => setMobileOpen(false)}
        aria-hidden="true"
      />

      {/* Console rail (sidebar) */}
      <aside
        id="admin-sidebar"
        className={`rail fixed inset-y-0 right-0 z-50 flex w-[276px] flex-col overflow-hidden border-l border-white/[0.06] text-slate-200 transition-transform duration-300 ease-out will-change-transform lg:translate-x-0 ${
          mobileOpen ? "translate-x-0" : "translate-x-full"
        }`}
      >
        <div className="rail-grid pointer-events-none absolute inset-0" aria-hidden="true" />

        <div className="relative flex h-16 shrink-0 items-center justify-between gap-3 border-b border-white/[0.07] px-5">
          <Link href="/" className="flex items-center gap-3" onClick={() => setMobileOpen(false)}>
            <BrandMark size="md" />
            <span className="flex flex-col leading-none">
              <span className="text-[15px] font-bold tracking-tight text-white" dir="ltr">
                Xtream Rebuild
              </span>
              <span className="mt-1 text-[10.5px] font-medium text-slate-400">غرفة عمليات البث</span>
            </span>
          </Link>
          <button
            type="button"
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 transition hover:bg-white/[0.07] hover:text-white lg:hidden"
            onClick={() => setMobileOpen(false)}
            aria-label="إغلاق القائمة"
          >
            <X size={17} />
          </button>
        </div>

        <nav className="relative flex-1 space-y-5 overflow-y-auto px-3 py-4" aria-label="التنقل الرئيسي">
          {visibleGroups.map((group) => (
            <div key={group.title}>
              <p className="mb-1.5 px-3 text-[10px] font-bold tracking-wide text-slate-500">{group.title}</p>
              <ul className="space-y-0.5">
                {group.items.map((item) => {
                  const active = currentItem?.href === item.href;
                  const Icon = item.icon;
                  return (
                    <li key={item.href}>
                      <Link
                        href={item.href}
                        onClick={() => setMobileOpen(false)}
                        aria-current={active ? "page" : undefined}
                        className={`group relative flex items-center gap-3 rounded-xl px-3 py-2.5 text-[13.5px] font-medium transition-all duration-150 ${
                          active
                            ? "bg-gradient-to-l from-brand-600 to-brand-500 text-white shadow-[0_10px_22px_-10px_rgba(70,86,245,0.85)]"
                            : "text-slate-400 hover:bg-white/[0.06] hover:text-slate-100"
                        }`}
                      >
                        {active && (
                          <span className="absolute -right-3 top-1/2 h-5 w-1 -translate-y-1/2 rounded-l-full bg-brand-300" />
                        )}
                        <Icon
                          size={17}
                          strokeWidth={active ? 2.2 : 1.8}
                          className={active ? "text-white" : "text-slate-500 transition-colors group-hover:text-slate-200"}
                        />
                        <span className="truncate">{item.label}</span>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
        </nav>

        <div className="relative shrink-0 border-t border-white/[0.07] p-3">
          <div className="flex items-center gap-2.5 rounded-xl border border-white/[0.06] bg-white/[0.035] p-2">
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-cyan-400 to-brand-500 text-[13px] font-extrabold text-white shadow-[0_6px_14px_-6px_rgba(34,211,238,0.6)]">
              {(username.slice(0, 1) || "A").toUpperCase()}
            </span>
            <div className="min-w-0 flex-1">
              <div className="truncate text-[13px] font-semibold text-white">{username || "—"}</div>
              <div className="truncate text-[10.5px] text-slate-400">{roleName || "مستخدم"}</div>
            </div>
            <button
              type="button"
              onClick={logout}
              className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-red-500/15 hover:text-red-300"
              aria-label="تسجيل الخروج"
              title="تسجيل الخروج"
            >
              <LogOut size={15} />
            </button>
          </div>
        </div>
      </aside>

      {/* Main column */}
      <div className="flex min-h-screen flex-col lg:mr-[276px]">
        <header className="topbar theme-scope sticky top-0 z-30 flex h-16 shrink-0 items-center gap-3 px-4 sm:px-6 lg:px-8">
          <button
            type="button"
            className="icon-btn w-9 px-0 lg:hidden"
            onClick={() => setMobileOpen(true)}
            aria-label="فتح القائمة"
            aria-controls="admin-sidebar"
            aria-expanded={mobileOpen}
          >
            <Menu size={17} />
          </button>

          <div className="flex min-w-0 flex-1 items-center gap-2">
            <span className="hidden text-xs font-medium text-slate-400 sm:inline">لوحة الإدارة</span>
            <ChevronLeft size={13} className="hidden shrink-0 text-slate-300 sm:inline" />
            <span className="truncate text-sm font-bold text-slate-800">{currentItem?.label ?? "لوحة التحكم"}</span>
          </div>

          <div className="flex items-center gap-2">
            <AppearanceControls />
            <span className="mx-1 hidden h-6 w-px bg-[var(--border-1)] sm:block" />
            <div className="hidden items-center gap-2 sm:flex">
              <span className="flex h-8 w-8 items-center justify-center rounded-full bg-gradient-to-br from-brand-500 to-cyan-400 text-[11px] font-extrabold text-white">
                {(username.slice(0, 1) || "A").toUpperCase()}
              </span>
              <span className="hidden text-xs font-semibold text-slate-700 md:inline">{username}</span>
            </div>
          </div>
        </header>

        <main className="theme-scope flex-1">
          <div className="mx-auto w-full max-w-[1600px] px-4 py-6 sm:px-6 lg:px-8 lg:py-8">{children}</div>
        </main>
      </div>
    </div>
  );
}
