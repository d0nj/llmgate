import { Suspense } from "react";
import { connection } from "next/server";
import { Header } from "@/components/shell/header";
import { Sidebar } from "@/components/shell/sidebar";
import { dashboardOrigin } from "@/src/lib/dashboard-url";
import { APP_VERSION, isVersionBehind } from "@/src/lib/app-version";
import { getLatestReleaseVersion } from "@/src/lib/latest-release";

function ShellSkeleton() {
  return (
    <div className="flex h-dvh overflow-hidden bg-background">
      <div className="hidden w-60 border-r border-sidebar-border bg-sidebar lg:block" />
      <main className="flex min-w-0 flex-1 flex-col">
        <div className="h-16 shrink-0 border-b border-border bg-card" />
        <div className="mx-auto w-full max-w-[1440px] p-4 md:p-6">
          <div className="h-40 animate-pulse rounded-lg bg-muted/60" />
        </div>
      </main>
    </div>
  );
}

async function DashboardShell({ children }: { children: React.ReactNode }) {
  await connection();
  const origin = await dashboardOrigin();
  const latestVersion = await getLatestReleaseVersion();
  const upgradeVersion =
    latestVersion !== null && isVersionBehind(APP_VERSION, latestVersion) ? latestVersion : undefined;

  return (
    <div className="flex h-dvh overflow-hidden bg-background">
      <div className="hidden lg:flex">
        <Suspense fallback={<div className="w-60 border-r border-sidebar-border bg-sidebar" />}>
          <Sidebar version={APP_VERSION} latestVersion={upgradeVersion} />
        </Suspense>
      </div>
      <main className="relative flex min-w-0 flex-1 flex-col">
        <Suspense fallback={<div className="h-16 shrink-0 border-b border-border bg-card" />}>
          <Header origin={origin} version={APP_VERSION} latestVersion={upgradeVersion} />
        </Suspense>
        <div className="custom-scrollbar flex-1 overflow-y-auto">
          <div className="mx-auto w-full max-w-[1440px] p-4 md:p-6">{children}</div>
        </div>
      </main>
    </div>
  );
}

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  return (
    <Suspense fallback={<ShellSkeleton />}>
      <DashboardShell>{children}</DashboardShell>
    </Suspense>
  );
}
