export type Theme = "light" | "dark";
export type FontKey = "cairo" | "tajawal" | "plex";

export const THEME_KEY = "xr-theme";
export const FONT_KEY = "xr-font";

export type FontOption = {
  key: FontKey;
  label: string;
  hint: string;
  stack: string;
};

export const FONT_OPTIONS: FontOption[] = [
  {
    key: "cairo",
    label: "Cairo",
    hint: "المتغير الافتراضي",
    stack: '"Cairo Variable", "Cairo", sans-serif',
  },
  {
    key: "tajawal",
    label: "Tajawal",
    hint: "هندسي حاد",
    stack: '"Tajawal", sans-serif',
  },
  {
    key: "plex",
    label: "IBM Plex Sans Arabic",
    hint: "تقني للمراقبة",
    stack: '"IBM Plex Sans Arabic", sans-serif',
  },
];

export function readStoredTheme(): Theme {
  if (typeof window === "undefined") return "light";
  try {
    const stored = window.localStorage.getItem(THEME_KEY);
    if (stored === "dark" || stored === "light") return stored;
  } catch {
    // storage may be unavailable (private mode)
  }
  return window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export function applyTheme(theme: Theme) {
  if (typeof window === "undefined") return;
  document.documentElement.classList.toggle("dark", theme === "dark");
  try {
    window.localStorage.setItem(THEME_KEY, theme);
  } catch {
    // ignore storage errors
  }
}

export function readStoredFont(): FontKey {
  if (typeof window === "undefined") return "cairo";
  try {
    const stored = window.localStorage.getItem(FONT_KEY);
    if (stored === "cairo" || stored === "tajawal" || stored === "plex") return stored;
  } catch {
    // ignore storage errors
  }
  return "cairo";
}

export function applyFont(font: FontKey) {
  if (typeof window === "undefined") return;
  document.documentElement.setAttribute("data-font", font);
  try {
    window.localStorage.setItem(FONT_KEY, font);
  } catch {
    // ignore storage errors
  }
}
