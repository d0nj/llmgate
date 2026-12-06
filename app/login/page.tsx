import { BrandMark } from "@/components/shell/brand-mark";
import { BrandWordmark } from "@/components/shell/brand-wordmark";
import { APP_VERSION, isVersionBehind } from "@/src/lib/app-version";
import { getLatestReleaseVersion } from "@/src/lib/latest-release";
import { LoginForm } from "./login-form";

export const metadata = {
  title: "Sign in",
};

export default async function LoginPage() {
  const latestVersion = await getLatestReleaseVersion();
  const upgradeVersion =
    latestVersion !== null && isVersionBehind(APP_VERSION, latestVersion) ? latestVersion : null;

  return (
    <div className="flex min-h-dvh flex-col bg-background p-4 sm:p-6">
      <div className="flex flex-1 items-center justify-center py-10">
        <div className="w-full max-w-[380px] rounded-lg border border-border bg-card p-6 sm:p-8">
          <div className="flex flex-col items-center gap-3">
            <BrandMark className="size-12" />
            <BrandWordmark className="text-[17px]" />
          </div>

          <h1 className="mt-8 text-2xl leading-none font-semibold tracking-[-0.02em]">Sign in</h1>
          <p className="mt-2 text-[13px] leading-relaxed text-muted-foreground">
            Enter the dashboard password. The first one is printed in the server log.
          </p>

          <div className="mt-6">
            <LoginForm />
          </div>

          <p className="mt-5 text-xs leading-relaxed text-muted-foreground">
            Forgot it? Run{" "}
            <code className="rounded-sm border border-border bg-muted px-1.5 py-0.5 font-mono text-[10.5px] text-foreground">
              npm run reset-password
            </code>{" "}
            on the host.
          </p>
        </div>
      </div>

      <footer className="mx-auto flex w-full max-w-[380px] items-center justify-between font-mono text-[10px] text-muted-foreground">
        <span className="flex items-center gap-1.5">
          <span>v{APP_VERSION}</span>
          {upgradeVersion ? (
            <a
              href={`https://github.com/d0nj/llmgate/releases/tag/v${upgradeVersion}`}
              target="_blank"
              rel="noreferrer"
              className="text-warning underline decoration-warning/40 underline-offset-2 hover:decoration-warning"
            >
              v{upgradeVersion} available
            </a>
          ) : null}
        </span>
        <span>local</span>
      </footer>
    </div>
  );
}
