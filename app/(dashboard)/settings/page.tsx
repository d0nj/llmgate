import { Suspense } from "react";
import { connection } from "next/server";
import { KeyRound, SlidersHorizontal, TriangleAlert } from "lucide-react";
import { z } from "zod";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { adminRequest } from "@/src/lib/admin-api";
import { hasDashboardPassword } from "@/src/lib/dashboard-auth";
import { requireSession } from "@/src/lib/session";
import { PasswordForm } from "./password-form";
import { SettingsForm } from "./settings-form";

export const metadata = {
  title: "Settings",
};

const settingsSchema = z.object({
  requestTimeout: z.string(),
  ttfbTimeout: z.string(),
  streamIdleTimeout: z.string(),
  streamHeartbeatInterval: z.string(),
  maxAttempts: z.number(),
  corsOrigins: z.string(),
  allowProviderServerTools: z.boolean(),
  usageRetentionDays: z.number(),
  disableApiKeyAuth: z.boolean(),
});

const envSchema = z.object({
  requestTimeout: z.string().optional(),
  ttfbTimeout: z.string().optional(),
  streamIdleTimeout: z.string().optional(),
  streamHeartbeatInterval: z.string().optional(),
  maxAttempts: z.string().optional(),
  corsOrigins: z.string().optional(),
  allowProviderServerTools: z.string().optional(),
  usageRetentionDays: z.string().optional(),
  disableApiKeyAuth: z.string().optional(),
});

const settingsResponseSchema = z.object({
  values: settingsSchema,
  defaults: settingsSchema,
  env: envSchema.default({}),
});

function parseErrorMessage(error: z.ZodError): string {
  const issue = error.issues[0];

  if (!issue) {return "Invalid settings response";}

  return issue.path.length > 0 ? `${issue.path.join(".")}: ${issue.message}` : issue.message;
}

function SettingsErrorCard({ message }: { message: string }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TriangleAlert className="size-4 text-destructive" />
          Settings unavailable
        </CardTitle>
        <CardDescription>The gateway did not return the runtime settings.</CardDescription>
      </CardHeader>
      <CardContent>
        <p className="text-sm text-destructive">{message}</p>
      </CardContent>
    </Card>
  );
}

function SettingsCard({ children }: { children: React.ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <SlidersHorizontal className="size-4 text-primary" />
          Runtime settings
        </CardTitle>
        <CardDescription>
          Stored in SQLite and applied to every gateway request. Environment variables override
          saved values, so fields managed outside the dashboard are locked.
        </CardDescription>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

function SettingsSkeleton() {
  return (
    <SettingsCard>
      <div className="h-80 animate-pulse rounded-lg bg-secondary/60" />
    </SettingsCard>
  );
}

async function SettingsData() {
  await connection();
  await requireSession();

  const result = await adminRequest({ action: "get-settings" });

  if (!result.ok) {
    return <SettingsErrorCard message={result.error} />;
  }

  const parsed = settingsResponseSchema.safeParse(result.data);

  if (!parsed.success) {
    return <SettingsErrorCard message={parseErrorMessage(parsed.error)} />;
  }

  return (
    <SettingsCard>
      <SettingsForm
        values={parsed.data.values}
        defaults={parsed.data.defaults}
        env={parsed.data.env}
      />
    </SettingsCard>
  );
}

function PasswordCard({ children }: { children: React.ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <KeyRound className="size-4 text-primary" />
          Dashboard password
        </CardTitle>
        <CardDescription>
          Generated on first run and printed in the server log. Change it here at any time.
        </CardDescription>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  );
}

function PasswordSkeleton() {
  return (
    <PasswordCard>
      <div className="h-32 animate-pulse rounded-lg bg-secondary/60" />
    </PasswordCard>
  );
}

async function PasswordData() {
  await connection();
  await requireSession();
  const hasPassword = await hasDashboardPassword();

  return (
    <PasswordCard>
      <PasswordForm hasPassword={hasPassword} />
    </PasswordCard>
  );
}

export default function SettingsPage() {
  return (
    <div className="grid gap-4">
      <Suspense fallback={<SettingsSkeleton />}>
        <SettingsData />
      </Suspense>
      <Suspense fallback={<PasswordSkeleton />}>
        <PasswordData />
      </Suspense>
    </div>
  );
}
