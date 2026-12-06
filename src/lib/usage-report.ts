import { and, count, desc, gte, lte, sql } from "drizzle-orm";
import { getDb } from "@/src/db";
import type { Db } from "@/src/db";
import { usageEvents } from "@/src/db/schema";
import {
  addDaysToDayKey,
  dayKeysBetween,
  dayLabel,
  hourLabel,
  localDayStart,
  usageDayKey,
} from "./usage-time";

export type UsagePeriod = "today" | "24h" | "7d" | "30d" | "60d" | "all";

export type UsageGranularity = "hour" | "day";

export type UsagePoint = {
  key: string;
  label: string;
  input: number;
  output: number;
  requests: number;
  cost: number;
};

export type UsageBreakdown = {
  name: string;
  requests: number;
  tokens: number;
  cost: number;
};

export type UsageTotals = {
  requests: number;
  prompt: number;
  completion: number;
  cached: number;
  total: number;
  cost: number;
  failed: number;
  successRate: number;
  averageLatency: number;
  cachedShare: number;
};

export type UsageRecentRow = {
  id: string;
  createdAt: number;
  requestedModel: string;
  providerId: string;
  model: string;
  strategy: string;
  status: number;
  promptTokens: number;
  completionTokens: number;
  costUsd: number;
  latencyMs: number;
  fallback: number;
};

export type UsageReport = {
  period: UsagePeriod;
  label: string;
  granularity: UsageGranularity;
  start: number;
  end: number;
  totals: UsageTotals;
  points: Array<UsagePoint>;
  providers: Array<UsageBreakdown>;
  models: Array<UsageBreakdown>;
  recent: Array<UsageRecentRow>;
  recentTotal: number;
  recentPage: number;
  recentPageSize: number;
};

export type UsageRecentOptions = {
  page?: number;
  pageSize?: number;
};

const DEFAULT_RECENT_PAGE_SIZE = 25;
const MAX_RECENT_PAGE_SIZE = 200;

const HOUR_MS = 60 * 60 * 1000;

const PERIOD_LABELS: Record<UsagePeriod, string> = {
  today: "Today",
  "24h": "Last 24 hours",
  "7d": "Last 7 days",
  "30d": "Last 30 days",
  "60d": "Last 60 days",
  all: "All time",
};

const DAY_PERIODS: Record<"7d" | "30d" | "60d", number> = {
  "7d": 7,
  "30d": 30,
  "60d": 60,
};

function clampInteger(value: number | undefined, fallback: number, min: number, max: number): number {
  if (value === undefined || !Number.isFinite(value)) {
    return fallback;
  }

  return Math.min(Math.max(Math.trunc(value), min), max);
}

type Window = {
  start: number;
  granularity: UsageGranularity;
  bucketCount: number;
  dayKeys: Array<string> | null;
};

async function resolveWindow(db: Db, period: UsagePeriod, now: Date): Promise<Window> {
  const end = now.getTime();
  const todayKey = usageDayKey(end);

  if (period === "today") {
    const start = localDayStart(todayKey);

    return {
      start,
      granularity: "hour",
      bucketCount: Math.floor((end - start) / HOUR_MS) + 1,
      dayKeys: null,
    };
  }

  if (period === "24h") {
    const hour = new Date(now);
    hour.setMinutes(0, 0, 0);

    return {
      start: hour.getTime() - 23 * HOUR_MS,
      granularity: "hour",
      bucketCount: 24,
      dayKeys: null,
    };
  }

  if (period === "all") {
    const [earliest] = await db
      .select({ value: sql<number | null>`min(${usageEvents.createdAt})` })
      .from(usageEvents);

    const firstKey =
      earliest?.value === null || earliest?.value === undefined
        ? todayKey
        : usageDayKey(Number(earliest.value));
    const startKey = firstKey > todayKey ? todayKey : firstKey;

    return {
      start: localDayStart(startKey),
      granularity: "day",
      bucketCount: 0,
      dayKeys: dayKeysBetween(startKey, todayKey),
    };
  }

  const startKey = addDaysToDayKey(todayKey, -(DAY_PERIODS[period] - 1));

  return {
    start: localDayStart(startKey),
    granularity: "day",
    bucketCount: 0,
    dayKeys: dayKeysBetween(startKey, todayKey),
  };
}

