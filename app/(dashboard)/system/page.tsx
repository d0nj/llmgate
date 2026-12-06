import { Suspense } from "react";
import { connection } from "next/server";
import { Database, FlaskConical, ShieldAlert, Terminal } from "lucide-react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { CopyBlock } from "@/components/shell/copy-block";
import { CopyEndpoint } from "@/components/shell/copy-endpoint";
import { dashboardOrigin } from "@/src/lib/dashboard-url";
import { requireSession } from "@/src/lib/session";

export const metadata = {
  title: "System",
};

function chatExample(origin: string): string {
  return `curl "${origin}/v1/chat/completions" \\
  -H "Authorization: Bearer $LLMGATE_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"openai/gpt-6.2-sol","messages":[{"role":"user","content":"Hi"}]}'`;
}

async function ApiEndpointCard() {
  await connection();
  await requireSession();
  const origin = await dashboardOrigin();

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Terminal className="size-4 text-primary" />
          API endpoint
        </CardTitle>
        <CardDescription>OpenAI, Anthropic and Responses clients all use this base URL.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <CopyEndpoint origin={origin} />
        <CopyBlock label="Example request" code={chatExample(origin)} />
      </CardContent>
    </Card>
  );
}

function ApiEndpointCardSkeleton() {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Terminal className="size-4 text-primary" />
          API endpoint
        </CardTitle>
        <CardDescription>OpenAI, Anthropic and Responses clients all use this base URL.</CardDescription>
      </CardHeader>
      <CardContent>
        <div className="h-32 animate-pulse rounded-lg bg-secondary/60" />
      </CardContent>
    </Card>
  );
}

export default function SystemPage() {
  const databasePath = process.env.GATEWAY_DB ?? "data/llmgate.db";

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Suspense fallback={<ApiEndpointCardSkeleton />}>
        <ApiEndpointCard />
      </Suspense>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Database className="size-4 text-primary" />
            Database
          </CardTitle>
          <CardDescription>Drizzle owns the schema; migrations run at server start.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-secondary/40 px-3 py-2">
            <span className="text-muted-foreground">SQLite</span>
            <span className="truncate font-mono text-xs">{databasePath}</span>
          </div>
          <CopyBlock label="Migration commands" code={"npm run db:generate\nnpm run db:migrate"} />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <FlaskConical className="size-4 text-primary" />
            Benchmarks
          </CardTitle>
          <CardDescription>Model metadata refreshed by Sync models.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-secondary/40 px-3 py-2">
            <span className="text-muted-foreground">Prices</span>
            <a
              href="https://models.dev"
              target="_blank"
              rel="noreferrer"
              className="underline underline-offset-2 hover:text-foreground"
            >
              models.dev
            </a>
          </div>
          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-secondary/40 px-3 py-2">
            <span className="text-muted-foreground">Intelligence and speed</span>
            <a
              href="https://artificialanalysis.ai"
              target="_blank"
              rel="noreferrer"
              className="underline underline-offset-2 hover:text-foreground"
            >
              Artificial Analysis
            </a>
          </div>
          <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-secondary/40 px-3 py-2">
            <span className="text-muted-foreground">API key</span>
            <span className="font-mono text-xs">ARTIFICIAL_ANALYSIS_API_KEY</span>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldAlert className="size-4 text-primary" />
            Exposure
          </CardTitle>
          <CardDescription>SSR and the admin API share this process.</CardDescription>
        </CardHeader>
        <CardContent className="text-sm text-muted-foreground">
          The dashboard signs a 24-hour session cookie with HMAC-SHA-512 using a key stored in SQLite.
          Changing the password on Settings signs out every other session. Client keys are stored as SHA-512 hashes;
          provider keys are stored in SQLite because they are sent upstream.
        </CardContent>
      </Card>
    </div>
  );
}
