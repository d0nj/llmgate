"use client";

import { useState } from "react";
import { Area, AreaChart, CartesianGrid, XAxis, YAxis } from "recharts";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ChartContainer, ChartLegend, ChartLegendContent, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import type { ChartConfig } from "@/components/ui/chart";
import { formatNumber, formatTokens, formatUsd } from "@/src/lib/format";
import type { UsagePoint } from "@/src/lib/usage-report";

const chartConfig = {
  input: { label: "Input", color: "var(--chart-1)" },
  output: { label: "Output", color: "var(--chart-2)" },
  requests: { label: "Requests", color: "var(--chart-1)" },
  cost: { label: "Spend", color: "var(--chart-3)" },
} satisfies ChartConfig;

function isChartSeries(name: string): name is keyof typeof chartConfig {
  return name in chartConfig;
}

function seriesLabel(name: string): string {
  return isChartSeries(name) ? (chartConfig[name].label ?? name) : name;
}

type Metric = "tokens" | "requests" | "cost";

const metrics: Array<{ id: Metric; label: string }> = [
  { id: "tokens", label: "Tokens" },
  { id: "requests", label: "Requests" },
  { id: "cost", label: "Spend" },
];

function formatMetric(metric: Metric, value: number): string {
  if (metric === "cost") {return formatUsd(value);}

  if (metric === "requests") {return formatNumber(value);}

  return formatTokens(value);
}

export function UsageChart({ data, rangeLabel }: { data: Array<UsagePoint>; rangeLabel: string }) {
  const [metric, setMetric] = useState<Metric>("tokens");

  const hasUsage = data.some(
    (point) => point.input + point.output + point.requests + point.cost > 0,
  );

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle>Usage</CardTitle>
        <CardDescription>{rangeLabel}, local time.</CardDescription>
        <CardAction>
          <div className="flex items-center gap-1 rounded-lg border border-border bg-secondary/30 p-1">
            {metrics.map((item) => (
              <Button
                key={item.id}
                type="button"
                size="xs"
                variant={metric === item.id ? "secondary" : "ghost"}
                onClick={() => setMetric(item.id)}
                aria-pressed={metric === item.id}
              >
                {item.label}
              </Button>
            ))}
          </div>
        </CardAction>
      </CardHeader>
      <CardContent>
        {hasUsage ? (
          <ChartContainer config={chartConfig} className="aspect-auto h-[280px] w-full">
            <AreaChart
              key={metric}
              data={data}
              margin={{ left: 0, right: 8, top: 8, bottom: 0 }}
            >
              <defs>
                <linearGradient id="fill-input" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="5%" stopColor="var(--color-input)" stopOpacity={0.28} />
                  <stop offset="95%" stopColor="var(--color-input)" stopOpacity={0.02} />
                </linearGradient>
                <linearGradient id="fill-output" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="5%" stopColor="var(--color-output)" stopOpacity={0.28} />
                  <stop offset="95%" stopColor="var(--color-output)" stopOpacity={0.02} />
                </linearGradient>
                <linearGradient id="fill-metric" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="5%" stopColor={`var(--color-${metric})`} stopOpacity={0.28} />
                  <stop offset="95%" stopColor={`var(--color-${metric})`} stopOpacity={0.02} />
                </linearGradient>
              </defs>
              <CartesianGrid vertical={false} strokeDasharray="3 3" />
              <XAxis
                dataKey="label"
                tickLine={false}
                axisLine={false}
                tickMargin={8}
                minTickGap={24}
              />
              <YAxis
                tickLine={false}
                axisLine={false}
                width={48}
                tickFormatter={(value) => formatMetric(metric, Number(value))}
              />
              <ChartTooltip
                cursor={false}
                content={
                  <ChartTooltipContent
                    indicator="dot"
                    formatter={(value, name) => (
                      <div className="flex w-full items-center justify-between gap-3">
                        <span className="text-muted-foreground">{seriesLabel(String(name))}</span>
                        <span className="font-mono tabular-nums">
                          {formatMetric(metric, Number(value))}
                        </span>
                      </div>
                    )}
                  />
                }
              />
              {metric === "tokens" ? (
                <>
                  <ChartLegend content={<ChartLegendContent />} />
                  <Area
                    type="monotone"
                    dataKey="input"
                    stackId="tokens"
                    stroke="var(--color-input)"
                    strokeWidth={2}
                    fill="url(#fill-input)"
                  />
                  <Area
                    type="monotone"
                    dataKey="output"
                    stackId="tokens"
                    stroke="var(--color-output)"
                    strokeWidth={2}
                    fill="url(#fill-output)"
                  />
                </>
              ) : (
                <Area
                  type="monotone"
                  dataKey={metric}
                  stroke={`var(--color-${metric})`}
                  strokeWidth={2}
                  fill="url(#fill-metric)"
                />
              )}
            </AreaChart>
          </ChartContainer>
        ) : (
          <div className="flex h-[280px] items-center justify-center rounded-lg border border-dashed border-border text-sm text-muted-foreground">
            No usage in this period.
          </div>
        )}
      </CardContent>
    </Card>
  );
}
