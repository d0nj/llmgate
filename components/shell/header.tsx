"use client";

import { useState } from "react";
import { usePathname } from "next/navigation";
import { LogOut, Menu } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Drawer,
  DrawerContent,
  DrawerDescription,
  DrawerTitle,
  DrawerTrigger,
} from "@/components/ui/drawer";
import { Separator } from "@/components/ui/separator";
import { CopyEndpoint } from "@/components/shell/copy-endpoint";
import { logout } from "@/src/lib/actions";
import { pageMeta } from "@/components/shell/nav";
import { SidebarContent } from "@/components/shell/sidebar";
import { ThemeToggle } from "@/components/shell/theme-toggle";

export function Header({
  origin,
  version,
  latestVersion,
}: {
  origin?: string;
  version: string;
  latestVersion?: string;
}) {
  const pathname = usePathname();
  const meta = pageMeta(pathname);
  const [open, setOpen] = useState(false);

  return (
    <header className="z-20 flex h-16 shrink-0 items-center gap-3 border-b border-border bg-card px-4 md:px-6">
      <Drawer open={open} onOpenChange={setOpen} swipeDirection="left">
        <DrawerTrigger
          render={
            <Button variant="ghost" size="icon" className="lg:hidden" aria-label="Open navigation">
              <Menu className="size-5" />
            </Button>
          }
        />
        <DrawerContent className="w-60 p-0 [--drawer-content-width:15rem] sm:[--drawer-content-width:15rem]">
          <DrawerTitle className="sr-only">Navigation</DrawerTitle>
          <DrawerDescription className="sr-only">llm:gate navigation</DrawerDescription>
          <div className="flex h-full flex-col bg-sidebar">
            <SidebarContent onNavigate={() => setOpen(false)} version={version} latestVersion={latestVersion} />
          </div>
        </DrawerContent>
      </Drawer>

      <div className="min-w-0 flex-1">
        <h1 className="truncate text-xl leading-none font-semibold tracking-[-0.02em]">{meta.label}</h1>
        <p className="mt-1 hidden truncate text-xs leading-none text-muted-foreground md:block">{meta.description}</p>
      </div>

      <div className="flex shrink-0 items-center gap-1.5">
        <CopyEndpoint compact origin={origin} />
        <ThemeToggle />
        <Separator orientation="vertical" className="mx-0.5 hidden h-5 sm:block" />
        <form action={logout}>
          <Button
            variant="ghost"
            type="submit"
            aria-label="Sign out"
            title="Sign out"
            className="gap-1.5 px-2 text-[13px] text-muted-foreground hover:text-foreground"
          >
            <LogOut className="size-4" />
            <span className="hidden md:inline">Sign out</span>
          </Button>
        </form>
      </div>
    </header>
  );
}
