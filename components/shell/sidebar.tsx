"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/utils";
import { BrandMark } from "@/components/shell/brand-mark";
import { BrandWordmark } from "@/components/shell/brand-wordmark";
import { navItems, systemItems } from "@/components/shell/nav";

export function SidebarContent({
  onNavigate,
  version,
  latestVersion,
}: {
  onNavigate?: () => void;
  version: string;
  latestVersion?: string;
}) {
  const pathname = usePathname();

  const isActive = (href: string) => (href === "/" ? pathname === "/" : pathname.startsWith(href));

  const linkClass = (href: string) =>
    cn(
      "flex h-[34px] items-center gap-2.5 rounded-[6px] px-2 text-[13px] font-medium transition-colors",
      isActive(href)
        ? "bg-sidebar-accent font-semibold text-sidebar-accent-foreground"
        : "text-sidebar-foreground hover:bg-muted hover:text-foreground",
    );

  const iconClass = (href: string) =>
    cn("size-4 shrink-0", isActive(href) ? "text-sidebar-accent-foreground" : "text-muted-foreground");

  return (
    <div className="flex h-full flex-col px-4 pt-6 pb-5">
      <div className="px-2 pb-7">
        <Link href="/" onClick={onNavigate} className="flex items-center gap-2.5" aria-label="llm:gate overview">
          <BrandMark />
          <BrandWordmark />
        </Link>
      </div>

      <nav className="custom-scrollbar flex-1 overflow-y-auto">
        <p className="mb-1.5 px-2 text-[9px] font-semibold uppercase tracking-[0.13em] text-muted-foreground">
          Gateway
        </p>
        <div className="space-y-0.5">
          {navItems.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              onClick={onNavigate}
              className={linkClass(item.href)}
              aria-current={isActive(item.href) ? "page" : undefined}
            >
              <item.icon className={iconClass(item.href)} />
              <span>{item.label}</span>
            </Link>
          ))}
        </div>

        <p className="mt-6 mb-1.5 px-2 text-[9px] font-semibold uppercase tracking-[0.13em] text-muted-foreground">
          System
        </p>
        <div className="space-y-0.5">
          {systemItems.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              onClick={onNavigate}
              className={linkClass(item.href)}
              aria-current={isActive(item.href) ? "page" : undefined}
            >
              <item.icon className={iconClass(item.href)} />
              <span>{item.label}</span>
            </Link>
          ))}
        </div>
      </nav>

      <div className="mt-4 border-t border-sidebar-border px-2 pt-4">
        <p className="flex flex-wrap items-center gap-1.5 font-mono text-[9.5px] text-muted-foreground">
          <span>v{version}</span>
          {latestVersion ? (
            <a
              href={`https://github.com/d0nj/llmgate/releases/tag/v${latestVersion}`}
              target="_blank"
              rel="noreferrer"
              className="text-warning underline decoration-warning/40 underline-offset-2 hover:decoration-warning"
            >
              v{latestVersion} available
            </a>
          ) : null}
        </p>
      </div>
    </div>
  );
}

export function Sidebar({ version, latestVersion }: { version: string; latestVersion?: string }) {
  return (
    <aside className="flex w-60 flex-col border-r border-sidebar-border bg-sidebar">
      <SidebarContent version={version} latestVersion={latestVersion} />
    </aside>
  );
}
