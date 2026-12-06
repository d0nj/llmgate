"use client";

import { useActionState, useEffect } from "react";
import { Trash2 } from "lucide-react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogMedia,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { deleteProvider } from "@/src/lib/actions";

export function DeleteProviderForm({ providerId, name }: { providerId: string; name: string }) {
  const [state, action, pending] = useActionState(deleteProvider, {});

  useEffect(() => {
    if (state.error) {
      toast.add({ title: "Delete failed", description: state.error, type: "error" });
    }
  }, [state]);

  return (
    <AlertDialog>
      <AlertDialogTrigger
        render={
          <Button variant="ghost" size="icon-sm" type="button" aria-label="Delete provider" title="Delete provider">
            <Trash2 className="size-4 text-muted-foreground" />
          </Button>
        }
      />
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogMedia>
            <Trash2 />
          </AlertDialogMedia>
          <AlertDialogTitle>Delete {name}?</AlertDialogTitle>
          <AlertDialogDescription>
            This removes the provider, its keys and its models. Requests that referenced it will fail until the
            provider is added again.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <form action={action}>
            <input type="hidden" name="id" value={providerId} />
            <AlertDialogAction type="submit" variant="destructive" disabled={pending}>
              Delete provider
            </AlertDialogAction>
          </form>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
