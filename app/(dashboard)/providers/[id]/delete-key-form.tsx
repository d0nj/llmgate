"use client";

import { useActionState, useEffect } from "react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { deleteProviderKey } from "@/src/lib/actions";

export function DeleteKeyForm({ keyId, providerId }: { keyId: number; providerId: string }) {
  const [state, action, pending] = useActionState(deleteProviderKey, {});

  useEffect(() => {
    if (state.error) {
      toast.add({ title: "Remove key failed", description: state.error, type: "error" });
    }
  }, [state]);

  return (
    <form action={action}>
      <input type="hidden" name="id" value={keyId} />
      <input type="hidden" name="provider" value={providerId} />
      <Button variant="ghost" size="xs" type="submit" disabled={pending}>
        Remove
      </Button>
    </form>
  );
}
