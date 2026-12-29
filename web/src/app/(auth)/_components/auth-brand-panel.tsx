import { APP_CONFIG } from "@/config/app-config";

export function AuthBrandPanel() {
  return (
    <div className="hidden flex-col items-center justify-center bg-primary p-12 text-center lg:flex lg:w-1/3">
      <div className="relative flex items-center justify-center">
        <div className="absolute size-80 rounded-full border border-primary-foreground/10" />
        <div className="absolute size-60 rounded-full border border-primary-foreground/15" />
        <div className="absolute size-40 rounded-full border border-primary-foreground/20" />
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <picture className="contents">
          <source srcSet="/logo.webp" type="image/webp" />
          <img
            src="/logo.png"
            alt={APP_CONFIG.name}
            width={160}
            height={160}
            className="relative brightness-0 invert"
          />
        </picture>
      </div>
      {/* The rings reach 80px past the logo, so the text starts below them. */}
      <div className="mt-28 space-y-2 text-primary-foreground" data-testid="auth-brand">
        <p className="font-semibold text-2xl tracking-tight">{APP_CONFIG.name}</p>
        <p className="mx-auto max-w-xs text-primary-foreground/80 text-sm">{APP_CONFIG.tagline}</p>
      </div>
    </div>
  );
}
