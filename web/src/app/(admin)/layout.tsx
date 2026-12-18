"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { api, ApiError, setCsrfToken } from "@/lib/api";
import type { MeResponse } from "@/lib/types";

const nav = [
  { href: "/", label: "لوحة القيادة", icon: "▦" },
  { href: "/streams", label: "القنوات والبث", icon: "▶" },
  { href: "/vod", label: "الأفلام (VOD)", icon: "▣" },
  { href: "/series", label: "المسلسلات", icon: "▥" },
  { href: "/epg", label: "دليل البرامج (EPG)", icon: "▩" },
  { href: "/categories", label: "التصنيفات", icon: "▤" },
  { href: "/bouquets", label: "الباقات (Bouquets)", icon: "◈" },
  { href: "/packages", label: "الحزم", icon: "◫" },
  { href: "/subscribers", label: "المشتركون", icon: "☺" },
  { href: "/resellers", label: "الريسلرون", icon: "♜" },
  { href: "/tickets", label: "تذاكر الدعم", icon: "✉" },
  { href: "/roles", label: "الأدوار والصلاحيات", icon: "⚿" },
  { href: "/servers", label: "السيرفرات", icon: "⚙" },
  { href: "/sessions", label: "الجلسات النشطة", icon: "◎" },
];

export default function AdminLayout({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const [username, setUsername] = useState<string>("");
  const [roleName, setRoleName] = useState<string>("");
  const [ready, setReady] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api<MeResponse>("/auth/me")
      .then((res) => {
        if (cancelled) return;
        setCsrfToken(res.csrf_token);
        setUsername(res.user.username);
        setRoleName(res.user.role_name);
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
          {nav.map((item) => {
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
