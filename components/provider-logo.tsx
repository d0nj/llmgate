import Image from "next/image";
import { cn } from "@/lib/utils";

export function ProviderLogo({
  name,
  color,
  src,
  tint,
  size = 36,
  className,
}: {
  name: string;
  color: string;
  src?: string;
  tint?: string;
  size?: number;
  className?: string;
}) {
  const initials = name.replaceAll(/[^a-zA-Z0-9]/g, "").slice(0, 2).toUpperCase() || "AI";

  return (
    <span
      className={cn(
        "relative flex shrink-0 items-center justify-center overflow-hidden rounded-lg border border-black/[0.04] dark:border-white/[0.06]",
        className,
      )}
      style={{ width: size, height: size, backgroundColor: `${color}18` }}
    >
      {src ? (
        tint ? (
          <span
            aria-hidden="true"
            className="absolute inset-0 m-auto"
            style={{
              width: "62%",
              height: "62%",
              backgroundColor: tint,
              maskImage: `url(${src})`,
              WebkitMaskImage: `url(${src})`,
              maskSize: "contain",
              WebkitMaskSize: "contain",
              maskRepeat: "no-repeat",
              WebkitMaskRepeat: "no-repeat",
              maskPosition: "center",
              WebkitMaskPosition: "center",
            }}
          />
        ) : (
          <Image
            src={src}
            alt=""
            width={size}
            height={size}
            loading="lazy"
            unoptimized
            className="absolute inset-0 m-auto size-[72%] object-contain"
          />
        )
      ) : (
        <span className="text-[10px] font-semibold tracking-wide" style={{ color }}>
          {initials}
        </span>
      )}
    </span>
  );
}
