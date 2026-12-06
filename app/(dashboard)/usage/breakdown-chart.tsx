"use client";

import { Bar, BarChart, XAxis, YAxis } from "recharts";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ChartContainer, ChartTooltip, ChartTooltipContent } from "@/components/ui/chart";
import type { ChartConfig } from "@/components/ui/chart";
import { formatTokens, formatUsd } from "@/src/lib/format";

type BreakdownItem = {
  name: string;
  value: number;
  requests: number;
  cost: number;
};

export function BreakdownChart({
  title,
  description,
  data,
  valueLabel,
  color,
  format,
}: {
  title: string;
  description: string;
  data: Array<BreakdownItem>;
  valueLabel: string;
  color: string;
  format: "usd" | "tokens";
}) {
  const formatValue = format === "usd" ? formatUsd : formatTokens;

  const chartConfig = {
    value: { label: valueLabel, color },
  } satisfies ChartConfig;

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent>
        {data.length === 0 ? (
          <div className="flex h-[220px] items-center justify-center rounded-lg border border-dashed border-border text-sm text-muted-foreground">
            No usage in this period.
          </div>
        ) : (
          <ChartContainer config={chartConfig} className="aspect-auto h-[220px] w-full">
            <BarChart
              data={data}
              layout="vertical"
              margin={{ left: 0, right: 8, top: 4, bottom: 0 }}
            >
              <XAxis type="number" hide />
              <YAxis
                type="category"
                dataKey="name"
                width={140}
                tickLine={false}
                axisLine={false}
                tickFormatter={(value) => {
                  const text = String(value);

                  return text.length > 19 ? `${text.slice(0, 18)}…` : text;
                }}
              />
              <ChartTooltip
                cursor={false}
                content={
                  <ChartTooltipContent
                    indicator="line"
                    formatter={(value, name) => (
                      <div className="flex w-full items-center justify-between gap-3">
                        <span className="text-muted-foreground">{name}</span>
                        <span className="font-mono tabular-nums">{formatValue(Number(value))}</span>
                      </div>
                    )}
                  />
                }
              />
              <Bar dataKey="value" fill="var(--color-value)" radius={[0, 4, 4, 0]} barSize={16} />
            </BarChart>
          </ChartContainer>
        )}
      </CardContent>
    </Card>
  );
}
