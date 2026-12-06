"use client";

import { useActionState, useEffect } from "react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { deleteCombo } from "@/src/lib/actions";

export function DeleteComboButton({ name }: { name: string }) {
  const [state, action, pending] = useActionState(deleteCombo, {});

  useEffect(() => {
    if (state.error) {
      toast.add({ title: "Delete failed", description: state.error, type: "error" });
    }
  }, [state]);

  return (
    <form action={action} className="flex justify-end">
      <input type="hidden" name="name" value={name} />
      <Button variant="ghost" size="xs" type="submit" disabled={pending}>
        Delete
      </Button>
    </form>
  );
}
