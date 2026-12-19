"use client";

import { useRef, useState } from "react";
import { ImagePlus, Loader2, X } from "lucide-react";
import { ApiError, uploadFile } from "@/lib/api";

type ImageInputProps = {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  hint?: string;
};

const ACCEPT = "image/png,image/jpeg,image/webp,image/gif,image/avif";

// ImageInput lets admins set an artwork field either by pasting a URL or by
// uploading an image file to the server (/uploads/artwork/...).
export default function ImageInput({ label, value, onChange, placeholder = "https://...", hint }: ImageInputProps) {
  const inputRef = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState("");

  async function onFile(file: File | undefined) {
    if (!file) return;
    setUploading(true);
    setError("");
    try {
      const res = await uploadFile("artwork", file);
      onChange(res.url);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "تعذّر رفع الصورة");
    } finally {
      setUploading(false);
      if (inputRef.current) inputRef.current.value = "";
    }
  }

  return (
    <div>
      <label className="label">{label}</label>
      <div className="flex items-start gap-2">
        <div className="flex h-16 w-16 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-slate-200 bg-slate-50">
          {value ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img src={value} alt="" className="h-full w-full object-cover" />
          ) : (
            <ImagePlus size={20} className="text-slate-300" />
          )}
        </div>
        <div className="min-w-0 flex-1 space-y-1.5">
          <div className="flex gap-1.5">
            <input
              className="input min-w-0 flex-1"
              dir="ltr"
              value={value}
              onChange={(e) => onChange(e.target.value)}
              placeholder={placeholder}
            />
            {value && (
              <button
                type="button"
                className="btn-ghost btn-sm shrink-0 px-2"
                onClick={() => onChange("")}
                aria-label="إزالة الصورة"
                title="إزالة الصورة"
              >
                <X size={14} />
              </button>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <input
              ref={inputRef}
              type="file"
              accept={ACCEPT}
              className="hidden"
              onChange={(e) => onFile(e.target.files?.[0])}
            />
            <button
              type="button"
              className="btn-ghost btn-sm"
              disabled={uploading}
              onClick={() => inputRef.current?.click()}
            >
              {uploading ? <Loader2 size={14} className="animate-spin" /> : <ImagePlus size={14} />}
              {uploading ? "جارٍ الرفع..." : "رفع صورة من الخادم"}
            </button>
            {hint && <span className="text-[11px] text-slate-400">{hint}</span>}
          </div>
          {error && <p className="text-xs text-red-600">{error}</p>}
        </div>
      </div>
    </div>
  );
}
