import { Suspense } from "react";
import { connection } from "next/server";
import { Card, CardContent } from "@/components/ui/card";
import { listProviderViews } from "@/src/lib/provider-view";
import { requireSession } from "@/src/lib/session";
import { ProviderCatalog } from "./provider-catalog";

export const metadata = {
  title: "Providers",
};

async function ProvidersData() {
  await connection();
  await requireSession();
  const providers = await listProviderViews();

  return <ProviderCatalog providers={providers} />;
}

function ProvidersSkeleton() {
  return (
    <div className="space-y-8">
      <div className="h-8 w-64 animate-pulse rounded-lg bg-secondary" />
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
        {Array.from({ length: 8 }).map((_, index) => (
          <Card key={index} size="sm">
            <CardContent className="flex items-center gap-3 py-3">
              <div className="size-9 animate-pulse rounded-[10px] bg-secondary" />
              <div className="space-y-1.5">
                <div className="h-3.5 w-24 animate-pulse rounded bg-secondary" />
                <div className="h-3 w-16 animate-pulse rounded bg-secondary/70" />
              </div>
            </CardContent>
          </Card>
        ))}
      </div>
    </div>
  );
}

export default function ProvidersPage() {
  return (
    <Suspense fallback={<ProvidersSkeleton />}>
      <ProvidersData />
    </Suspense>
  );
}
