"use client";

import { useEffect, useRef, useState } from "react";
import { Check, ChevronDown, Moon, Sun, Type } from "lucide-react";
import {
  FONT_OPTIONS,
  applyFont,
  applyTheme,
  readStoredFont,
  readStoredTheme,
  type FontKey,
  type Theme,
} from "@/lib/ui-prefs";

export default function AppearanceControls({ className = "" }: { className?: string }) {
  const [theme, setTheme] = useState<Theme>("light");
  const [font, setFont] = useState<FontKey>("cairo");
  const [open, setOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setTheme(readStoredTheme());
    setFont(readStoredFont());
  }, []);

  useEffect(() => {
    if (!open) return;
    function onPointerDown(e: MouseEvent | TouchEvent) {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setOpen(false);
    }
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") setOpen(false);
    }
    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("touchstart", onPointerDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("touchstart", onPointerDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  function toggleTheme() {
    const next: Theme = theme === "dark" ? "light" : "dark";
    setTheme(next);
    applyTheme(next);
  }

  function chooseFont(key: FontKey) {
    setFont(key);
    applyFont(key);
    setOpen(false);
  }

  const currentFont = FONT_OPTIONS.find((f) => f.key === font) ?? FONT_OPTIONS[0];

  return (
    <div className={`flex items-center gap-1.5 ${className}`}>
      <button
        type="button"
        className="icon-btn w-9 px-0"
        onClick={toggleTheme}
        aria-label={theme === "dark" ? "التبديل إلى الوضع الفاتح" : "التبديل إلى الوضع الداكن"}
        title={theme === "dark" ? "الوضع الفاتح" : "الوضع الداكن"}
      >
        {theme === "dark" ? <Sun size={16} /> : <Moon size={16} />}
      </button>

      <div className="relative" ref={menuRef}>
        <button
          type="button"
          className="icon-btn"
          onClick={() => setOpen((v) => !v)}
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-label="اختيار خط الواجهة"
          title="اختيار خط الواجهة"
        >
          <Type size={15} />
          <span className="hidden font-semibold sm:inline" dir="ltr">
            {currentFont.label}
          </span>
          <ChevronDown size={13} className={`opacity-60 transition-transform ${open ? "rotate-180" : ""}`} />
        </button>

        {open && (
          <div
            className="menu-panel animate-pop-in absolute end-0 top-[calc(100%+8px)] z-50 w-64 rounded-2xl p-1.5"
            role="listbox"
            aria-label="خطوط الواجهة"
          >
            <p className="px-2.5 pb-1.5 pt-1 text-[10px] font-bold text-[var(--text-3)]">خط الواجهة</p>
            {FONT_OPTIONS.map((option) => {
              const active = option.key === font;
              return (
                <button
                  key={option.key}
                  type="button"
                  role="option"
                  aria-selected={active}
                  onClick={() => chooseFont(option.key)}
                  className={`flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-start transition ${
                    active ? "bg-brand-50 text-brand-700" : "text-[var(--text-2)] hover:bg-[var(--surface-2)]"
                  }`}
                >
                  <span
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--surface-2)] text-sm font-bold text-[var(--text-1)]"
                    style={{ fontFamily: option.stack }}
                  >
                    أب
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] font-semibold" style={{ fontFamily: option.stack }} dir="ltr">
                      {option.label}
                    </span>
                    <span className="block text-[10.5px] text-[var(--text-3)]">{option.hint}</span>
                  </span>
                  {active && <Check size={15} className="shrink-0 text-brand-500" />}
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
