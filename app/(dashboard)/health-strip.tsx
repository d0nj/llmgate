"use client";

import { useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { Badge } from "@/components/ui/badge";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { formatNumber } from "@/src/lib/format";
import type { DayHealthStatus, UsageHealth, UsageHealthDay } from "@/src/lib/usage-report";
import { cn } from "@/lib/utils";

const STATUS_COLOR: Record<DayHealthStatus, string> = {
  up: "bg-success",
  degraded: "bg-warning",
  down: "bg-destructive",
  none: "bg-border",
};

const STATUS_LABEL: Record<DayHealthStatus, string> = {
  up: "Operational",
  degraded: "Degraded",
  down: "Failing",
  none: "No traffic",
};

const LEGEND: Array<{ status: DayHealthStatus; label: string }> = [
  { status: "up", label: "Operational" },
  { status: "degraded", label: "Degraded" },
  { status: "down", label: "Failing" },
];

function dayDetails(day: UsageHealthDay): string {
  if (day.requests === 0) {return `${day.label} · no requests`;}
  if (day.failed === 0) {return `${day.label} · ${formatNumber(day.requests)} requests · all succeeded`;}
  const success = Number((((day.requests - day.failed) / day.requests) * 100).toFixed(2));

  return `${day.label} · ${formatNumber(day.requests)} requests · ${formatNumber(day.failed)} failed · ${success}% success`;
}

export function HealthStrip({ health }: { health: UsageHealth }) {
  const days = health.days;
  const [active, setActive] = useState(days.length - 1);
  const barRefs = useRef<Array<HTMLButtonElement | null>>([]);

  if (days.length === 0) {return null;}

  const activeDay = days[Math.min(active, days.length - 1)];

  function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") {return;}
    event.preventDefault();
    const delta = event.key === "ArrowLeft" ? -1 : 1;
    const next = Math.min(Math.max(active + delta, 0), days.length - 1);
    setActive(next);
    barRefs.current[next]?.focus();
  }

  const uptime =
    health.requests > 0 ? `${Number(health.uptime.toFixed(2))}% uptime · ${days.length}d` : "No requests in range";

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle className="flex items-center gap-2">
          Request health
          <Badge variant="outline" className="gap-1.5">
            <span className={cn("size-2 rounded-full", STATUS_COLOR[health.current])} />
            {STATUS_LABEL[health.current]}
          </Badge>
        </CardTitle>
        <CardDescription>Request success per day, local time.</CardDescription>
        <CardAction>
          <span className="text-sm font-medium tabular-nums">{uptime}</span>
        </CardAction>
      </CardHeader>
      <CardContent>
        <div className="space-y-3">
          <div
            role="group"
            aria-label="Request health by day"
            className="flex h-8 items-end gap-px"
            onKeyDown={handleKeyDown}
          >
            {days.map((day, index) => (
              <button
                key={day.key}
                type="button"
                ref={(element) => {barRefs.current[index] = element;}}
                tabIndex={index === active ? 0 : -1}
                aria-label={dayDetails(day)}
                onMouseEnter={() => {setActive(index);}}
                onFocus={() => {setActive(index);}}
                className={cn(
                  "h-6 min-w-[3px] flex-1 rounded-sm transition-[height] duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1",
                  STATUS_COLOR[day.status],
                  index === active && "h-8",
                )}
              />
            ))}
          </div>
          <div className="flex items-center justify-between gap-3">
            <p aria-live="polite" className="truncate text-xs text-muted-foreground">
              {activeDay ? dayDetails(activeDay) : ""}
            </p>
            <div className="hidden shrink-0 items-center gap-3 text-[10px] text-muted-foreground sm:flex">
              {LEGEND.map((item) => (
                <span key={item.status} className="flex items-center gap-1.5">
                  <span className={cn("size-1.5 rounded-full", STATUS_COLOR[item.status])} />
                  {item.label}
                </span>
              ))}
            </div>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
