import { Suspense } from "react";
import { desc } from "drizzle-orm";
import { connection } from "next/server";
import { z } from "zod";
import { KeyRound } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getDb } from "@/src/db";
import { clientKeys, combos, providerConfigs } from "@/src/db/schema";
import { formatDate, formatUsd } from "@/src/lib/format";
import { parseProviderConfig } from "@/src/lib/provider-config";
import { getProviderPreset } from "@/src/lib/provider-presets";
import { requireSession } from "@/src/lib/session";
import type { AllowedModelOption } from "./allowed-models-combobox";
import { CreateKeyDialog } from "./create-key-dialog";
import { EditKeyDialog } from "./edit-key-dialog";
import { RevokeKeyButton } from "./revoke-key-button";

export const metadata = {
  title: "Keys",
};

const allowedModelsSchema = z.array(z.string());

function parseModels(value: string): Array<string> {
  try {
    const parsed = allowedModelsSchema.safeParse(JSON.parse(value));

    return parsed.success ? parsed.data : [];
  } catch {
    return [];
  }
}

async function KeysTable() {
  await connection();
  await requireSession();

  const [rows, modelOptions] = await Promise.all([
    getDb()
      .select({
        id: clientKeys.id,
        name: clientKeys.name,
        prefix: clientKeys.prefix,
        allowedModels: clientKeys.allowedModels,
        monthlyBudgetUsd: clientKeys.monthlyBudgetUsd,
        rpmLimit: clientKeys.rpmLimit,
        tpmLimit: clientKeys.tpmLimit,
        expiresAt: clientKeys.expiresAt,
        revoked: clientKeys.revoked,
      })
      .from(clientKeys)
      .orderBy(desc(clientKeys.createdAt)),
    loadModelOptions(),
  ]);

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle className="flex items-center gap-2">
          <span>Client keys</span>
          <Badge variant="outline">{rows.length}</Badge>
        </CardTitle>
        <CardDescription>Budgets and limits are enforced before each request.</CardDescription>
        <CardAction>
          <CreateKeyDialog modelOptions={modelOptions} />
        </CardAction>
      </CardHeader>
      <CardContent className="px-0">
        {rows.length === 0 ? (
          <div className="flex flex-col items-center gap-3 px-6 py-14 text-center">
            <span className="flex size-10 items-center justify-center rounded-full bg-secondary">
              <KeyRound className="size-5 text-muted-foreground" />
            </span>
            <p className="font-medium">No keys yet</p>
            <p className="text-sm text-muted-foreground">Create the first one above.</p>
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Key</TableHead>
                <TableHead>Models</TableHead>
                <TableHead className="text-right">Budget</TableHead>
                <TableHead className="text-right">RPM / TPM</TableHead>
                <TableHead>Expires</TableHead>
                <TableHead className="text-right">Status</TableHead>
                <TableHead className="text-right">Action</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => {
                const models = parseModels(row.allowedModels);

                return (
                  <TableRow key={row.id}>
                    <TableCell className="font-medium">{row.name || "—"}</TableCell>
                    <TableCell className="font-mono text-xs text-muted-foreground">{row.prefix}</TableCell>
                    <TableCell>
                      {models.length === 0 ? (
                        <span className="text-xs text-muted-foreground">All models</span>
                      ) : (
                        <div className="flex max-w-[220px] flex-wrap gap-1">
                          {models.slice(0, 2).map((model) => (
                            <Badge key={model} variant="secondary" className="font-mono text-[10px]">
                              {model}
                            </Badge>
                          ))}
                          {models.length > 2 ? <Badge variant="outline">+{models.length - 2}</Badge> : null}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="text-right tabular-nums">
                      {row.monthlyBudgetUsd === null || row.monthlyBudgetUsd === undefined
                        ? "—"
                        : formatUsd(row.monthlyBudgetUsd)}
                    </TableCell>
                    <TableCell className="text-right tabular-nums text-muted-foreground">
                      {row.rpmLimit ?? "—"} / {row.tpmLimit ?? "—"}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-muted-foreground">
                      {formatDate(row.expiresAt)}
                    </TableCell>
                    <TableCell className="text-right">
                      <Badge
                        variant={row.revoked ? "destructive" : "secondary"}
                        className={row.revoked ? "" : "border-emerald-500/30 bg-emerald-500/10 text-emerald-600"}
                      >
                        {row.revoked ? "revoked" : "active"}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-1">
                        <EditKeyDialog
                          clientKey={{
                            id: row.id,
                            name: row.name,
                            allowedModels: models,
                            monthlyBudgetUsd: row.monthlyBudgetUsd,
                            rpmLimit: row.rpmLimit,
                            tpmLimit: row.tpmLimit,
                            expiresAt: row.expiresAt,
                          }}
                          modelOptions={modelOptions}
                        />
                        <RevokeKeyButton keyId={row.id} revoked={row.revoked === 1} />
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </CardContent>
    </Card>
  );
}

function TableSkeleton() {
  return (
    <Card>
      <CardHeader className="border-b">
        <div className="h-5 w-32 animate-pulse rounded bg-secondary" />
      </CardHeader>
      <CardContent>
        <div className="h-40 animate-pulse rounded-lg bg-secondary/60" />
      </CardContent>
    </Card>
  );
}

async function loadModelOptions(): Promise<Array<AllowedModelOption>> {
  const db = getDb();

  const [configRows, comboRows] = await Promise.all([
    db
      .select({ providerId: providerConfigs.providerId, config: providerConfigs.config })
      .from(providerConfigs)
      .orderBy(providerConfigs.providerId),
    db.select({ name: combos.name }).from(combos).orderBy(combos.name),
  ]);

  const options: Array<AllowedModelOption> = [];
  const seen = new Set<string>();

  const add = (value: string, hint?: string) => {
    if (!value || seen.has(value)) {
      return;
    }

    seen.add(value);
    options.push({ value, label: value, hint });
  };

  for (const combo of comboRows) {
    add(combo.name, "Combo");
  }

  for (const row of configRows) {
    const config = parseProviderConfig(row.config);
    const preset = getProviderPreset(row.providerId);
    const name = config.displayName || config.alias || preset?.label || row.providerId;
    add(`${row.providerId}/*`, `All ${name} models`);

    const models = (config.models ?? [])
      .filter((model) => !model.kind || model.kind === "llm")
      .sort((a, b) => a.id.localeCompare(b.id));

    for (const model of models) {
      add(`${row.providerId}/${model.id}`, model.name && model.name !== model.id ? model.name : name);
    }
  }

  return options;
}

export default function KeysPage() {
  return (
    <Suspense fallback={<TableSkeleton />}>
      <KeysTable />
    </Suspense>
  );
}
