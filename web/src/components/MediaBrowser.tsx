"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Check,
  ChevronLeft,
  FileVideo,
  Folder,
  FolderOpen,
  HardDrive,
  Inbox,
  Lock,
  RefreshCw,
  Search,
  X,
} from "lucide-react";
import { api, ApiError } from "@/lib/api";
import type { MediaEntry, MediaListing, MediaRoot } from "@/lib/types";

type MediaBrowserProps = {
  open: boolean;
  title?: string;
  onClose: () => void;
  onSelect: (entry: MediaEntry, root: MediaRoot) => void;
};

function formatSize(bytes: number): string {
  if (!bytes) return "";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i += 1;
  }
  return `${value.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export default function MediaBrowser({ open, title, onClose, onSelect }: MediaBrowserProps) {
  const [roots, setRoots] = useState<MediaRoot[]>([]);
  const [rootKey, setRootKey] = useState("");
  const [currentPath, setCurrentPath] = useState("");
  const [listing, setListing] = useState<MediaListing | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");

  const browse = useCallback(async (root: string, path: string) => {
    setLoading(true);
    setError("");
    try {
      const data = await api<MediaListing>(
        `/media/browse?root=${encodeURIComponent(root)}&path=${encodeURIComponent(path)}`,
      );
      setListing(data);
      setRootKey(data.root);
      setCurrentPath(data.path);
      setQuery("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر فتح المجلد");
      setListing(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    setError("");
    setListing(null);
    setCurrentPath("");
    setQuery("");
    setLoading(true);
    api<MediaRoot[]>("/media/roots")
      .then(async (list) => {
        if (cancelled) return;
        setRoots(list);
        if (list.length === 0) {
          setError("لم تُكوَّن أي مجلدات وسائط على الخادم. اضبط MEDIA_ROOTS أولاً.");
          setLoading(false);
          return;
        }
        setRootKey(list[0].key);
        await browse(list[0].key, "");
      })
      .catch((err) => {
        if (cancelled) return;
        setError(err instanceof ApiError ? err.message : "تعذّر تحميل مجلدات الوسائط");
        setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, browse]);

  useEffect(() => {
    if (!open) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") onClose();
    }
    document.addEventListener("keydown", onKey);
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = previous;
    };
  }, [open, onClose]);

  const filteredEntries = useMemo(() => {
    const entries = listing?.entries ?? [];
    const q = query.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((entry) => entry.name.toLowerCase().includes(q));
  }, [listing, query]);

  if (!open) return null;

  const currentRoot = roots.find((r) => r.key === rootKey);
  const segments = currentPath ? currentPath.split("/") : [];
  const builtParts: string[] = [];
  const crumbs = segments.map((seg) => {
    builtParts.push(seg);
    return { name: seg, path: builtParts.join("/") };
  });

  function choose(entry: MediaEntry) {
    if (!currentRoot || entry.is_dir) return;
    onSelect(entry, currentRoot);
    onClose();
  }

  return (
    <div
      className="modal-backdrop fixed inset-0 z-[60] flex items-center justify-center p-3 sm:p-4"
      role="dialog"
      aria-modal="true"
      aria-label={title || "اختيار ملف من الخادم"}
      onClick={onClose}
    >
      <div
        className="card animate-modal-in flex max-h-[88vh] w-full max-w-3xl flex-col overflow-hidden rounded-3xl"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center gap-3 border-b border-slate-100 px-5 py-4">
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-brand-50 text-brand-600">
            <HardDrive size={19} />
          </span>
          <div className="min-w-0 flex-1">
            <h2 className="truncate text-[15px] font-bold text-slate-900">{title || "اختيار ملف من الخادم"}</h2>
            <p className="mt-0.5 truncate font-mono text-[11px] text-slate-400" dir="ltr">
              {currentRoot ? `${currentRoot.path}${currentPath ? `/${currentPath}` : ""}` : "..."}
            </p>
          </div>
          <button
            type="button"
            className="icon-btn w-9 shrink-0 px-0"
            onClick={onClose}
            aria-label="إغلاق"
            title="إغلاق"
          >
            <X size={16} />
          </button>
        </div>

        {/* Toolbar: root + search */}
        <div className="flex flex-wrap items-center gap-2.5 border-b border-slate-100 px-5 py-3">
          <label className="text-xs font-semibold text-slate-500" htmlFor="media-root-select">
            المجلد الرئيسي
          </label>
          <select
            id="media-root-select"
            className="input w-auto min-w-40 py-2 text-xs font-semibold"
            value={rootKey}
            onChange={(e) => {
              const next = e.target.value;
              setRootKey(next);
              browse(next, "");
            }}
            disabled={roots.length <= 1 || loading}
          >
            {roots.map((r) => (
              <option key={r.key} value={r.key}>
                {r.label}
              </option>
            ))}
          </select>

          <div className="relative ms-auto w-full sm:w-56">
            <Search
              size={14}
              className="pointer-events-none absolute start-3 top-1/2 -translate-y-1/2 text-slate-400"
            />
            <input
              type="search"
              className="input py-2 ps-9 text-xs"
              placeholder="بحث في المجلد الحالي..."
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              disabled={loading || !listing}
              aria-label="بحث في الملفات"
            />
          </div>
        </div>

        {/* Breadcrumbs */}
        <div className="flex flex-wrap items-center gap-1 border-b border-slate-100 bg-slate-50/60 px-5 py-2 text-xs">
          <button
            type="button"
            className={`inline-flex items-center gap-1.5 rounded-lg px-2 py-1.5 font-semibold transition ${
              currentPath === "" ? "text-brand-600" : "text-slate-500 hover:bg-slate-100 hover:text-slate-800"
            }`}
            onClick={() => rootKey && browse(rootKey, "")}
            disabled={loading}
          >
            <FolderOpen size={13} />
            الجذر
          </button>
          {crumbs.map((crumb) => (
            <span key={crumb.path} className="flex items-center">
              <ChevronLeft size={13} className="mx-0.5 text-slate-300" />
              <button
                type="button"
                className="rounded-lg px-2 py-1.5 font-medium text-slate-600 transition hover:bg-slate-100 hover:text-slate-900"
                dir="auto"
                onClick={() => rootKey && browse(rootKey, crumb.path)}
                disabled={loading}
              >
                {crumb.name}
              </button>
            </span>
          ))}
        </div>

        {/* Entries */}
        <div className="min-h-[260px] flex-1 overflow-y-auto p-2 sm:p-2.5">
          {loading && (
            <div className="space-y-1.5 p-1.5" aria-label="جارٍ التحميل">
              {Array.from({ length: 5 }).map((_, i) => (
                <div key={i} className="flex items-center gap-3 rounded-xl px-2 py-2.5">
                  <div className="skeleton h-9 w-9 rounded-xl" />
                  <div className="flex-1 space-y-1.5">
                    <div className="skeleton h-3.5 w-1/3" />
                    <div className="skeleton h-2.5 w-1/5" />
                  </div>
                </div>
              ))}
            </div>
          )}

          {!loading && error && (
            <div className="flex flex-col items-center justify-center px-4 py-12 text-center">
              <span className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-red-50 text-red-600">
                <AlertTriangle size={22} />
              </span>
              <p className="max-w-sm text-sm font-medium text-slate-700">{error}</p>
              {roots.length > 0 && (
                <button
                  type="button"
                  className="btn-ghost btn-sm mt-4"
                  onClick={() => rootKey && browse(rootKey, currentPath)}
                >
                  <RefreshCw size={13} />
                  إعادة المحاولة
                </button>
              )}
            </div>
          )}

          {!loading && !error && listing && listing.entries.length === 0 && (
            <div className="flex flex-col items-center justify-center px-4 py-12 text-center">
              <span className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-400">
                <Inbox size={22} />
              </span>
              <p className="text-sm font-medium text-slate-600">لا توجد مجلدات أو ملفات وسائط في هذا المسار.</p>
              <p className="mt-1 text-xs text-slate-400">الامتدادات المعروضة محدودة عبر MEDIA_EXTENSIONS.</p>
            </div>
          )}

          {!loading && !error && listing && listing.entries.length > 0 && filteredEntries.length === 0 && (
            <div className="flex flex-col items-center justify-center px-4 py-12 text-center">
              <span className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-400">
                <Search size={22} />
              </span>
              <p className="text-sm font-medium text-slate-600">لا توجد نتائج مطابقة لـ «{query.trim()}»</p>
              <button type="button" className="btn-ghost btn-sm mt-4" onClick={() => setQuery("")}>
                مسح البحث
              </button>
            </div>
          )}

          {!loading && !error && filteredEntries.length > 0 && (
            <ul className="space-y-0.5">
              {filteredEntries.map((entry) => (
                <li key={entry.path}>
                  <button
                    type="button"
                    className="group flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-start transition hover:bg-slate-50 focus-visible:bg-slate-50 focus-visible:outline-none"
                    onClick={() => {
                      if (entry.is_dir) {
                        if (rootKey) browse(rootKey, entry.path);
                      } else {
                        choose(entry);
                      }
                    }}
                  >
                    <span
                      className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-xl transition ${
                        entry.is_dir
                          ? "bg-amber-50 text-amber-600 group-hover:bg-amber-100"
                          : "bg-brand-50 text-brand-600 group-hover:bg-brand-100"
                      }`}
                    >
                      {entry.is_dir ? <Folder size={17} /> : <FileVideo size={17} />}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span
                        className={`block truncate text-[13px] ${
                          entry.is_dir ? "font-semibold text-slate-800" : "font-medium text-slate-800"
                        }`}
                        dir="auto"
                      >
                        {entry.name}
                      </span>
                      <span className="mt-0.5 flex items-center gap-1.5 text-[11px] text-slate-400">
                        {entry.is_dir ? (
                          "مجلد"
                        ) : (
                          <>
                            <span dir="ltr" className="font-mono">
                              {formatSize(entry.size)}
                            </span>
                            {entry.mod_time && (
                              <>
                                <span className="h-0.5 w-0.5 rounded-full bg-slate-300" />
                                <span>{new Date(entry.mod_time).toLocaleDateString("ar")}</span>
                              </>
                            )}
                          </>
                        )}
                      </span>
                    </span>
                    {entry.is_dir ? (
                      <ChevronLeft
                        size={16}
                        className="shrink-0 text-slate-300 transition group-hover:-translate-x-0.5 group-hover:text-slate-500"
                      />
                    ) : (
                      <span className="flex shrink-0 items-center gap-1.5">
                        {entry.extension && (
                          <span className="rounded-md bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-slate-500">
                            {entry.extension}
                          </span>
                        )}
                        <span className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[11px] font-bold text-brand-600 opacity-0 transition group-hover:opacity-100">
                          <Check size={12} />
                          اختيار
                        </span>
                      </span>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          )}

          {!loading && listing?.truncated && (
            <p className="mx-2 mt-2 rounded-xl border border-amber-200 bg-amber-50 px-3.5 py-2.5 text-[11.5px] leading-5 text-amber-700">
              تم عرض أول 2000 عنصر فقط. استخدم مجلدات فرعية أضيق أو البحث للوصول إلى بقية الملفات.
            </p>
          )}
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 bg-slate-50/60 px-5 py-3 text-[11px] text-slate-500">
          <span className="inline-flex items-center gap-1.5">
            <Lock size={12} className="text-emerald-500" />
            قراءة فقط · اختر ملف فيديو لاستخدامه كمصدر للبث من الخادم
          </span>
          {!loading && listing && (
            <span className="font-mono text-[10.5px] text-slate-400" dir="ltr">
              {filteredEntries.length} / {listing.entries.length}
            </span>
          )}
        </div>
      </div>
    </div>
  );
}
