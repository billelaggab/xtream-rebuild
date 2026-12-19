import { RadioTower } from "lucide-react";

type BrandMarkProps = {
  size?: "sm" | "md" | "lg";
  withGlow?: boolean;
};

const sizes = {
  sm: { box: "h-9 w-9 rounded-xl", icon: 17 },
  md: { box: "h-10 w-10 rounded-[14px]", icon: 19 },
  lg: { box: "h-12 w-12 rounded-2xl", icon: 23 },
};

export default function BrandMark({ size = "md", withGlow = true }: BrandMarkProps) {
  const s = sizes[size];
  return (
    <span
      className={`relative inline-flex shrink-0 items-center justify-center bg-gradient-to-br from-brand-400 via-brand-500 to-brand-700 text-white ${s.box} ${
        withGlow ? "shadow-[0_8px_20px_-6px_rgba(70,86,245,0.65)] ring-1 ring-white/20" : "ring-1 ring-white/10"
      }`}
    >
      <span className="pointer-events-none absolute inset-0 rounded-[inherit] bg-gradient-to-t from-black/20 to-white/10" />
      <RadioTower size={s.icon} strokeWidth={2.1} className="relative" />
    </span>
  );
}
