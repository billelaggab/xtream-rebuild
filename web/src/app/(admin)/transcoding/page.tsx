"use client";

import { useCallback, useEffect, useState } from "react";
import { api, ApiError } from "@/lib/api";
import type { TranscodingProfile } from "@/lib/types";

const PRESETS = [
  "ultrafast",
  "superfast",
  "veryfast",
  "faster",
  "fast",
  "medium",
  "slow",
  "slower",
  "veryslow",
];

const EMPTY = {
  name: "",
  video_codec: "libx264",
  audio_codec: "aac",
  video_bitrate_kbps: 2500,
  audio_bitrate_kbps: 128,
  width: 1280,
  height: 720,
  preset: "veryfast",
};

export default function TranscodingPage() {
  const [profiles, setProfiles] = useState<TranscodingProfile[]>([]);
  const [form, setForm] = useState({ ...EMPTY });
  const [editId, setEditId] = useState<number | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      setProfiles(await api<TranscodingProfile[]>("/transcoding"));
      setError("");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر تحميل ملفات التحويل");
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  function setField<K extends keyof typeof EMPTY>(key: K, value: (typeof EMPTY)[K]) {
    setForm((prev) => ({ ...prev, [key]: value }));
  }

  function reset() {
    setForm({ ...EMPTY });
    setEditId(null);
  }

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const body = {
        ...form,
        name: form.name.trim(),
        video_bitrate_kbps: Number(form.video_bitrate_kbps) || 0,
        audio_bitrate_kbps: Number(form.audio_bitrate_kbps) || 0,
        width: Number(form.width) || 0,
        height: Number(form.height) || 0,
      };
      if (editId) {
        await api<TranscodingProfile>(`/transcoding/${editId}`, { method: "PUT", body });
        setNotice("تم تحديث ملف التحويل");
      } else {
        await api<TranscodingProfile>("/transcoding", { method: "POST", body });
        setNotice("تمت إضافة ملف التحويل");
      }
      reset();
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حفظ ملف التحويل");
    } finally {
      setSaving(false);
    }
  }

  function startEdit(p: TranscodingProfile) {
    setEditId(p.id);
    setForm({
      name: p.name,
      video_codec: p.video_codec,
      audio_codec: p.audio_codec,
      video_bitrate_kbps: p.video_bitrate_kbps,
      audio_bitrate_kbps: p.audio_bitrate_kbps,
      width: p.width,
      height: p.height,
      preset: p.preset,
    });
    setNotice("");
    setError("");
  }

  async function remove(id: number) {
    if (!confirm("حذف ملف التحويل؟")) return;
    setError("");
    setNotice("");
    try {
      await api(`/transcoding/${id}`, { method: "DELETE" });
      if (editId === id) reset();
      setNotice("تم حذف ملف التحويل");
      await load();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر حذف ملف التحويل");
    }
  }

  return (
    <div>
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-slate-900">ملفات التحويل (Transcoding)</h1>
        <p className="mt-1 text-sm text-slate-500">تطبيق إعدادات ترميز FFmpeg على القنوات الحية</p>
      </div>

      {error && <p className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-700">{error}</p>}
      {notice && <p className="mb-4 rounded-xl bg-emerald-50 px-4 py-3 text-sm text-emerald-700">{notice}</p>}

      <form onSubmit={save} className="card mb-6 grid gap-4 p-5 sm:grid-cols-2 xl:grid-cols-4">
        <div className="xl:col-span-2">
          <label className="label">اسم الملف</label>
          <input className="input" value={form.name} onChange={(e) => setField("name", e.target.value)} required placeholder="مثال: 720p" />
        </div>
        <div>
          <label className="label">Video codec</label>
          <input className="input" dir="ltr" value={form.video_codec} onChange={(e) => setField("video_codec", e.target.value)} required />
        </div>
        <div>
          <label className="label">Audio codec</label>
          <input className="input" dir="ltr" value={form.audio_codec} onChange={(e) => setField("audio_codec", e.target.value)} required />
        </div>
        <div>
          <label className="label">Video bitrate (kbps)</label>
          <input className="input" dir="ltr" type="number" min={100} max={50000} value={form.video_bitrate_kbps} onChange={(e) => setField("video_bitrate_kbps", Number(e.target.value))} required />
        </div>
        <div>
          <label className="label">Audio bitrate (kbps)</label>
          <input className="input" dir="ltr" type="number" min={16} max={1024} value={form.audio_bitrate_kbps} onChange={(e) => setField("audio_bitrate_kbps", Number(e.target.value))} required />
        </div>
        <div className="grid grid-cols-2 gap-2">
          <div>
            <label className="label">Width</label>
            <input className="input" dir="ltr" type="number" min={0} value={form.width} onChange={(e) => setField("width", Number(e.target.value))} />
          </div>
          <div>
            <label className="label">Height</label>
            <input className="input" dir="ltr" type="number" min={0} value={form.height} onChange={(e) => setField("height", Number(e.target.value))} />
          </div>
        </div>
        <div>
          <label className="label">Preset</label>
          <select className="input" value={form.preset} onChange={(e) => setField("preset", e.target.value)}>
            {PRESETS.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
        </div>
        <div className="flex items-end gap-2 xl:col-span-4">
          <button type="submit" className="btn-primary" disabled={saving}>
            {saving ? "جارٍ الحفظ..." : editId ? "تحديث الملف" : "إضافة ملف"}
          </button>
          {editId && (
            <button type="button" className="btn-ghost" onClick={reset}>
              إلغاء التعديل
            </button>
          )}
        </div>
      </form>

      <div className="card overflow-hidden">
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-4">
          <h2 className="font-bold text-slate-800">الملفات ({profiles.length})</h2>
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
                <th>الفيديو</th>
                <th>الصوت</th>
                <th>الأبعاد</th>
                <th>Preset</th>
                <th>إجراءات</th>
              </tr>
            </thead>
            <tbody>
              {profiles.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-slate-400">
                    لا توجد ملفات تحويل بعد
                  </td>
                </tr>
              )}
              {profiles.map((p) => (
                <tr key={p.id}>
                  <td className="text-slate-400">{p.id}</td>
                  <td className="font-semibold text-slate-800">{p.name}</td>
                  <td dir="ltr" className="text-xs text-slate-600">
                    {p.video_codec} @ {p.video_bitrate_kbps}k
                  </td>
                  <td dir="ltr" className="text-xs text-slate-600">
                    {p.audio_codec} @ {p.audio_bitrate_kbps}k
                  </td>
                  <td dir="ltr" className="text-xs text-slate-500">
                    {p.width > 0 && p.height > 0 ? `${p.width}×${p.height}` : "المصدر"}
                  </td>
                  <td className="text-xs text-slate-500" dir="ltr">
                    {p.preset}
                  </td>
                  <td>
                    <div className="flex flex-wrap gap-1.5">
                      <button className="btn-ghost btn-sm" onClick={() => startEdit(p)}>
                        تعديل
                      </button>
                      <button className="btn-danger btn-sm" onClick={() => remove(p.id)}>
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
    </div>
  );
}
