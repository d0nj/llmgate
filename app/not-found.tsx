import Link from "next/link";
import { BrandMark } from "@/components/shell/brand-mark";
import { BrandWordmark } from "@/components/shell/brand-wordmark";
import { buttonVariants } from "@/components/ui/button";

export const metadata = {
  title: "Not found",
};

export default function NotFound() {
  return (
    <div className="flex min-h-dvh flex-col items-center justify-center gap-5 bg-background p-6 text-center">
      <div className="flex flex-col items-center gap-3">
        <BrandMark className="size-14" />
        <BrandWordmark className="text-[20px]" />
      </div>
      <h1 className="font-heading text-2xl font-medium tracking-tight">Page not found</h1>
      <Link href="/" className={buttonVariants({ variant: "outline", size: "sm" })}>
        Back to overview
      </Link>
    </div>
  );
}