export async function createUsageReport(
  db: Db,
  period: UsagePeriod,
  now: Date = new Date(),
  recentOptions: UsageRecentOptions = {},
): Promise<UsageReport> {
  const end = now.getTime();
  const window = await resolveWindow(db, period, now);
  const where = and(gte(usageEvents.createdAt, window.start), lte(usageEvents.createdAt, end));

  const [summary] = await db
    .select({
      requests: count(),
      prompt: sql<number>`coalesce(sum(${usageEvents.promptTokens}), 0)`,
      completion: sql<number>`coalesce(sum(${usageEvents.completionTokens}), 0)`,
      cached: sql<number>`coalesce(sum(${usageEvents.cachedTokens}), 0)`,
      cost: sql<number>`coalesce(sum(${usageEvents.costUsd}), 0)`,
      latency: sql<number>`coalesce(sum(${usageEvents.latencyMs}), 0)`,
      failed: sql<number>`coalesce(sum(case when ${usageEvents.status} >= 400 then 1 else 0 end), 0)`,
    })
    .from(usageEvents)
    .where(where);

  const requests = Number(summary?.requests ?? 0);
  const prompt = Number(summary?.prompt ?? 0);
  const completion = Number(summary?.completion ?? 0);
  const cached = Number(summary?.cached ?? 0);
  const cost = Number(summary?.cost ?? 0);
  const failed = Number(summary?.failed ?? 0);
  const latency = Number(summary?.latency ?? 0);
  const total = prompt + completion;

  const totals: UsageTotals = {
    requests,
    prompt,
    completion,
    cached,
    total,
    cost,
    failed,
    successRate: requests > 0 ? ((requests - failed) / requests) * 100 : 0,
    averageLatency: requests > 0 ? latency / requests : 0,
    cachedShare: prompt > 0 ? (cached / prompt) * 100 : 0,
  };

  let points: Array<UsagePoint>;

  if (window.granularity === "hour") {
    const bucket = sql<number>`cast((${usageEvents.createdAt} - ${window.start}) / ${HOUR_MS} as integer)`;

    const rows = await db
      .select({
        bucket,
        input: sql<number>`coalesce(sum(${usageEvents.promptTokens}), 0)`,
        output: sql<number>`coalesce(sum(${usageEvents.completionTokens}), 0)`,
        requests: count(),
        cost: sql<number>`coalesce(sum(${usageEvents.costUsd}), 0)`,
      })
      .from(usageEvents)
      .where(where)
      .groupBy(bucket)
      .orderBy(bucket);

    const byBucket = new Map(rows.map((row) => [Number(row.bucket), row]));
    points = Array.from({ length: window.bucketCount }, (_, index) => {
      const at = window.start + index * HOUR_MS;
      const row = byBucket.get(index);

      return {
        key: String(index),
        label: hourLabel(at),
        input: Number(row?.input ?? 0),
        output: Number(row?.output ?? 0),
        requests: Number(row?.requests ?? 0),
        cost: Number(row?.cost ?? 0),
      };
    });
  } else {
    const bucket = sql<string>`usage_day(${usageEvents.createdAt})`;

    const rows = await db
      .select({
        bucket,
        input: sql<number>`coalesce(sum(${usageEvents.promptTokens}), 0)`,
        output: sql<number>`coalesce(sum(${usageEvents.completionTokens}), 0)`,
        requests: count(),
        cost: sql<number>`coalesce(sum(${usageEvents.costUsd}), 0)`,
      })
      .from(usageEvents)
      .where(where)
      .groupBy(bucket)
      .orderBy(bucket);

    const byKey = new Map(rows.map((row) => [row.bucket, row]));
    points = (window.dayKeys ?? []).map((key) => {
      const row = byKey.get(key);

      return {
        key,
        label: dayLabel(key),
        input: Number(row?.input ?? 0),
        output: Number(row?.output ?? 0),
        requests: Number(row?.requests ?? 0),
        cost: Number(row?.cost ?? 0),
      };
    });
  }

  const providerTokens = sql<number>`coalesce(sum(${usageEvents.promptTokens} + ${usageEvents.completionTokens}), 0)`;

  const providerRows = await db
    .select({
      providerId: usageEvents.providerId,
      requests: count(),
      tokens: providerTokens,
      cost: sql<number>`coalesce(sum(${usageEvents.costUsd}), 0)`,
    })
    .from(usageEvents)
    .where(where)
    .groupBy(usageEvents.providerId)
    .orderBy(desc(providerTokens), desc(sql`coalesce(sum(${usageEvents.costUsd}), 0)`))
    .limit(8);

  const modelRows = await db
    .select({
      providerId: usageEvents.providerId,
      model: usageEvents.model,
      requests: count(),
      tokens: providerTokens,
      cost: sql<number>`coalesce(sum(${usageEvents.costUsd}), 0)`,
    })
    .from(usageEvents)
    .where(where)
    .groupBy(usageEvents.providerId, usageEvents.model)
    .orderBy(
      desc(sql`coalesce(sum(${usageEvents.costUsd}), 0)`),
      desc(providerTokens),
    )
    .limit(6);

  const pageSize = clampInteger(recentOptions.pageSize, DEFAULT_RECENT_PAGE_SIZE, 1, MAX_RECENT_PAGE_SIZE);

  const [recentCount] = await db
    .select({ value: count() })
    .from(usageEvents)
    .where(where);

  const recentTotal = Number(recentCount?.value ?? 0);
  const lastPage = Math.max(1, Math.ceil(recentTotal / pageSize));
  const page = clampInteger(recentOptions.page, 1, 1, lastPage);

  const recentRows = await db
    .select({
      id: usageEvents.id,
      createdAt: usageEvents.createdAt,
      requestedModel: usageEvents.requestedModel,
      providerId: usageEvents.providerId,
      model: usageEvents.model,
      strategy: usageEvents.strategy,
      status: usageEvents.status,
      promptTokens: usageEvents.promptTokens,
      completionTokens: usageEvents.completionTokens,
      costUsd: usageEvents.costUsd,
      latencyMs: usageEvents.latencyMs,
      fallback: usageEvents.fallback,
    })
    .from(usageEvents)
    .where(where)
    .orderBy(desc(usageEvents.createdAt))
    .limit(pageSize)
    .offset((page - 1) * pageSize);

  return {
    period,
    label: PERIOD_LABELS[period],
    granularity: window.granularity,
    start: window.start,
    end,
    totals,
    points,
    providers: providerRows.map((row) => ({
      name: row.providerId || "unknown",
      requests: Number(row.requests),
      tokens: Number(row.tokens),
      cost: Number(row.cost),
    })),
    models: modelRows.map((row) => ({
      name: row.model || row.providerId || "unknown",
      requests: Number(row.requests),
      tokens: Number(row.tokens),
      cost: Number(row.cost),
    })),
    recent: recentRows,
    recentTotal,
    recentPage: page,
    recentPageSize: pageSize,
  };
}

