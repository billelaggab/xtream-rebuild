"use client";

import { useCallback, useEffect, useState } from "react";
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
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  if (!open) return null;

  const currentRoot = roots.find((r) => r.key === rootKey);
  const segments = currentPath ? currentPath.split("/") : [];
  const builtParts: string[] = [];
  const crumbs = segments.map((seg) => {
    builtParts.push(seg);
    return { name: seg, path: builtParts.join("/") };
  });

  function choose(entry: MediaEntry) {
    if (!currentRoot) return;
    onSelect(entry, currentRoot);
    onClose();
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4"
      role="dialog"
      aria-modal="true"
      onClick={onClose}
    >
      <div
        className="card flex max-h-[85vh] w-full max-w-3xl flex-col overflow-hidden"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-3 border-b border-slate-200 px-5 py-4">
          <div>
            <h2 className="text-lg font-bold text-slate-900">{title || "اختيار ملف من الخادم"}</h2>
            {currentRoot && (
              <p className="mt-0.5 text-xs text-slate-400" dir="ltr">
                {currentRoot.path}
              </p>
            )}
          </div>
          <button type="button" className="btn-ghost btn-sm" onClick={onClose}>
            إغلاق
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2 border-b border-slate-200 px-5 py-3">
          <label className="label mb-0">المجلد الرئيسي</label>
          <select
            className="input w-auto min-w-40"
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
        </div>

        <div className="flex flex-wrap items-center gap-1 border-b border-slate-200 bg-slate-50 px-5 py-2 text-sm">
          <button
            type="button"
            className="rounded px-2 py-1 font-semibold text-brand-700 hover:bg-brand-50"
            onClick={() => rootKey && browse(rootKey, "")}
          >
            الجذر
          </button>
          {crumbs.map((crumb) => (
            <span key={crumb.path} className="flex items-center gap-1">
              <span className="text-slate-300">/</span>
              <button
                type="button"
                className="rounded px-2 py-1 text-slate-600 hover:bg-slate-200/70"
                dir="auto"
                onClick={() => rootKey && browse(rootKey, crumb.path)}
              >
                {crumb.name}
              </button>
            </span>
          ))}
        </div>

        <div className="flex-1 overflow-y-auto px-2 py-2">
          {error && <p className="m-3 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
          {loading && <p className="m-3 text-sm text-slate-400">جارٍ التحميل...</p>}
          {!loading && !error && listing && listing.entries.length === 0 && (
            <p className="m-3 text-sm text-slate-400">لا توجد مجلدات أو ملفات وسائط في هذا المسار.</p>
          )}
          {!loading && !error && listing && listing.entries.length > 0 && (
            <ul className="divide-y divide-slate-100">
              {listing.entries.map((entry) => (
                <li key={entry.path}>
                  <button
                    type="button"
                    className="flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-start transition hover:bg-brand-50/60"
                    onClick={() => (entry.is_dir ? rootKey && browse(rootKey, entry.path) : choose(entry))}
                  >
                    <span className="text-lg leading-none">{entry.is_dir ? "📁" : "🎬"}</span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-medium text-slate-800" dir="auto">
                        {entry.name}
                      </span>
                      {!entry.is_dir && (
                        <span className="mt-0.5 block text-xs text-slate-400" dir="ltr">
                          {formatSize(entry.size)}
                        </span>
                      )}
                    </span>
                    {entry.is_dir ? (
                      <span className="text-xs font-semibold text-slate-400">فتح</span>
                    ) : (
                      <span className="badge-green uppercase">{entry.extension}</span>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          )}
          {listing?.truncated && (
            <p className="m-3 rounded-xl bg-amber-50 px-4 py-2 text-xs text-amber-700">
              تم عرض أول 2000 عنصر فقط. استخدم مجلدات فرعية أضيق للوصول إلى بقية الملفات.
            </p>
          )}
        </div>

        <div className="border-t border-slate-200 bg-slate-50 px-5 py-3 text-xs text-slate-500">
          اختر ملف فيديو لاستخدامه كمصدر. تتم القراءة فقط من المجلدات المكوَّنة على الخادم.
        </div>
      </div>
    </div>
  );
}
