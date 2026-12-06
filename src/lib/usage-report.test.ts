import { resolve } from "node:path";
import { migrate } from "drizzle-orm/better-sqlite3/migrator";
import { describe, expect, it } from "vitest";
import { createDb } from "@/src/db";
import type { Db } from "@/src/db";
import { usageEvents } from "@/src/db/schema";
import { createUsageHealth, createUsageReport, dayHealthStatus } from "@/src/lib/usage-report";
import { usageDayKey } from "@/src/lib/usage-time";

const HOUR_MS = 60 * 60 * 1000;

type EventInput = typeof usageEvents.$inferInsert;

function setup(): Db {
  const db = createDb(":memory:");
  migrate(db, { migrationsFolder: resolve("drizzle") });

  return db;
}

let sequence = 0;

function event(overrides: Partial<EventInput> & { createdAt: number }): EventInput {
  sequence += 1;

  return {
    id: `event-${sequence}`,
    providerId: "openai",
    model: "gpt-4o",
    requestedModel: "openai/gpt-4o",
    strategy: "direct",
    status: 200,
    promptTokens: 10,
    completionTokens: 5,
    cachedTokens: 0,
    costUsd: 0,
    latencyMs: 100,
    fallback: 0,
    ...overrides,
  };
}

function insert(db: Db, ...events: Array<EventInput>) {
  for (const value of events) {
    db.insert(usageEvents).values(value).run();
  }
}

describe("createUsageReport", () => {
  it("produces calendar days across the US fall-back", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);
    insert(
      db,
      event({ createdAt: new Date(2026, 10, 1, 0, 30, 0).getTime() }),
      event({ createdAt: new Date(2026, 10, 1, 23, 30, 0).getTime() }),
    );

    const report = await createUsageReport(db, "7d", now);
    const keys = report.points.map((point) => point.key);

    expect(keys).toEqual([
      "2026-10-30",
      "2026-10-31",
      "2026-11-01",
      "2026-11-02",
      "2026-11-03",
      "2026-11-04",
      "2026-11-05",
    ]);
    expect(new Set(keys).size).toBe(7);
    expect(report.points.find((point) => point.key === "2026-11-01")?.requests).toBe(2);
    expect(report.granularity).toBe("day");
  });

  it("produces 24 unique elapsed-hour buckets across the US fall-back", async () => {
    const db = setup();
    const now = new Date(2026, 10, 1, 12, 0, 0);
    const start = new Date(now.getTime() - 23 * HOUR_MS);
    insert(
      db,
      event({ createdAt: start.getTime() + 2.5 * HOUR_MS }),
      event({ createdAt: now.getTime() - 30 * 60 * 1000 }),
    );

    const report = await createUsageReport(db, "24h", now);
    const keys = report.points.map((point) => point.key);

    expect(report.points).toHaveLength(24);
    expect(new Set(keys).size).toBe(24);
    expect(report.points[2].requests).toBe(1);
    expect(report.points[22].requests).toBe(1);
    expect(report.points[23].requests).toBe(0);
    expect(report.start).toBe(start.getTime());
    expect(report.granularity).toBe("hour");
  });

  it("skips the missing local hour across the US spring-forward", async () => {
    const db = setup();
    const now = new Date(2026, 2, 8, 12, 0, 0);

    const report = await createUsageReport(db, "24h", now);

    expect(report.points).toHaveLength(24);
    expect(new Set(report.points.map((point) => point.key)).size).toBe(24);
    expect(report.points.map((point) => point.label)).toEqual([
      "12:00",
      "13:00",
      "14:00",
      "15:00",
      "16:00",
      "17:00",
      "18:00",
      "19:00",
      "20:00",
      "21:00",
      "22:00",
      "23:00",
      "00:00",
      "01:00",
      "03:00",
      "04:00",
      "05:00",
      "06:00",
      "07:00",
      "08:00",
      "09:00",
      "10:00",
      "11:00",
      "12:00",
    ]);
    expect(report.start + 23 * HOUR_MS).toBe(now.getTime());
    expect(report.points.at(-1)?.label).toBe("12:00");
    expect(report.granularity).toBe("hour");
  });

  it("aggregates totals, breakdowns and recent rows", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);
    insert(
      db,
      event({
        createdAt: now.getTime() - 60 * 60 * 1000,
        providerId: "openai",
        model: "gpt-4o",
        requestedModel: "openai/gpt-4o",
        strategy: "direct",
        status: 200,
        promptTokens: 100,
        completionTokens: 50,
        cachedTokens: 20,
        costUsd: 0.5,
        latencyMs: 100,
      }),
      event({
        createdAt: now.getTime() - 2 * 60 * 60 * 1000,
        providerId: "anthropic",
        model: "claude",
        requestedModel: "anthropic/claude",
        strategy: "combo",
        status: 500,
        promptTokens: 200,
        completionTokens: 100,
        cachedTokens: 0,
        costUsd: 1.5,
        latencyMs: 300,
        fallback: 1,
      }),
      event({
        createdAt: new Date(2026, 9, 28, 12, 0, 0).getTime(),
        promptTokens: 999,
        completionTokens: 999,
        costUsd: 9,
      }),
    );

    const report = await createUsageReport(db, "7d", now);

    expect(report.totals).toEqual({
      requests: 2,
      prompt: 300,
      completion: 150,
      cached: 20,
      total: 450,
      cost: 2,
      failed: 1,
      successRate: 50,
      averageLatency: 200,
      cachedShare: (20 / 300) * 100,
    });
    expect(report.providers).toEqual([
      { name: "anthropic", requests: 1, tokens: 300, cost: 1.5 },
      { name: "openai", requests: 1, tokens: 150, cost: 0.5 },
    ]);
    expect(report.models).toEqual([
      { name: "claude", requests: 1, tokens: 300, cost: 1.5 },
      { name: "gpt-4o", requests: 1, tokens: 150, cost: 0.5 },
    ]);
    expect(report.recent).toHaveLength(2);
    expect(report.recent[0]).toMatchObject({
      providerId: "openai",
      model: "gpt-4o",
      status: 200,
      promptTokens: 100,
      completionTokens: 50,
      costUsd: 0.5,
      latencyMs: 100,
      fallback: 0,
    });
    expect(report.recent[1]).toMatchObject({
      providerId: "anthropic",
      fallback: 1,
    });
  });

  it("paginates recent rows and clamps the page", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);

    insert(
      db,
      ...Array.from({ length: 5 }, (_, index) =>
        event({
          createdAt: now.getTime() - index * 60 * 1000,
          requestedModel: `model-${index}`,
        }),
      ),
    );

    const first = await createUsageReport(db, "7d", now, { page: 1, pageSize: 2 });

    expect(first.recentTotal).toBe(5);
    expect(first.recentPage).toBe(1);
    expect(first.recentPageSize).toBe(2);
    expect(first.recent.map((row) => row.requestedModel)).toEqual(["model-0", "model-1"]);

    const last = await createUsageReport(db, "7d", now, { page: 3, pageSize: 2 });

    expect(last.recent.map((row) => row.requestedModel)).toEqual(["model-4"]);

    const clamped = await createUsageReport(db, "7d", now, { page: 99, pageSize: 2 });

    expect(clamped.recentPage).toBe(3);
    expect(clamped.recent.map((row) => row.requestedModel)).toEqual(["model-4"]);
  });

  it("starts all-time at the earliest usage day", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);
    const earliest = new Date(2026, 9, 26, 9, 0, 0);
    insert(
      db,
      event({ createdAt: earliest.getTime() }),
      event({ createdAt: new Date(2026, 10, 2, 9, 0, 0).getTime() }),
    );

    const report = await createUsageReport(db, "all", now);

    expect(report.points).toHaveLength(11);
    expect(report.points[0].key).toBe("2026-10-26");
    expect(report.points[10].key).toBe("2026-11-05");
    expect(report.start).toBe(new Date(2026, 9, 26).getTime());
    expect(report.totals.requests).toBe(2);
  });

  it("returns one current-day bucket for an empty database", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);

    const report = await createUsageReport(db, "all", now);

    expect(report.points).toHaveLength(1);
    expect(report.points[0].key).toBe(usageDayKey(now.getTime()));
    expect(report.points[0].requests).toBe(0);
    expect(report.totals.requests).toBe(0);
    expect(report.providers).toEqual([]);
    expect(report.models).toEqual([]);
    expect(report.recent).toEqual([]);
  });

  it("stops today at the current hour", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 15, 30, 0);

    const report = await createUsageReport(db, "today", now);

    expect(report.points).toHaveLength(16);
    expect(report.points.at(-1)?.key).toBe("15");
    expect(new Set(report.points.map((point) => point.key)).size).toBe(16);
  });
});


