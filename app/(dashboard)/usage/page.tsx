import { Suspense } from "react";
import type { ReactNode } from "react";
import Link from "next/link";
import { connection } from "next/server";
import {
  Activity,
  ArrowDownToLine,
  ArrowUpFromLine,
  ChevronLeft,
  ChevronRight,
  Coins,
  Cpu,
  Database,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { formatNumber, formatTime, formatTokens, formatUsd } from "@/src/lib/format";
import { requireSession } from "@/src/lib/session";
import { getUsageReport } from "@/src/lib/usage-report";
import type { UsagePeriod } from "@/src/lib/usage-report";
import { cn } from "@/lib/utils";
import { BreakdownChart } from "./breakdown-chart";

export const metadata = {
  title: "Usage",
};
import { UsageChart } from "./usage-chart";

const periods: Array<{ id: UsagePeriod; label: string }> = [
  { id: "today", label: "Today" },
  { id: "24h", label: "24h" },
  { id: "7d", label: "7D" },
  { id: "30d", label: "30D" },
  { id: "60d", label: "60D" },
  { id: "all", label: "All" },
];

function isUsagePeriod(value: string | undefined): value is UsagePeriod {
  return periods.some((period) => period.id === value);
}

function parsePeriod(value: string | undefined): UsagePeriod {
  return isUsagePeriod(value) ? value : "7d";
}

const RECENT_PAGE_SIZE = 50;

function parsePage(value: string | undefined): number {
  const page = Number.parseInt(value ?? "", 10);

  return Number.isFinite(page) && page > 0 ? page : 1;
}

function usageHref(period: UsagePeriod, page: number): string {
  const params = new URLSearchParams();

  if (period !== "7d") {
    params.set("range", period);
  }

  if (page > 1) {
    params.set("page", String(page));
  }

  const query = params.toString();

  return query ? `/usage?${query}` : "/usage";
}

function PageLink({
  href,
  disabled,
  children,
}: {
  href: string;
  disabled: boolean;
  children: ReactNode;
}) {
  return (
    <Link
      href={href}
      scroll={false}
      aria-disabled={disabled || undefined}
      tabIndex={disabled ? -1 : undefined}
      className={cn(
        buttonVariants({ variant: "ghost", size: "xs" }),
        disabled && "pointer-events-none opacity-50",
      )}
    >
      {children}
    </Link>
  );
}

function formatLatency(value: number): string {
  if (value >= 1000) {return `${(value / 1000).toFixed(1)}s`;}

  return `${formatNumber(Math.round(value))} ms`;
}

function Metric({
  label,
  icon: Icon,
  value,
  hint,
  valueClassName,
}: {
  label: string;
  icon: typeof Activity;
  value: string;
  hint: string;
  valueClassName?: string;
}) {
  return (
    <Card>
      <CardHeader>
        <CardDescription className="flex items-center gap-2 font-mono text-[10px] font-medium uppercase tracking-[0.12em]">
          <Icon className="size-3.5" />
          {label}
        </CardDescription>
        <CardTitle className={cn("font-heading text-2xl tabular-nums", valueClassName)}>
          {value}
        </CardTitle>
      </CardHeader>
      <CardContent className="text-xs text-muted-foreground">{hint}</CardContent>
    </Card>
  );
}

async function UsageData({
  searchParams,
}: {
  searchParams: Promise<{ range?: string; page?: string }>;
}) {
  await connection();
  await requireSession();

  const params = await searchParams;
  const period = parsePeriod(params.range);
  const page = parsePage(params.page);
  const report = await getUsageReport(period, { page, pageSize: RECENT_PAGE_SIZE });

  const {
    requests,
    prompt: promptTokens,
    completion: completionTokens,
    cached: cachedTokens,
    total: totalTokens,
    cost,
    successRate,
    averageLatency,
    cachedShare,
  } = report.totals;

  const showSpend = cost > 0;

  const providerItems = report.providers
    .map((item) => ({ ...item, value: item.tokens }))
    .filter((item) => item.value > 0);

  const modelItems = report.models
    .map((item) => ({ ...item, value: showSpend ? item.cost : item.tokens }))
    .filter((item) => item.value > 0);

  const recent = report.recent;
  const recentTotal = report.recentTotal;
  const recentPage = report.recentPage;
  const recentPageSize = report.recentPageSize;
  const pageCount = Math.max(1, Math.ceil(recentTotal / recentPageSize));
  const firstRow = recentTotal === 0 ? 0 : (recentPage - 1) * recentPageSize + 1;
  const lastRow = firstRow === 0 ? 0 : firstRow + recent.length - 1;
  const rangeLabel = report.label;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1 rounded-lg border border-border bg-card p-1">
          {periods.map((option) => (
            <Link
              key={option.id}
              href={option.id === "7d" ? "/usage" : `/usage?range=${option.id}`}
              aria-current={period === option.id ? "page" : undefined}
              className={buttonVariants({
                variant: period === option.id ? "secondary" : "ghost",
                size: "xs",
              })}
            >
              {option.label}
            </Link>
          ))}
        </div>
        <p className="font-mono text-[10px] uppercase tracking-[0.12em] text-muted-foreground">
          {rangeLabel}
        </p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
        <Metric
          label="Requests"
          icon={Activity}
          value={formatNumber(requests)}
          hint={
            requests > 0
              ? `${successRate.toFixed(0)}% success · ${formatLatency(averageLatency)}`
              : "No requests in this period"
          }
        />
        <Metric
          label="Input tokens"
          icon={ArrowDownToLine}
          value={formatNumber(promptTokens)}
          hint="Prompt tokens"
          valueClassName="text-primary"
        />
        <Metric
          label="Output tokens"
          icon={ArrowUpFromLine}
          value={formatNumber(completionTokens)}
          hint="Completion tokens"
          valueClassName="text-[var(--chart-2)]"
        />
        <Metric
          label="Cached tokens"
          icon={Database}
          value={formatNumber(cachedTokens)}
          hint={promptTokens > 0 ? `${cachedShare.toFixed(0)}% of input` : "No input tokens"}
          valueClassName="text-[var(--chart-3)]"
        />
        <Metric
          label="Total tokens"
          icon={Cpu}
          value={formatNumber(totalTokens)}
          hint="Input + output"
        />
        <Metric
          label="Spend"
          icon={Coins}
          value={formatUsd(cost)}
          hint={`${formatUsd(requests > 0 ? cost / requests : 0)} per request`}
          valueClassName="text-[var(--chart-3)]"
        />
      </div>

      <UsageChart data={report.points} rangeLabel={rangeLabel} />

      <div className="grid gap-4 lg:grid-cols-2">
        <BreakdownChart
          title="By provider"
          description="Tokens handled in this period."
          data={providerItems}
          valueLabel="Tokens"
          color="var(--chart-1)"
          format="tokens"
        />
        <BreakdownChart
          title={showSpend ? "Top models by spend" : "Top models by tokens"}
          description={showSpend ? "Successful usage, priced per model." : "No prices recorded yet."}
          data={modelItems}
          valueLabel={showSpend ? "Spend" : "Tokens"}
          color={showSpend ? "var(--chart-3)" : "var(--chart-2)"}
          format={showSpend ? "usd" : "tokens"}
        />
      </div>

      <Card>
        <CardHeader className="border-b">
          <CardTitle className="flex items-center gap-2">
            Request history
            <Badge variant="outline">{formatNumber(recentTotal)}</Badge>
          </CardTitle>
          <CardDescription>Prompt and response text is never stored.</CardDescription>
        </CardHeader>
        <CardContent className="px-0">
          {recent.length === 0 ? (
            <div className="flex flex-col items-center gap-3 px-6 py-14 text-center">
              <span className="flex size-10 items-center justify-center rounded-full bg-secondary">
                <Activity className="size-5 text-muted-foreground" />
              </span>
              <p className="font-medium">No requests in this period</p>
              <p className="text-sm text-muted-foreground">
                Send a request with a client key and it will show up here.
              </p>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Time</TableHead>
                  <TableHead>Requested</TableHead>
                  <TableHead>Answered by</TableHead>
                  <TableHead>Strategy</TableHead>
                  <TableHead className="text-right">Tokens</TableHead>
                  <TableHead className="text-right">Cost</TableHead>
                  <TableHead className="text-right">Latency</TableHead>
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
                    <TableCell className="font-mono text-xs">
                      {row.providerId ? `${row.providerId}/${row.model}` : "—"}
                      {row.fallback === 1 ? (
                        <Badge variant="outline" className="ml-2 text-[10px]">
                          fallback
                        </Badge>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-muted-foreground">{row.strategy || "—"}</TableCell>
                    <TableCell className="text-right tabular-nums">
                      <div>{formatNumber(row.promptTokens + row.completionTokens)}</div>
                      <div className="text-[10px] text-muted-foreground">
                        ↑{formatTokens(row.promptTokens)} ↓{formatTokens(row.completionTokens)}
                      </div>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{formatUsd(row.costUsd)}</TableCell>
                    <TableCell className="text-right tabular-nums text-muted-foreground">
                      {row.latencyMs ? `${formatNumber(row.latencyMs)} ms` : "—"}
                    </TableCell>
                    <TableCell className="text-right">
                      <Badge variant={row.status >= 400 ? "destructive" : "secondary"}>{row.status}</Badge>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
        {recentTotal > 0 ? (
          <CardFooter className="justify-between gap-3">
            <p className="text-xs text-muted-foreground tabular-nums">
              {formatNumber(firstRow)}–{formatNumber(lastRow)} of {formatNumber(recentTotal)}
            </p>
            {pageCount > 1 ? (
              <div className="flex items-center gap-1">
                <PageLink href={usageHref(period, recentPage - 1)} disabled={recentPage <= 1}>
                  <ChevronLeft />
                  Newer
                </PageLink>
                <span className="px-1 font-mono text-[10px] uppercase tracking-[0.12em] text-muted-foreground tabular-nums">
                  {formatNumber(recentPage)} / {formatNumber(pageCount)}
                </span>
                <PageLink href={usageHref(period, recentPage + 1)} disabled={recentPage >= pageCount}>
                  Older
                  <ChevronRight />
                </PageLink>
              </div>
            ) : null}
          </CardFooter>
        ) : null}
      </Card>
    </div>
  );
}

function UsageSkeleton() {
  return (
    <div className="space-y-4">
      <div className="h-8 w-72 animate-pulse rounded-lg bg-secondary" />
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
        {[0, 1, 2, 3, 4, 5].map((index) => (
          <Card key={index}>
            <CardContent className="py-8">
              <div className="h-4 w-24 animate-pulse rounded bg-secondary" />
            </CardContent>
          </Card>
        ))}
      </div>
      <Card>
        <CardContent className="py-10">
          <div className="h-64 animate-pulse rounded-lg bg-secondary/60" />
        </CardContent>
      </Card>
      <div className="grid gap-4 lg:grid-cols-2">
        {[0, 1].map((index) => (
          <Card key={index}>
            <CardContent className="py-10">
              <div className="h-52 animate-pulse rounded-lg bg-secondary/60" />
            </CardContent>
          </Card>
        ))}
      </div>
    </div>
  );
}

export default function UsagePage({
  searchParams,
}: {
  searchParams: Promise<{ range?: string }>;
}) {
  return (
    <Suspense fallback={<UsageSkeleton />}>
      <UsageData searchParams={searchParams} />
    </Suspense>
  );
}
