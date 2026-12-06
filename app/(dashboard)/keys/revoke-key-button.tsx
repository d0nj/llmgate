"use client";

import { useState } from "react";
import { Ban } from "lucide-react";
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
import { revokeClientKey } from "@/src/lib/actions";

export function RevokeKeyButton({ keyId, revoked }: { keyId: number; revoked: boolean }) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState(false);

  async function submit(formData: FormData) {
    setPending(true);
    const result = await revokeClientKey({}, formData);
    setPending(false);

    if (result.ok) {
      setOpen(false);
      toast.add({ title: "Key revoked", type: "success" });
    } else if (result.error) {
      toast.add({ title: "Revoke failed", description: result.error, type: "error" });
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={setOpen}>
      <AlertDialogTrigger
        render={
          <Button variant="ghost" size="xs" type="button" disabled={revoked}>
            Revoke
          </Button>
        }
      />
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogMedia>
            <Ban />
          </AlertDialogMedia>
          <AlertDialogTitle>Revoke this key?</AlertDialogTitle>
          <AlertDialogDescription>Requests using this key will be rejected immediately.</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <form action={submit}>
            <input type="hidden" name="id" value={keyId} />
            <AlertDialogAction type="submit" variant="destructive" disabled={pending}>
              Revoke key
            </AlertDialogAction>
          </form>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