describe("createUsageHealth", () => {
  it("fills every day and counts failures per day", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);
    insert(
      db,
      event({ createdAt: new Date(2026, 10, 5, 9, 0, 0).getTime() }),
      event({ createdAt: new Date(2026, 10, 5, 10, 0, 0).getTime(), status: 500 }),
      event({ createdAt: new Date(2026, 10, 5, 11, 0, 0).getTime() }),
      event({ createdAt: new Date(2026, 10, 4, 9, 0, 0).getTime() }),
      event({ createdAt: new Date(2026, 9, 5, 9, 0, 0).getTime(), status: 429 }),
    );

    const health = await createUsageHealth(db, 30, now);

    expect(health.days).toHaveLength(30);
    expect(health.days[0].key).toBe("2026-10-07");
    expect(health.days.at(-1)?.key).toBe("2026-11-05");
    expect(health.days.at(-1)?.requests).toBe(3);
    expect(health.days.at(-1)?.failed).toBe(1);
    expect(health.days.at(-1)?.status).toBe("degraded");
    expect(health.days.find((day) => day.key === "2026-11-04")?.status).toBe("up");
    expect(health.requests).toBe(4);
    expect(health.failed).toBe(1);
    expect(health.uptime).toBeCloseTo(75);
    expect(health.current).toBe("degraded");
  });

  it("classifies day health thresholds", () => {
    expect(dayHealthStatus(0, 0)).toBe("none");
    expect(dayHealthStatus(10, 0)).toBe("up");
    expect(dayHealthStatus(10, 4)).toBe("degraded");
    expect(dayHealthStatus(10, 5)).toBe("down");
    expect(dayHealthStatus(1, 1)).toBe("down");
  });

  it("reports no traffic for an empty window", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);

    const health = await createUsageHealth(db, 60, now);

    expect(health.days).toHaveLength(60);
    expect(health.requests).toBe(0);
    expect(health.uptime).toBe(0);
    expect(health.current).toBe("none");
    expect(health.days.every((day) => day.status === "none")).toBe(true);
  });

  it("falls back to the most recent day with traffic", async () => {
    const db = setup();
    const now = new Date(2026, 10, 5, 12, 0, 0);
    insert(
      db,
      event({ createdAt: new Date(2026, 10, 4, 9, 0, 0).getTime(), status: 503 }),
    );

    const health = await createUsageHealth(db, 7, now);

    expect(health.current).toBe("down");
    expect(health.days.at(-1)?.status).toBe("none");
  });
});
