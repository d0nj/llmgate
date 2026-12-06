"use client";

import { useActionState, useId } from "react";
import { Loader2, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { resetSettings, saveSettings } from "@/src/lib/actions";

export type SettingsValues = {
  requestTimeout: string;
  ttfbTimeout: string;
  streamIdleTimeout: string;
  streamHeartbeatInterval: string;
  maxAttempts: number;
  corsOrigins: string;
  allowProviderServerTools: boolean;
  usageRetentionDays: number;
  disableApiKeyAuth: boolean;
};

export type SettingsEnv = Partial<Record<keyof SettingsValues, string>>;

const envVariables: Record<keyof SettingsValues, string> = {
  requestTimeout: "GATEWAY_REQUEST_TIMEOUT",
  ttfbTimeout: "GATEWAY_TTFB_TIMEOUT",
  streamIdleTimeout: "GATEWAY_STREAM_IDLE_TIMEOUT",
  streamHeartbeatInterval: "GATEWAY_STREAM_HEARTBEAT_INTERVAL",
  maxAttempts: "GATEWAY_MAX_ATTEMPTS",
  corsOrigins: "GATEWAY_CORS_ORIGINS",
  allowProviderServerTools: "ALLOW_PROVIDER_SERVER_TOOLS",
  usageRetentionDays: "USAGE_RETENTION_DAYS",
  disableApiKeyAuth: "GATEWAY_DISABLE_API_KEY_AUTH",
};

const toolItems: Array<{ value: string; label: string }> = [
  { value: "true", label: "Allowed" },
  { value: "false", label: "Rejected" },
];

const authItems: Array<{ value: string; label: string }> = [
  { value: "false", label: "Required" },
  { value: "true", label: "Disabled locally" },
];

const durationHint = "Go duration (e.g. 2h, 10m, 0s)";

function EnvHint({ variable }: { variable: string }) {
  return (
    <FieldDescription>
      Managed by <span className="font-mono">{variable}</span>.
    </FieldDescription>
  );
}

export function SettingsForm({
  values,
  defaults,
  env,
}: {
  values: SettingsValues;
  defaults: SettingsValues;
  env: SettingsEnv;
}) {
  const [state, action, pending] = useActionState(saveSettings, {});
  const id = useId();
  const locked = new Set(Object.keys(env));
  const formKey = JSON.stringify(values);

  return (
    <div className="space-y-4">
      <form action={action}>
        <FieldGroup>
          <FieldGroup key={formKey}>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-request-timeout`}>Request timeout</FieldLabel>
                <Input
                  id={`${id}-request-timeout`}
                  name="requestTimeout"
                  defaultValue={values.requestTimeout}
                  placeholder={defaults.requestTimeout}
                  disabled={locked.has("requestTimeout")}
                  required
                />
                <FieldDescription>{durationHint}</FieldDescription>
                {locked.has("requestTimeout") ? (
                  <EnvHint variable={envVariables.requestTimeout} />
                ) : null}
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-ttfb-timeout`}>TTFB timeout</FieldLabel>
                <Input
                  id={`${id}-ttfb-timeout`}
                  name="ttfbTimeout"
                  defaultValue={values.ttfbTimeout}
                  placeholder={defaults.ttfbTimeout}
                  disabled={locked.has("ttfbTimeout")}
                  required
                />
                <FieldDescription>{durationHint}</FieldDescription>
                {locked.has("ttfbTimeout") ? (
                  <EnvHint variable={envVariables.ttfbTimeout} />
                ) : null}
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-stream-idle-timeout`}>Stream idle timeout</FieldLabel>
                <Input
                  id={`${id}-stream-idle-timeout`}
                  name="streamIdleTimeout"
                  defaultValue={values.streamIdleTimeout}
                  placeholder={defaults.streamIdleTimeout}
                  disabled={locked.has("streamIdleTimeout")}
                  required
                />
                <FieldDescription>{durationHint}</FieldDescription>
                {locked.has("streamIdleTimeout") ? (
                  <EnvHint variable={envVariables.streamIdleTimeout} />
                ) : null}
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-stream-heartbeat`}>Stream heartbeat interval</FieldLabel>
                <Input
                  id={`${id}-stream-heartbeat`}
                  name="streamHeartbeatInterval"
                  defaultValue={values.streamHeartbeatInterval}
                  placeholder={defaults.streamHeartbeatInterval}
                  disabled={locked.has("streamHeartbeatInterval")}
                  required
                />
                <FieldDescription>{durationHint}</FieldDescription>
                {locked.has("streamHeartbeatInterval") ? (
                  <EnvHint variable={envVariables.streamHeartbeatInterval} />
                ) : null}
              </Field>
            </div>

            <Field>
              <FieldLabel htmlFor={`${id}-cors-origins`}>CORS origins</FieldLabel>
              <Textarea
                id={`${id}-cors-origins`}
                name="corsOrigins"
                defaultValue={values.corsOrigins}
                placeholder="https://app.example"
                rows={2}
                disabled={locked.has("corsOrigins")}
              />
              <FieldDescription>
                Comma-separated origins allowed to call the gateway from browsers.
              </FieldDescription>
              {locked.has("corsOrigins") ? (
                <EnvHint variable={envVariables.corsOrigins} />
              ) : null}
            </Field>

            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <Field>
                <FieldLabel htmlFor={`${id}-max-attempts`}>Max attempts</FieldLabel>
                <Input
                  id={`${id}-max-attempts`}
                  name="maxAttempts"
                  type="number"
                  min={1}
                  max={32}
                  defaultValue={values.maxAttempts}
                  disabled={locked.has("maxAttempts")}
                  required
                />
                <FieldDescription>Upstream attempts per request.</FieldDescription>
                {locked.has("maxAttempts") ? (
                  <EnvHint variable={envVariables.maxAttempts} />
                ) : null}
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-retention-days`}>Usage retention</FieldLabel>
                <Input
                  id={`${id}-retention-days`}
                  name="usageRetentionDays"
                  type="number"
                  min={40}
                  max={3650}
                  defaultValue={values.usageRetentionDays}
                  disabled={locked.has("usageRetentionDays")}
                  required
                />
                <FieldDescription>Days of usage history kept; applies on the next daily prune.</FieldDescription>
                {locked.has("usageRetentionDays") ? (
                  <EnvHint variable={envVariables.usageRetentionDays} />
                ) : null}
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-server-tools`}>Provider server tools</FieldLabel>
                <Select
                  items={toolItems}
                  name="allowProviderServerTools"
                  defaultValue={String(values.allowProviderServerTools)}
                  disabled={locked.has("allowProviderServerTools")}
                >
                  <SelectTrigger id={`${id}-server-tools`} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {toolItems.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>Run or reject provider-defined tools.</FieldDescription>
                {locked.has("allowProviderServerTools") ? (
                  <EnvHint variable={envVariables.allowProviderServerTools} />
                ) : null}
              </Field>
              <Field>
                <FieldLabel htmlFor={`${id}-api-key-auth`}>API key auth</FieldLabel>
                <Select
                  items={authItems}
                  name="disableApiKeyAuth"
                  defaultValue={String(values.disableApiKeyAuth)}
                  disabled={locked.has("disableApiKeyAuth")}
                >
                  <SelectTrigger id={`${id}-api-key-auth`} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {authItems.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>Non-local hosts always require a key.</FieldDescription>
                {locked.has("disableApiKeyAuth") ? (
                  <EnvHint variable={envVariables.disableApiKeyAuth} />
                ) : null}
              </Field>
            </div>
          </FieldGroup>

          {state.error ? <FieldError>{state.error}</FieldError> : null}
          {state.ok ? <p className="text-sm text-primary">Settings saved.</p> : null}

          <div className="flex justify-end border-t border-border pt-3">
            <Button type="submit" disabled={pending}>
              {pending ? <Loader2 className="size-4 animate-spin" /> : null}
              Save settings
            </Button>
          </div>
        </FieldGroup>
      </form>

      <form
        action={resetSettings}
        className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-3"
      >
        <p className="text-xs text-muted-foreground">
          Clears saved overrides. Environment variables still apply.
        </p>
        <Button type="submit" variant="outline">
          <RotateCcw className="size-3.5" />
          Reset to defaults
        </Button>
      </form>
    </div>
  );
}
