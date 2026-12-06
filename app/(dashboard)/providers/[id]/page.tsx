import { Suspense } from "react";
import Link from "next/link";
import { notFound } from "next/navigation";
import { connection } from "next/server";
import { ArrowLeft, ArrowUpRight, KeyRound, Lock } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ProviderLogo } from "@/components/provider-logo";
import { cn } from "@/lib/utils";
import { providerIcons } from "@/src/lib/provider-icons";
import { formatNumber, formatTime, formatTokens, formatUsd } from "@/src/lib/format";
import type { ProviderConfigModel } from "@/src/lib/provider-config";
import { getProviderPreset } from "@/src/lib/provider-presets";
import { getProviderView } from "@/src/lib/provider-view";
import { hasSession, requireSession } from "@/src/lib/session";
import { addProviderKey, connectProvider } from "@/src/lib/actions";
import { ConnectionDialog } from "./connection-dialog";
import { CopyModelId } from "./copy-model-id";
import { DeleteKeyForm } from "./delete-key-form";
import { DeleteProviderForm } from "./delete-provider-form";
import { EditModelDialog } from "./edit-model-dialog";
import { SyncModelsButton } from "./sync-models-button";
import { providerStatus } from "../provider-status";

export async function generateMetadata({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  await connection();

  if (!(await hasSession())) {return { title: "Provider" };}

  const view = await getProviderView(id);

  if (!view) {notFound();}

  return { title: view.name };
}

function ModelCard({
  providerId,
  model,
  readOnly,
}: {
  providerId: string;
  model: ProviderConfigModel;
  readOnly: boolean;
}) {
  const priced =
    (model.inputPrice !== null && model.inputPrice !== undefined) ||
    (model.outputPrice !== null && model.outputPrice !== undefined);

  return (
    <div className="flex min-w-0 items-center justify-between gap-2 rounded-lg border border-border px-3 py-2">
      <div className="min-w-0">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate font-mono text-xs">{model.id}</span>
          <CopyModelId id={`${providerId}/${model.id}`} />
          {model.manualOverride ? (
            <Lock className="size-3 shrink-0 text-muted-foreground" aria-label="Manual values" />
          ) : null}
        </div>
        <p className="text-[11px] leading-snug text-muted-foreground">
          {model.contextWindow ? `${formatTokens(model.contextWindow)} context` : "Context unknown"}
          {model.maxOutputTokens ? ` · ${formatTokens(model.maxOutputTokens)} out` : ""}
          {model.intelligenceIndex ? ` · AA ${model.intelligenceIndex.toFixed(1)}` : ""}
          {model.speed ? ` · ${formatNumber(model.speed)} tok/s` : ""}
        </p>
      </div>
      <div className="flex shrink-0 items-center gap-1">
        <span className="text-right text-[11px] tabular-nums text-muted-foreground">
          {priced ? `${formatUsd(model.inputPrice ?? 0)} / ${formatUsd(model.outputPrice ?? 0)}` : "—"}
        </span>
        {readOnly ? (
          <Badge variant="secondary" className="text-[10px]">
            Preset
          </Badge>
        ) : (
          <EditModelDialog providerId={providerId} model={model} />
        )}
      </div>
    </div>
  );
}

async function ProviderDetail({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  await connection();
  await requireSession();

  const view = await getProviderView(id);

  if (!view) {notFound();}

  const preset = getProviderPreset(view.id);
  const icon = providerIcons.get(view.id);
  const status = providerStatus[view.status];

  return (
    <div className="space-y-6">
      <Link
        href="/providers"
        className="inline-flex items-center gap-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground"
      >
        <ArrowLeft className="size-3.5" />
        Providers
      </Link>

      <div className="flex flex-wrap items-start gap-4">
        <ProviderLogo
          name={view.name}
          color={view.color}
          src={icon?.src}
          tint={icon?.tint}
          size={52}
        />
        <div className="min-w-0 flex-1">
          <h1 className="font-heading text-2xl font-medium tracking-tight">{view.name}</h1>
          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            <span className="truncate font-mono">{view.baseUrl}</span>
            {view.connected ? (
              <span className="flex items-center gap-1.5">
                <span className={cn("size-1.5 rounded-full", status.dot)} />
                {status.label}
              </span>
            ) : null}
          </div>
        </div>
        <div className="flex items-center gap-1">
          {preset?.apiKeyUrl ? (
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={<a href={preset.apiKeyUrl} target="_blank" rel="noreferrer" />}
            >
              Get API key
              <ArrowUpRight className="size-3.5" />
            </Button>
          ) : null}
          {view.connected ? <DeleteProviderForm providerId={view.id} name={view.name} /> : null}
        </div>
      </div>

      <Card>
        <CardHeader className="border-b">
          <CardTitle className="flex items-center gap-2">
            Connections
            <Badge variant="outline">{view.keyCount}</Badge>
          </CardTitle>
          <CardDescription>
            {view.connected
              ? "Keys rotate in order; failed keys cool down before they are retried."
              : "Add API keys to start routing to this provider."}
          </CardDescription>
          <CardAction>
            <ConnectionDialog
              providerId={view.id}
              name={view.name}
              connected={view.connected}
              action={view.connected ? addProviderKey : connectProvider}
            />
          </CardAction>
        </CardHeader>
        <CardContent className="space-y-3">
          {view.keys.length === 0 ? (
            <div className="flex items-center gap-3 rounded-xl border border-dashed border-border px-3 py-4">
              <span className="flex size-8 items-center justify-center rounded-full bg-secondary">
                <KeyRound className="size-4 text-muted-foreground" />
              </span>
              <p className="text-sm text-muted-foreground">No connections yet</p>
            </div>
          ) : (
            <div className="overflow-hidden rounded-xl border border-border">
              {view.keys.map((key, index) => {
                const onCooldown = key.cooling;

                return (
                  <div
                    key={key.id}
                    className={`flex flex-wrap items-center justify-between gap-3 px-3 py-2.5 ${
                      index > 0 ? "border-t border-border" : ""
                    }`}
                  >
                    <div className="flex items-center gap-2.5">
                      <span className="flex size-7 items-center justify-center rounded-full bg-secondary">
                        <KeyRound className="size-3.5 text-muted-foreground" />
                      </span>
                      <div>
                        <p className="flex items-center gap-1.5 text-sm font-medium">
                          Key #{key.id}
                          <span
                            className={`size-1.5 rounded-full ${onCooldown ? "bg-orange-500" : "bg-emerald-500"}`}
                          />
                        </p>
                        <p className="text-xs text-muted-foreground">
                          {onCooldown ? `Cooling down until ${formatTime(key.cooldownUntil)}` : "Ready"}
                          {key.backoffLevel > 0 ? ` · backoff ${key.backoffLevel}` : ""}
                        </p>
                      </div>
                    </div>
                    <DeleteKeyForm keyId={key.id} providerId={view.id} />
                  </div>
                );
              })}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="border-b">
          <CardTitle className="flex items-center gap-2">
            Models
            <Badge variant="outline">{view.modelCount}</Badge>
          </CardTitle>
          <CardDescription>
            Prices from models.dev. Intelligence and speed from{" "}
            <a
              href="https://artificialanalysis.ai"
              target="_blank"
              rel="noreferrer"
              className="underline underline-offset-2 hover:text-foreground"
            >
              Artificial Analysis
            </a>
            .
          </CardDescription>
          {view.connected ? (
            <CardAction>
              <SyncModelsButton providerId={view.id} disabled={view.keyCount === 0} />
            </CardAction>
          ) : null}
        </CardHeader>
        <CardContent>
          {view.readOnly ? (
            <p className="mb-3 text-xs text-muted-foreground">Preset models. Connect to import them.</p>
          ) : null}
          {view.modelCount === 0 ? (
            <div className="rounded-xl border border-dashed border-border px-4 py-10 text-center">
              <p className="text-sm font-medium">No models yet</p>
              <p className="mt-1 text-xs text-muted-foreground">
                {view.keyCount === 0
                  ? "Add an API key above, then sync models from the provider."
                  : "Sync models to import them from the provider's /models endpoint."}
              </p>
            </div>
          ) : (
            <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
              {view.models.map((model) => (
                <ModelCard key={model.id} providerId={view.id} model={model} readOnly={view.readOnly} />
              ))}
            </div>
          )}
        </CardContent>
      </Card>

    </div>
  );
}

function DetailSkeleton() {
  return (
    <div className="space-y-6">
      <div className="h-4 w-24 animate-pulse rounded bg-secondary" />
      <div className="flex items-center gap-4">
        <div className="size-13 animate-pulse rounded-xl bg-secondary" />
        <div className="space-y-2">
          <div className="h-6 w-40 animate-pulse rounded bg-secondary" />
          <div className="h-3 w-64 animate-pulse rounded bg-secondary/70" />
        </div>
      </div>
      <Card>
        <CardContent className="py-10">
          <div className="h-32 animate-pulse rounded-lg bg-secondary/60" />
        </CardContent>
      </Card>
    </div>
  );
}

export default function ProviderPage({ params }: { params: Promise<{ id: string }> }) {
  return (
    <Suspense fallback={<DetailSkeleton />}>
      <ProviderDetail params={params} />
    </Suspense>
  );
}
