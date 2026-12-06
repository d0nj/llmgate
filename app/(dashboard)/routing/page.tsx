import { Suspense } from "react";
import { connection } from "next/server";
import { GitBranch } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { getDb } from "@/src/db";
import { comboModels, combos, providerConfigs } from "@/src/db/schema";
import { parseProviderConfig } from "@/src/lib/provider-config";
import { requireSession } from "@/src/lib/session";
import type { ComboInitial, ComboModelOption } from "./combo-form";
import { comboConfigSchema } from "./combo-config";
import type { ComboConfig } from "./combo-config";
import { CreateComboDialog } from "./create-combo-dialog";
import { DeleteComboButton } from "./delete-combo-button";
import { EditComboDialog } from "./edit-combo-dialog";

export const metadata = {
  title: "Routing",
};

function parseComboConfig(value: string): ComboConfig {
  try {
    const parsed = comboConfigSchema.safeParse(JSON.parse(value));

    return parsed.success ? parsed.data : {};
  } catch {
    return {};
  }
}

async function RoutingData() {
  await connection();
  await requireSession();
  const db = getDb();

  const [comboRows, memberRows, providerRows] = await Promise.all([
    db.select().from(combos).orderBy(combos.name),
    db.select().from(comboModels).orderBy(comboModels.comboName, comboModels.position),
    db.select().from(providerConfigs).orderBy(providerConfigs.providerId),
  ]);

  const members = new Map<string, Array<string>>();

  for (const member of memberRows) {
    members.set(member.comboName, [...(members.get(member.comboName) ?? []), member.model]);
  }

  const providerHints = new Map<string, string>();

  for (const row of providerRows) {
    const config = parseProviderConfig(row.config);
    const providerName = config.displayName || config.alias || row.providerId;

    for (const model of config.models ?? []) {
      const value = `${row.providerId}/${model.id}`;

      if (!providerHints.has(value)) {
        providerHints.set(value, providerName);
      }
    }
  }

  const modelOptions: Array<ComboModelOption> = [...providerHints].map(([value, hint]) => ({
    value,
    hint,
  }));

  return (
    <section className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <h2 className="flex items-center gap-2 text-base font-semibold tracking-tight">
          Combos
          <Badge variant="outline">{comboRows.length}</Badge>
        </h2>
        <CreateComboDialog modelOptions={modelOptions} />
      </div>

      {comboRows.length === 0 ? (
        <Card>
          <CardContent className="flex flex-col items-center gap-3 py-14 text-center">
            <span className="flex size-10 items-center justify-center rounded-full bg-secondary">
              <GitBranch className="size-5 text-muted-foreground" />
            </span>
            <p className="font-medium">No combos yet</p>
            <p className="text-sm text-muted-foreground">Create one above.</p>
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {comboRows.map((combo) => {
            const config = parseComboConfig(combo.config);
            const comboMembers = members.get(combo.name) ?? [];

            const configEntries = Object.entries(config).filter(
              ([, value]) =>
                value !== "" &&
                value !== null &&
                value !== undefined &&
                !(Array.isArray(value) && value.length === 0),
            );

            const initial: ComboInitial = {
              name: combo.name,
              strategy: combo.strategy,
              models: comboMembers,
              config,
            };

            return (
              <Card key={combo.name}>
                <CardHeader>
                  <CardTitle className="flex items-center justify-between gap-2">
                    <span className="truncate">{combo.name}</span>
                    <Badge variant="outline">
                      {combo.strategy === "quality" ? "intelligence" : combo.strategy}
                    </Badge>
                  </CardTitle>
                  <CardDescription>
                    {comboMembers.length} model{comboMembers.length === 1 ? "" : "s"}
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-3">
                  {comboMembers.length > 0 ? (
                    <ol className="space-y-1">
                      {comboMembers.map((model, index) => (
                        <li key={model} className="flex gap-2 font-mono text-[11px]">
                          <span className="w-4 shrink-0 text-right text-muted-foreground">
                            {index + 1}
                          </span>
                          <span className="min-w-0 truncate">{model}</span>
                        </li>
                      ))}
                    </ol>
                  ) : null}
                  {configEntries.length > 0 ? (
                    <div className="flex flex-wrap gap-x-3 gap-y-1 rounded-lg border border-border bg-secondary/40 px-3 py-2 text-xs text-muted-foreground">
                      {configEntries.map(([key, value]) => (
                        <span key={key}>
                          {key}: <span className="text-foreground">{String(value)}</span>
                        </span>
                      ))}
                    </div>
                  ) : null}
                  <div className="flex items-center justify-between gap-2">
                    <EditComboDialog initial={initial} modelOptions={modelOptions} />
                    <DeleteComboButton name={combo.name} />
                  </div>
                </CardContent>
              </Card>
            );
          })}
        </div>
      )}
    </section>
  );
}

function RoutingSkeleton() {
  return (
    <section className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <div className="h-5 w-24 animate-pulse rounded bg-secondary" />
        <div className="h-7 w-28 animate-pulse rounded-md bg-secondary/60" />
      </div>
      <div className="grid gap-4 md:grid-cols-2">
        {Array.from({ length: 2 }).map((_, index) => (
          <Card key={index}>
            <CardContent className="py-10">
              <div className="h-32 animate-pulse rounded-lg bg-secondary/60" />
            </CardContent>
          </Card>
        ))}
      </div>
    </section>
  );
}

export default function RoutingPage() {
  return (
    <div className="space-y-6">
      <p className="max-w-2xl text-sm text-muted-foreground">
        Combos are virtual model IDs. Ordered, round-robin, cheapest, intelligence, fastest and custom
        strategies fail over through the list. Edit a combo to reorder its models.
      </p>
      <Suspense fallback={<RoutingSkeleton />}>
        <RoutingData />
      </Suspense>
    </div>
  );
}
