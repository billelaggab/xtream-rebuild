"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  ArrowDown,
  ArrowUp,
  Loader2,
  Music,
  Plus,
  Radio,
  Trash2,
  Upload,
} from "lucide-react";
import { api, ApiError, uploadFile } from "@/lib/api";
import ImageInput from "@/components/ImageInput";
import type { Category, RadioStation, RadioTrack } from "@/lib/types";

const AUDIO_ACCEPT = "audio/*,.mp3,.m4a,.aac,.flac,.ogg,.wav,.opus";

function statusBadge(st: RadioStation) {
  if (!st.enabled) return <span className="badge-slate">معطّلة</span>;
  if (st.status === "running") return <span className="badge-green">تبث الآن</span>;
  if (st.status === "error") return <span className="badge-red">خطأ</span>;
  return <span className="badge-amber">بانتظار البدء</span>;
}

export default function RadioPage() {
  const [stations, setStations] = useState<RadioStation[]>([]);
  const [categories, setCategories] = useState<Category[]>([]);
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [selected, setSelected] = useState<RadioStation | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  // Station create/edit form
  const [editId, setEditId] = useState<number | null>(null);
  const [name, setName] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [logoUrl, setLogoUrl] = useState("");
  const [sourceUrl, setSourceUrl] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [saving, setSaving] = useState(false);

  // Track management
  const [tracks, setTracks] = useState<RadioTrack[]>([]);
  const [trackTitle, setTrackTitle] = useState("");
  const [trackUrl, setTrackUrl] = useState("");
  const [uploading, setUploading] = useState(false);
  const [uploadProgress, setUploadProgress] = useState("");
  const [trackBusy, setTrackBusy] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const radioCategories = categories.filter((c) => c.type === "radio");

  const refreshSelected = useCallback(async (id: number) => {
    try {
      const detail = await api<RadioStation>(`/radio/${id}`);
      setSelected(detail);
      setTracks(detail.tracks ?? []);
    } catch {
      setSelected(null);
      setTracks([]);
    }
  }, []);

  const load = useCallback(async () => {
    try {
      const [st, cats] = await Promise.all([
        api<RadioStation[]>("/radio"),
        api<Category[]>("/categories"),
      ]);
      setStations(st);
      setCategories(cats);
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل الإذاعات");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
    const timer = setInterval(load, 8000);
    return () => clearInterval(timer);
  }, [load]);

  useEffect(() => {
    if (selectedId == null) {
      setSelected(null);
      setTracks([]);
      return;
    }
    refreshSelected(selectedId);
  }, [selectedId, refreshSelected]);

  function resetForm() {
    setEditId(null);
    setName("");
    setCategoryId("");
    setLogoUrl("");
    setSourceUrl("");
    setEnabled(true);
  }

  function startEdit(st: RadioStation) {
    setEditId(st.id);
    setName(st.name);
    setCategoryId(st.category_id ? String(st.category_id) : "");
    setLogoUrl(st.logo_url ?? "");
    setSourceUrl(st.source_url ?? "");
    setEnabled(st.enabled);
    setError("");
    setNotice("");
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  async function saveStation(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const payload = {
        name,
        category_id: categoryId ? Number(categoryId) : null,
        logo_url: logoUrl.trim(),
        source_url: sourceUrl.trim(),
        enabled,
      };
      if (editId) {
        await api<RadioStation>(`/radio/${editId}`, { method: "PUT", body: payload });
        setNotice(`تم تحديث الإذاعة «${name}»`);
        await refreshSelected(editId);
      } else {
        const created = await api<RadioStation>("/radio", { method: "POST", body: payload });
        setNotice(`تمت إضافة الإذاعة «${created.name}» — أضف ملفاتها الصوتية من الأسفل`);
        setSelectedId(created.id);
      }
      resetForm();
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حفظ الإذاعة");
    } finally {
      setSaving(false);
    }
  }

  async function deleteStation(st: RadioStation) {
    if (!confirm(`هل تريد حذف الإذاعة «${st.name}» وكل مقاطعها؟`)) return;
    setError("");
    setNotice("");
    try {
      await api(`/radio/${st.id}`, { method: "DELETE" });
      if (selectedId === st.id) {
        setSelectedId(null);
        setSelected(null);
        setTracks([]);
      }
      if (editId === st.id) resetForm();
      setNotice("تم حذف الإذاعة");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف الإذاعة");
    }
  }

  async function addTrackByUrl(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedId) return;
    setTrackBusy(true);
    setError("");
    setNotice("");
    try {
      await api<RadioTrack>(`/radio/${selectedId}/tracks`, {
        method: "POST",
        body: { title: trackTitle.trim(), source_url: trackUrl.trim() },
      });
      setTrackTitle("");
      setTrackUrl("");
      setNotice("تمت إضافة المقطع إلى قائمة التشغيل");
      await refreshSelected(selectedId);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّرت إضافة المقطع");
    } finally {
      setTrackBusy(false);
    }
  }

  async function uploadAudioFiles(fileList: FileList | null) {
    if (!selectedId || !fileList || fileList.length === 0) return;
    const files = Array.from(fileList);
    setUploading(true);
    setError("");
    setNotice("");
    let added = 0;
    try {
      for (let i = 0; i < files.length; i++) {
        const file = files[i];
        setUploadProgress(`جارٍ رفع ${i + 1} من ${files.length}: ${file.name}`);
        const uploaded = await uploadFile("audio", file);
        const title = file.name.replace(/\.[^.]+$/, "");
        await api<RadioTrack>(`/radio/${selectedId}/tracks`, {
          method: "POST",
          body: { title, source_url: uploaded.path },
        });
        added++;
      }
      setNotice(`تم رفع وإضافة ${added} ${added === 1 ? "مقطع" : "مقاطع"} إلى قائمة التشغيل بالترتيب`);
      await refreshSelected(selectedId);
      await load();
    } catch (err) {
      setError(
        err instanceof ApiError
          ? `تمت إضافة ${added} من ${files.length} — ${err.message}`
          : "تعذّر رفع الملفات الصوتية",
      );
      if (added > 0) {
        await refreshSelected(selectedId);
        await load();
      }
    } finally {
      setUploading(false);
      setUploadProgress("");
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  }

  async function moveTrack(index: number, dir: -1 | 1) {
    if (!selectedId) return;
    const target = index + dir;
    if (target < 0 || target >= tracks.length) return;
    const ids = tracks.map((t) => t.id);
    [ids[index], ids[target]] = [ids[target], ids[index]];
    setTrackBusy(true);
    setError("");
    try {
      const ordered = await api<RadioTrack[]>(`/radio/${selectedId}/tracks/order`, {
        method: "PUT",
        body: { ids },
      });
      setTracks(ordered);
      setNotice("تم تحديث ترتيب قائمة التشغيل");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحديث ترتيب المقاطع");
      await refreshSelected(selectedId);
    } finally {
      setTrackBusy(false);
    }
  }

  async function deleteTrack(track: RadioTrack) {
    if (!selectedId) return;
    if (!confirm(`حذف المقطع «${track.title || "بدون عنوان"}» من قائمة التشغيل؟`)) return;
    setTrackBusy(true);
    setError("");
    setNotice("");
    try {
      await api(`/radio/tracks/${track.id}`, { method: "DELETE" });
      setNotice("تم حذف المقطع");
      await refreshSelected(selectedId);
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف المقطع");
    } finally {
      setTrackBusy(false);
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">الإذاعات</h1>
        <p className="mt-1 text-sm text-slate-500">
          محطات راديو صوتية تُبث عبر HLS — ارفع عدة ملفات صوتية كقائمة تشغيل مرتّبة تُكرَّر تلقائياً، أو أضف رابط بث مباشر
        </p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={saveStation} className="card mb-6 grid gap-4 p-5 md:grid-cols-2 xl:grid-cols-4">
        <div className="flex items-center justify-between xl:col-span-4">
          <h2 className="flex items-center gap-2 font-bold text-slate-800">
            <Radio size={18} className="text-brand-500" />
            {editId ? `تعديل الإذاعة #${editId}` : "إضافة إذاعة جديدة"}
          </h2>
          {editId && (
            <button type="button" className="btn-ghost btn-sm" onClick={resetForm}>
              إلغاء التعديل
            </button>
          )}
        </div>
        <div>
          <label className="label">اسم الإذاعة</label>
          <input className="input" value={name} onChange={(e) => setName(e.target.value)} required placeholder="مثال: إذاعة القرآن" />
        </div>
        <div>
          <label className="label">التصنيف</label>
          <select className="input" value={categoryId} onChange={(e) => setCategoryId(e.target.value)}>
            <option value="">بدون تصنيف</option>
            {radioCategories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
          {radioCategories.length === 0 && (
            <p className="mt-1 text-[11px] text-slate-400">أنشئ تصنيفاً من نوع Radio في صفحة التصنيفات</p>
          )}
        </div>
        <div>
          <label className="label">الحالة</label>
          <select className="input" value={enabled ? "1" : "0"} onChange={(e) => setEnabled(e.target.value === "1")}>
            <option value="1">مفعّلة (تبث تلقائياً)</option>
            <option value="0">معطّلة</option>
          </select>
        </div>
        <ImageInput label="شعار الإذاعة" value={logoUrl} onChange={setLogoUrl} hint="رابط أو رفع صورة" />
        <div className="md:col-span-2 xl:col-span-4">
          <label className="label">رابط بث مباشر (اختياري)</label>
          <input
            className="input"
            dir="ltr"
            value={sourceUrl}
            onChange={(e) => setSourceUrl(e.target.value)}
            placeholder="https://example.com/radio.mp3 — اتركه فارغاً إذا كانت القائمة الصوتية كافية"
          />
          <p className="mt-1 text-[11px] text-slate-400">
            يُستخدم كبث مباشر عند عدم وجود ملفات في قائمة التشغيل، أو كخيار احتياطي
          </p>
        </div>
        <div className="flex items-end xl:col-span-4">
          <button type="submit" className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : editId ? "تحديث الإذاعة" : "إضافة الإذاعة"}
          </button>
        </div>
      </form>

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
        <div className="card overflow-hidden">
          <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
            <h2 className="font-bold text-slate-800">المحطات ({stations.length})</h2>
            <button onClick={load} className="btn-ghost btn-sm">
              تحديث
            </button>
          </div>
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>#</th>
                  <th>الاسم</th>
                  <th>التصنيف</th>
                  <th>المقاطع</th>
                  <th>الحالة</th>
                  <th>إجراءات</th>
                </tr>
              </thead>
              <tbody>
                {!loading && stations.length === 0 && (
                  <tr>
                    <td colSpan={6} className="py-10 text-center text-slate-400">
                      لا توجد إذاعات بعد — أضف أول إذاعة من النموذج أعلاه
                    </td>
                  </tr>
                )}
                {stations.map((st) => (
                  <tr key={st.id} className={selectedId === st.id ? "bg-brand-50/40" : undefined}>
                    <td className="text-slate-400">{st.id}</td>
                    <td className="font-semibold text-slate-800">
                      <div className="flex items-center gap-2">
                        {st.logo_url ? (
                          // eslint-disable-next-line @next/next/no-img-element
                          <img src={st.logo_url} alt="" className="h-8 w-8 rounded-lg object-cover" />
                        ) : (
                          <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-slate-100 text-slate-400">
                            <Music size={14} />
                          </span>
                        )}
                        <div className="min-w-0">
                          <div className="truncate">{st.name}</div>
                          {st.last_error && (
                            <div className="max-w-[220px] truncate text-[11px] text-red-500" title={st.last_error}>
                              {st.last_error}
                            </div>
                          )}
                        </div>
                      </div>
                    </td>
                    <td className="text-slate-600">{st.category_name ?? "—"}</td>
                    <td>
                      <span className="badge-slate">{st.track_count}</span>
                    </td>
                    <td>
                      {statusBadge(st)}
                      {st.pid ? <span className="mt-1 block text-[11px] text-slate-400" dir="ltr">PID {st.pid}</span> : null}
                    </td>
                    <td>
                      <div className="flex flex-wrap gap-1.5">
                        <button className="btn-primary btn-sm" onClick={() => setSelectedId(st.id)}>
                          قائمة التشغيل
                        </button>
                        <button className="btn-ghost btn-sm" onClick={() => startEdit(st)}>
                          تعديل
                        </button>
                        <button className="btn-danger btn-sm" onClick={() => deleteStation(st)}>
                          حذف
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        <div className="card overflow-hidden">
          <div className="border-b border-slate-100 px-5 py-4">
            <h2 className="font-bold text-slate-800">
              {selected ? `قائمة تشغيل «${selected.name}»` : "قائمة التشغيل"}
            </h2>
            <p className="mt-1 text-xs text-slate-500">
              {selected
                ? "الملفات تُبَث بالترتيب ثم تُعاد تلقائياً من البداية. استخدم الأسهم لتغيير الترتيب."
                : "اختر إذاعة من الجدول لإدارة مقاطعها الصوتية."}
            </p>
          </div>

          {selected ? (
            <div className="p-5">
              <div className="mb-5 rounded-xl border border-dashed border-slate-300 bg-slate-50/70 p-4">
                <div className="flex flex-wrap items-center gap-3">
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept={AUDIO_ACCEPT}
                    multiple
                    className="hidden"
                    onChange={(e) => uploadAudioFiles(e.target.files)}
                  />
                  <button
                    type="button"
                    className="btn-primary btn-sm"
                    disabled={uploading}
                    onClick={() => fileInputRef.current?.click()}
                  >
                    {uploading ? <Loader2 size={14} className="animate-spin" /> : <Upload size={14} />}
                    {uploading ? "جارٍ الرفع..." : "رفع ملفات صوتية (متعدد)"}
                  </button>
                  <span className="text-[11px] text-slate-500">
                    MP3 · M4A · AAC · FLAC · OGG · WAV · OPUS — يمكن اختيار عدة ملفات دفعة واحدة
                  </span>
                </div>
                {uploadProgress && <p className="mt-2 text-xs text-brand-600">{uploadProgress}</p>}
              </div>

              <form onSubmit={addTrackByUrl} className="mb-5 grid gap-3 sm:grid-cols-[1fr_1.4fr_auto]">
                <div>
                  <label className="label">عنوان المقطع</label>
                  <input className="input" value={trackTitle} onChange={(e) => setTrackTitle(e.target.value)} placeholder="اختياري" />
                </div>
                <div>
                  <label className="label">رابط صوتي مباشر</label>
                  <input
                    className="input"
                    dir="ltr"
                    value={trackUrl}
                    onChange={(e) => setTrackUrl(e.target.value)}
                    required
                    placeholder="https://example.com/track.mp3"
                  />
                </div>
                <div className="flex items-end">
                  <button type="submit" className="btn-ghost btn-sm" disabled={trackBusy}>
                    <Plus size={14} /> إضافة رابط
                  </button>
                </div>
              </form>

              {tracks.length === 0 ? (
                <div className="rounded-xl border border-slate-100 py-10 text-center text-sm text-slate-400">
                  لا توجد مقاطع بعد — ارفع ملفات صوتية أو أضف روابط
                </div>
              ) : (
                <ol className="space-y-2">
                  {tracks.map((t, idx) => (
                    <li
                      key={t.id}
                      className="flex items-center gap-3 rounded-xl border border-slate-100 bg-white px-3 py-2.5"
                    >
                      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-xs font-bold text-slate-500">
                        {idx + 1}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-sm font-semibold text-slate-800">
                          {t.title || `مقطع #${t.id}`}
                        </div>
                        <div className="truncate text-[11px] text-slate-400" dir="ltr" title={t.source_url}>
                          {t.source_url}
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-1">
                        <button
                          type="button"
                          className="btn-ghost btn-sm px-1.5"
                          disabled={trackBusy || idx === 0}
                          onClick={() => moveTrack(idx, -1)}
                          title="أعلى"
                          aria-label="تحريك لأعلى"
                        >
                          <ArrowUp size={14} />
                        </button>
                        <button
                          type="button"
                          className="btn-ghost btn-sm px-1.5"
                          disabled={trackBusy || idx === tracks.length - 1}
                          onClick={() => moveTrack(idx, 1)}
                          title="أسفل"
                          aria-label="تحريك لأسفل"
                        >
                          <ArrowDown size={14} />
                        </button>
                        <button
                          type="button"
                          className="btn-danger btn-sm px-1.5"
                          disabled={trackBusy}
                          onClick={() => deleteTrack(t)}
                          title="حذف المقطع"
                          aria-label="حذف المقطع"
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    </li>
                  ))}
                </ol>
              )}
            </div>
          ) : (
            <div className="flex flex-col items-center justify-center gap-3 px-5 py-16 text-center text-sm text-slate-400">
              <Music size={26} className="text-slate-300" />
              اختر إذاعة لعرض وإدارة مقاطعها الصوتية
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
