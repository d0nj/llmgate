"use client";

import { useActionState, useId } from "react";
import { Loader2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Field, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { login } from "@/src/lib/actions";

export function LoginForm() {
  const [state, action, pending] = useActionState(login, {});
  const id = useId();
  const errorId = `${id}-error`;

  return (
    <form action={action}>
      <FieldGroup className="gap-4">
        <Field>
          <FieldLabel htmlFor={id}>Password</FieldLabel>
          <Input
            id={id}
            name="password"
            type="password"
            autoComplete="current-password"
            autoFocus
            required
            aria-invalid={state.error ? true : undefined}
            aria-describedby={state.error ? errorId : undefined}
          />
          {state.error ? <FieldError id={errorId}>{state.error}</FieldError> : null}
        </Field>
        <Button type="submit" size="lg" className="w-full" disabled={pending}>
          {pending ? <Loader2 className="size-4 animate-spin" /> : null}
          Sign in
        </Button>
      </FieldGroup>
    </form>
  );
}
