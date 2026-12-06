import {
  Activity,
  GitBranch,
  Info,
  KeyRound,
  LayoutDashboard,
  Server,
  SlidersHorizontal,
} from "lucide-react";
import type { LucideIcon } from "lucide-react";

export type NavItem = {
  href: string;
  label: string;
  icon: LucideIcon;
  description: string;
};

export const navItems: Array<NavItem> = [
  { href: "/", label: "Overview", icon: LayoutDashboard, description: "Gateway health, traffic and spend." },
  { href: "/providers", label: "Providers", icon: Server, description: "Provider endpoints, models and keys." },
  { href: "/routing", label: "Routing", icon: GitBranch, description: "Combos and strategy-based routing." },
  { href: "/keys", label: "Keys", icon: KeyRound, description: "Client keys, scopes and budgets." },
  { href: "/usage", label: "Usage", icon: Activity, description: "Traffic, tokens, cost and latency." },
];

export const systemItems: Array<NavItem> = [
  {
    href: "/settings",
    label: "Settings",
    icon: SlidersHorizontal,
    description: "Runtime limits, CORS, retention and password.",
  },
  { href: "/system", label: "System", icon: Info, description: "Endpoint, database and runtime access." },
];

export function pageMeta(pathname: string): NavItem {
  const all = [...navItems, ...systemItems];

  return all.find((item) => (item.href === "/" ? pathname === "/" : pathname.startsWith(item.href))) ?? all[0];
}
