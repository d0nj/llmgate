import { Suspense } from "react";
import Link from "next/link";
import { count, eq } from "drizzle-orm";
import { connection } from "next/server";
import { Activity, ArrowUpRight, GitBranch, KeyRound, Layers, Server, Wallet } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { CopyEndpoint } from "@/components/shell/copy-endpoint";
import { getDb } from "@/src/db";
import { clientKeys, combos, providers } from "@/src/db/schema";
import { dashboardOrigin } from "@/src/lib/dashboard-url";
import { formatNumber, formatTime, formatTokens, formatUsd } from "@/src/lib/format";
import { requireSession } from "@/src/lib/session";
import { getUsageHealth, getUsageReport } from "@/src/lib/usage-report";
import { HealthStrip } from "./health-strip";

export const metadata = {
  title: "Overview",
};

function Stat({
  label,
  value,
  hint,
  icon: Icon,
}: {
  label: string;
  value: string;
  hint: string;
  icon: typeof Server;
}) {
  return (
    <Card>
      <CardHeader>
        <CardDescription className="flex items-center gap-2 font-mono text-[10px] font-medium uppercase tracking-[0.12em]">
          <Icon className="size-3.5" />
          {label}
        </CardDescription>
        <CardTitle className="font-heading text-2xl tabular-nums">{value}</CardTitle>
      </CardHeader>
      <CardContent className="text-xs text-muted-foreground">{hint}</CardContent>
    </Card>
  );
}

async function OverviewData() {
  await connection();
  await requireSession();
  const origin = await dashboardOrigin();

  const db = getDb();
  const report = await getUsageReport("7d");
  const health = await getUsageHealth(60);
  const providerCount = await db.select({ value: count() }).from(providers);

  const keyCount = await db
    .select({ value: count() })
    .from(clientKeys)
    .where(eq(clientKeys.revoked, 0));

  const comboRows = await db.select({ name: combos.name, strategy: combos.strategy }).from(combos).orderBy(combos.name);

  const providerTotal = Number(providerCount[0]?.value ?? 0);
  const keyTotal = Number(keyCount[0]?.value ?? 0);
  const recent = report.recent.slice(0, 5);

  return (
    <div className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Stat
          label="Providers"
          value={formatNumber(providerTotal)}
          hint="Endpoints and models"
          icon={Server}
        />
        <Stat label="Client keys" value={formatNumber(keyTotal)} hint="Active scopes" icon={KeyRound} />
        <Stat
          label="Requests · 7d"
          value={formatNumber(report.totals.requests)}
          hint="All ingress formats"
          icon={Layers}
        />
        <Stat
          label="Spend · 7d"
          value={formatUsd(report.totals.cost)}
          hint={`${formatTokens(report.totals.total)} tokens`}
          icon={Wallet}
        />
      </div>

      <HealthStrip health={health} />

      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardHeader className="border-b">
            <CardTitle className="flex items-center gap-2">
              Recent requests
              <Badge variant="outline">{recent.length}</Badge>
            </CardTitle>
            <CardDescription>Request traces without prompt or response text.</CardDescription>
            <CardAction>
              <Link href="/usage">
                <Button variant="ghost" size="sm">
                  Usage <ArrowUpRight className="size-3.5" />
                </Button>
              </Link>
            </CardAction>
          </CardHeader>
          <CardContent className="px-0">
            {recent.length === 0 ? (
              <div className="flex flex-col items-center gap-2 px-6 py-14 text-center">
                <Activity className="size-5 text-muted-foreground" />
                <p className="text-sm font-medium">No requests yet</p>
                <p className="text-xs text-muted-foreground">
                  Send a request with a client key and it will appear here.
                </p>
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Time</TableHead>
                    <TableHead>Requested</TableHead>
                    <TableHead className="text-right">Tokens</TableHead>
                    <TableHead className="text-right">Cost</TableHead>
                    <TableHead className="text-right">Status</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {recent.map((row) => (
                    <TableRow key={row.id}>
                      <TableCell className="whitespace-nowrap text-muted-foreground">
                        {formatTime(row.createdAt)}
                      </TableCell>
                      <TableCell className="font-mono text-xs">{row.requestedModel || "—"}</TableCell>
                      <TableCell className="text-right tabular-nums">
                        {formatNumber(row.promptTokens + row.completionTokens)}
                      </TableCell>
                      <TableCell className="text-right tabular-nums">{formatUsd(row.costUsd)}</TableCell>
                      <TableCell className="text-right">
                        <Badge variant={row.status >= 400 ? "destructive" : "secondary"}>{row.status}</Badge>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </CardContent>
        </Card>

        <div className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Quick start</CardTitle>
              <CardDescription>Any OpenAI client works.</CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              <CopyEndpoint origin={origin} />
              <div className="space-y-1.5 font-mono text-[11px]">
                <div className="flex items-center justify-between gap-3">
                  <span className="text-muted-foreground">METHOD</span>
                  <span>POST</span>
                </div>
                <div className="flex items-center justify-between gap-3">
                  <span className="text-muted-foreground">MODEL</span>
                  <span>openai/gpt-6.2-sol</span>
                </div>
                <div className="flex items-center justify-between gap-3">
                  <span className="text-muted-foreground">AUTH</span>
                  <span className="truncate">Bearer $LLMGATE_KEY</span>
                </div>
              </div>
              <Link href="/system" className="block">
                <Button variant="outline" size="sm" className="w-full">
                  Full example <ArrowUpRight className="size-3.5" />
                </Button>
              </Link>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <GitBranch className="size-4 text-primary" />
                Routing
              </CardTitle>
              <CardDescription>
                {comboRows.length === 0
                  ? "No combos yet."
                  : `${comboRows.length} combo${comboRows.length === 1 ? "" : "s"}`}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-2">
              {comboRows.slice(0, 3).map((combo) => (
                <div key={combo.name} className="flex items-center justify-between gap-2 text-sm">
                  <span className="truncate font-medium">{combo.name}</span>
                  <Badge variant="outline" className="font-mono text-[10px]">
                    {combo.strategy}
                  </Badge>
                </div>
              ))}
              <Link href="/routing" className="block pt-1">
                <Button variant="ghost" size="sm" className="w-full">
                  Open routing <ArrowUpRight className="size-3.5" />
                </Button>
              </Link>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}

function OverviewSkeleton() {
  return (
    <div className="space-y-4">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {Array.from({ length: 4 }).map((_, index) => (
          <Card key={index}>
            <CardContent className="py-8">
              <div className="h-4 w-24 animate-pulse rounded bg-secondary" />
            </CardContent>
          </Card>
        ))}
      </div>
      <Card>
        <CardContent className="py-6">
          <div className="h-16 animate-pulse rounded-lg bg-secondary/60" />
        </CardContent>
      </Card>
      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardContent className="py-10">
            <div className="h-48 animate-pulse rounded-lg bg-secondary/60" />
          </CardContent>
        </Card>
        <Card>
          <CardContent className="py-10">
            <div className="h-48 animate-pulse rounded-lg bg-secondary/60" />
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export default function OverviewPage() {
  return (
    <Suspense fallback={<OverviewSkeleton />}>
      <OverviewData />
    </Suspense>
  );
}
