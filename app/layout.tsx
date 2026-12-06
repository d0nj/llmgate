import { Public_Sans } from "next/font/google";
import localFont from "next/font/local";
import { ThemeProvider } from "next-themes";
import { Toaster } from "@/components/ui/toast";
import "./globals.css";

const sans = Public_Sans({
  subsets: ["latin"],
  variable: "--font-public-sans",
  display: "swap",
});

const mono = localFont({
  src: [
    { path: "./fonts/openmono/OpenMono-Regular.woff2", weight: "400", style: "normal" },
    { path: "./fonts/openmono/OpenMono-Medium.woff2", weight: "500", style: "normal" },
    { path: "./fonts/openmono/OpenMono-SemiBold.woff2", weight: "600", style: "normal" },
    { path: "./fonts/openmono/OpenMono-Bold.woff2", weight: "700", style: "normal" },
  ],
  variable: "--font-openmono",
  display: "swap",
  fallback: ["ui-monospace", "SFMono-Regular", "Menlo", "monospace"],
});

export const metadata = {
  title: {
    default: "llm:gate",
    template: "%s · llm:gate",
  },
  description: "One endpoint for every model.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning className={`${sans.variable} ${mono.variable}`}>
      <body>
        <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
          {children}
          <Toaster />
        </ThemeProvider>
      </body>
    </html>
  );
}
