"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import {
  AlertCircle,
  Clapperboard,
  Eye,
  EyeOff,
  Loader2,
  Lock,
  LogIn,
  RadioTower,
  Server,
  ShieldCheck,
  User,
  Users,
} from "lucide-react";
import AppearanceControls from "@/components/AppearanceControls";
import BrandMark from "@/components/BrandMark";
import { api, ApiError, setCsrfToken } from "@/lib/api";
import type { LoginResponse } from "@/lib/types";

const highlights = [
  { icon: RadioTower, text: "بث مباشر موزّع على عدة سيرفرات مع مراقبة لحظية" },
  { icon: Clapperboard, text: "أفلام ومسلسلات مع اختيار الملفات مباشرة من الخادم" },
  { icon: Users, text: "إدارة المشتركين والباقات والريسلرين وتذاكر الدعم" },
  { icon: ShieldCheck, text: "حماية متقدمة للحسابات والجلسات والبث" },
];

export default function LoginPage() {
  const router = useRouter();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  async function onSubmit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      const res = await api<LoginResponse>("/auth/login", {
        method: "POST",
        body: { username, password },
      });
      setCsrfToken(res.csrf_token);
      router.replace("/");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "فشل تسجيل الدخول");
    } finally {
      setLoading(false);
    }
  }

  return (
    <main className="theme-scope relative flex min-h-screen bg-[var(--app-bg)]">
      <div className="absolute end-5 top-5 z-20">
        <AppearanceControls />
      </div>

      {/* Brand panel */}
      <section className="hero-panel on-ink relative hidden w-[52%] overflow-hidden text-white lg:flex lg:flex-col lg:justify-between">
        <div className="hero-grid pointer-events-none absolute inset-0" aria-hidden="true" />

        {/* Signal motif */}
        <div className="pointer-events-none absolute -bottom-40 -left-32 h-[560px] w-[560px]" aria-hidden="true">
          <svg viewBox="0 0 560 560" className="h-full w-full">
            <defs>
              <linearGradient id="ringFade" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0" stopColor="#818cf8" stopOpacity="0.55" />
                <stop offset="1" stopColor="#22d3ee" stopOpacity="0.08" />
              </linearGradient>
            </defs>
            {[90, 155, 220, 285].map((r) => (
              <circle key={r} cx="280" cy="280" r={r} fill="none" stroke="url(#ringFade)" strokeWidth="1.2" />
            ))}
            <circle cx="280" cy="280" r="36" fill="rgba(91,108,255,0.16)" stroke="rgba(165,174,255,0.45)" strokeWidth="1" />
            <circle cx="280" cy="280" r="42" fill="none" stroke="rgba(129,139,252,0.35)" strokeWidth="1.5" className="signal-ping" style={{ transformOrigin: "280px 280px" }} />
            <circle cx="280" cy="280" r="9" fill="#a5b4fc" />
          </svg>
        </div>

        <div className="relative z-10 flex items-center gap-3 px-10 pt-10 xl:px-14">
          <BrandMark size="lg" />
          <div className="leading-tight">
            <div className="text-base font-bold tracking-tight" dir="ltr">
              Xtream Rebuild
            </div>
            <div className="mt-0.5 text-[11px] font-medium text-slate-400">غرفة عمليات البث</div>
          </div>
        </div>

        <div className="relative z-10 max-w-xl px-10 py-10 xl:px-14">
          <span className="inline-flex items-center gap-2 rounded-full border border-white/10 bg-white/[0.06] px-3 py-1.5 text-[11px] font-semibold text-brand-200 backdrop-blur">
            <span className="relative flex h-1.5 w-1.5">
              <span className="signal-ping absolute inline-flex h-full w-full rounded-full bg-cyan-300" />
              <span className="relative inline-flex h-1.5 w-1.5 rounded-full bg-cyan-300" />
            </span>
            لوحة إدارة منصّة IPTV
          </span>
          <h1 className="mt-5 text-[2.15rem] font-extrabold leading-[1.3] tracking-tight xl:text-[2.5rem]">
            أدر منصّة البث كاملةً
            <br />
            من غرفة عمليات واحدة
          </h1>
          <p className="mt-4 max-w-md text-[14.5px] leading-7 text-slate-300">
            القنوات، الأفلام، المسلسلات، المشتركون والسيرفرات — بواجهة موحّدة، مراقبة لحظية، وتحكّم دقيق في كل تفصيلة.
          </p>

          <ul className="mt-8 space-y-3.5">
            {highlights.map((item) => {
              const Icon = item.icon;
              return (
                <li key={item.text} className="flex items-center gap-3 text-[13.5px] text-slate-200">
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl border border-white/10 bg-white/[0.06] text-brand-200">
                    <Icon size={15} strokeWidth={1.9} />
                  </span>
                  {item.text}
                </li>
              );
            })}
          </ul>
        </div>

        <div className="relative z-10 flex items-center gap-4 border-t border-white/[0.07] px-10 py-5 text-[11px] text-slate-500 xl:px-14">
          <span>Xtream Rebuild</span>
          <span className="h-1 w-1 rounded-full bg-slate-600" />
          <span>إدارة آمنة ومتوافقة مع العملاء القدامى</span>
        </div>
      </section>

      {/* Form panel */}
      <section className="flex flex-1 items-center justify-center px-4 py-24 sm:px-8">
        <div className="w-full max-w-[420px]">
          <div className="mb-8 flex flex-col items-center text-center lg:hidden">
            <BrandMark size="lg" />
            <h1 className="mt-4 text-xl font-extrabold tracking-tight text-[var(--text-1)]" dir="ltr">
              Xtream Rebuild
            </h1>
            <p className="mt-1 text-xs text-[var(--text-3)]">غرفة عمليات البث</p>
          </div>

          <div className="card p-7 sm:p-8">
            <div className="mb-7">
              <h2 className="text-[1.45rem] font-extrabold tracking-tight text-[var(--text-1)]">مرحباً بعودتك</h2>
              <p className="mt-1.5 text-[13px] text-[var(--text-3)]">أدخل بيانات حسابك للمتابعة إلى لوحة الإدارة.</p>
            </div>

            <form onSubmit={onSubmit} className="space-y-5">
              <div>
                <label className="label" htmlFor="username">
                  اسم المستخدم
                </label>
                <div className="relative">
                  <User
                    size={16}
                    className="pointer-events-none absolute start-3.5 top-1/2 -translate-y-1/2 text-[var(--text-3)]"
                  />
                  <input
                    id="username"
                    className="input ps-10"
                    autoComplete="username"
                    placeholder="أدخل اسم المستخدم"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    autoFocus
                    required
                  />
                </div>
              </div>

              <div>
                <label className="label" htmlFor="password">
                  كلمة المرور
                </label>
                <div className="relative">
                  <Lock
                    size={16}
                    className="pointer-events-none absolute start-3.5 top-1/2 -translate-y-1/2 text-[var(--text-3)]"
                  />
                  <input
                    id="password"
                    type={showPassword ? "text" : "password"}
                    className="input ps-10 pe-11"
                    autoComplete="current-password"
                    placeholder="أدخل كلمة المرور"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    required
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((v) => !v)}
                    className="absolute end-1.5 top-1/2 inline-flex h-8 w-8 -translate-y-1/2 items-center justify-center rounded-lg text-[var(--text-3)] transition hover:bg-[var(--surface-2)] hover:text-[var(--text-1)]"
                    aria-label={showPassword ? "إخفاء كلمة المرور" : "إظهار كلمة المرور"}
                    tabIndex={-1}
                  >
                    {showPassword ? <EyeOff size={16} /> : <Eye size={16} />}
                  </button>
                </div>
              </div>

              {error && (
                <div
                  role="alert"
                  className="flex items-start gap-2.5 rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-[13px] font-medium text-red-700"
                >
                  <AlertCircle size={16} className="mt-0.5 shrink-0" />
                  <span>{error}</span>
                </div>
              )}

              <button type="submit" className="btn-primary h-11 w-full" disabled={loading}>
                {loading ? (
                  <>
                    <Loader2 size={16} className="animate-spin" />
                    جارٍ الدخول...
                  </>
                ) : (
                  <>
                    <LogIn size={16} />
                    تسجيل الدخول
                  </>
                )}
              </button>
            </form>

            <div className="mt-6 flex items-center justify-center gap-1.5 border-t border-[var(--border-1)] pt-4 text-[11px] text-[var(--text-3)]">
              <ShieldCheck size={13} className="text-emerald-500" />
              جلسة آمنة — لا تشارك بيانات الدخول مع أحد.
            </div>
          </div>

          <p className="mt-5 flex items-center justify-center gap-1.5 text-[11px] text-[var(--text-3)]">
            <Server size={12} />
            لوحة تحكم Xtream Rebuild
          </p>
        </div>
      </section>
    </main>
  );
}