export async function getUsageReport(
  period: UsagePeriod,
  recent?: UsageRecentOptions,
): Promise<UsageReport> {
  return createUsageReport(getDb(), period, new Date(), recent);
}


export type DayHealthStatus = "up" | "degraded" | "down" | "none";

export type UsageHealthDay = {
  key: string;
  label: string;
  requests: number;
  failed: number;
  status: DayHealthStatus;
};

export type UsageHealth = {
  days: Array<UsageHealthDay>;
  requests: number;
  failed: number;
  uptime: number;
  current: DayHealthStatus;
};

export function dayHealthStatus(requests: number, failed: number): DayHealthStatus {
  if (requests === 0) {return "none";}
  if (failed === 0) {return "up";}
  if (failed / requests >= 0.5) {return "down";}
  return "degraded";
}

export function currentHealthStatus(days: Array<UsageHealthDay>): DayHealthStatus {
  for (let index = days.length - 1; index >= 0; index -= 1) {
    const day = days[index];

    if (day.requests > 0) {return day.status;}
  }

  return "none";
}

export async function createUsageHealth(
  db: Db,
  dayCount: number,
  now: Date = new Date(),
): Promise<UsageHealth> {
  const end = now.getTime();
  const todayKey = usageDayKey(end);
  const startKey = addDaysToDayKey(todayKey, -(dayCount - 1));
  const dayKeys = dayKeysBetween(startKey, todayKey);
  const where = and(gte(usageEvents.createdAt, localDayStart(startKey)), lte(usageEvents.createdAt, end));
  const bucket = sql<string>`usage_day(${usageEvents.createdAt})`;

  const rows = await db
    .select({
      bucket,
      requests: count(),
      failed: sql<number>`coalesce(sum(case when ${usageEvents.status} >= 400 then 1 else 0 end), 0)`,
    })
    .from(usageEvents)
    .where(where)
    .groupBy(bucket);

  const byKey = new Map(rows.map((row) => [row.bucket, row]));
  const days = dayKeys.map((key) => {
    const row = byKey.get(key);
    const requests = Number(row?.requests ?? 0);
    const failed = Number(row?.failed ?? 0);

    return {
      key,
      label: dayLabel(key),
      requests,
      failed,
      status: dayHealthStatus(requests, failed),
    };
  });
  const totalRequests = days.reduce((sum, day) => sum + day.requests, 0);
  const totalFailed = days.reduce((sum, day) => sum + day.failed, 0);

  return {
    days,
    requests: totalRequests,
    failed: totalFailed,
    uptime: totalRequests > 0 ? ((totalRequests - totalFailed) / totalRequests) * 100 : 0,
    current: currentHealthStatus(days),
  };
}

export async function getUsageHealth(dayCount: number): Promise<UsageHealth> {
  return createUsageHealth(getDb(), dayCount, new Date());
}
