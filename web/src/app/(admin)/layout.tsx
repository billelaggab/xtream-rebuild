"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { api, ApiError, setCsrfToken } from "@/lib/api";
import type { MeResponse } from "@/lib/types";

const nav = [
  { href: "/", label: "لوحة القيادة", icon: "▦", perm: "dashboard.read" },
  { href: "/streams", label: "القنوات والبث", icon: "▶", perm: "catalog.read" },
  { href: "/vod", label: "الأفلام (VOD)", icon: "▣", perm: "catalog.read" },
  { href: "/series", label: "المسلسلات", icon: "▥", perm: "catalog.read" },
  { href: "/epg", label: "دليل البرامج (EPG)", icon: "▩", perm: "epg.read" },
  { href: "/categories", label: "التصنيفات", icon: "▤", perm: "catalog.read" },
  { href: "/bouquets", label: "الباقات (Bouquets)", icon: "◈", perm: "catalog.read" },
  { href: "/packages", label: "الحزم", icon: "◫", perm: "catalog.read" },
  { href: "/subscribers", label: "المشتركون", icon: "☺", perm: "subscribers.read" },
  { href: "/resellers", label: "الريسلرون", icon: "♜", perm: "resellers.read" },
  { href: "/tickets", label: "تذاكر الدعم", icon: "✉", perm: "tickets.read" },
  { href: "/roles", label: "الأدوار والصلاحيات", icon: "⚿", perm: "roles.read" },
  { href: "/servers", label: "السيرفرات", icon: "⚙", perm: "servers.read" },
  { href: "/transcoding", label: "ملفات التحويل", icon: "⛭", perm: "settings.read" },
  { href: "/mag", label: "أجهزة MAG", icon: "▭", perm: "devices.read" },
  { href: "/enigma", label: "أجهزة Enigma2", icon: "◎", perm: "devices.read" },
  { href: "/security", label: "الأمان والحظر", icon: "⛨", perm: "security.read" },
  { href: "/health", label: "صحة النظام", icon: "♥", perm: "dashboard.read" },
  { href: "/sessions", label: "الجلسات النشطة", icon: "◎", perm: "dashboard.read" },
];

export default function AdminLayout({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const [username, setUsername] = useState<string>("");
  const [roleName, setRoleName] = useState<string>("");
  const [permissions, setPermissions] = useState<string[]>([]);
  const [ready, setReady] = useState(false);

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

  async function logout() {
    try {
      await api("/auth/logout", { method: "POST" });
    } catch {
      // ignore network errors on logout
    }
    setCsrfToken("");
    router.replace("/login");
  }

  if (!ready) {
    return (
      <div className="flex min-h-screen items-center justify-center text-slate-500">
        جارٍ تحميل لوحة التحكم...
      </div>
    );
  }

  return (
    <div className="flex min-h-screen">
      <aside className="fixed inset-y-0 right-0 flex w-64 flex-col bg-ink-900 text-slate-200">
        <div className="flex items-center gap-3 border-b border-white/10 px-5 py-5">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-brand-600 font-bold text-white">
            X
          </div>
          <div>
            <div className="font-bold text-white">Xtream Rebuild</div>
            <div className="text-[11px] text-slate-400">لوحة الإدارة</div>
          </div>
        </div>

        <nav className="flex-1 space-y-1 overflow-y-auto px-3 py-4">
          {nav
            .filter((item) => permissions.includes("*") || permissions.includes(item.perm))
            .map((item) => {
            const active = pathname === item.href;
            return (
              <Link
                key={item.href}
                href={item.href}
                className={`flex items-center gap-3 rounded-xl px-3 py-2.5 text-sm font-medium transition ${
                  active
                    ? "bg-brand-600 text-white shadow"
                    : "text-slate-300 hover:bg-white/5 hover:text-white"
                }`}
              >
                <span className="w-4 text-center text-xs opacity-80">{item.icon}</span>
                {item.label}
              </Link>
            );
          })}
        </nav>

        <div className="border-t border-white/10 p-4">
          <div className="mb-3 flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-full bg-white/10 text-sm font-bold">
              {username.slice(0, 1).toUpperCase()}
            </div>
            <div className="min-w-0">
              <div className="truncate text-sm font-semibold text-white">{username}</div>
              <div className="truncate text-[11px] text-slate-400">{roleName}</div>
            </div>
          </div>
          <button
            onClick={logout}
            className="w-full rounded-lg border border-white/10 px-3 py-2 text-xs font-semibold text-slate-300 transition hover:bg-white/5 hover:text-white"
          >
            تسجيل الخروج
          </button>
        </div>
      </aside>

      <main className="mr-64 min-h-screen flex-1 p-6 lg:p-8">{children}</main>
    </div>
  );
}
