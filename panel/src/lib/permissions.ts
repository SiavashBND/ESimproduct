// Navigation entries and the permission each one needs. The API enforces permissions too;
// this only decides what the panel shows.
export interface NavItem { href: string; label: string; perm: string; icon: string }

export const NAV: NavItem[] = [
  { href: "/", label: "داشبورد", perm: "", icon: "▦" },
  { href: "/users", label: "کاربران", perm: "users:read", icon: "☺" },
  { href: "/organizations", label: "سازمان‌ها", perm: "organizations:read", icon: "⌂" },
  { href: "/devices", label: "دستگاه‌های GoIP", perm: "devices:read", icon: "☎" },
  { href: "/lines", label: "SIM / eSIM", perm: "lines:read", icon: "▤" },
  { href: "/email", label: "ایمیل سازمانی", perm: "email:read", icon: "✉" },
  { href: "/logs", label: "گزارش‌ها و لاگ‌ها", perm: "logs:read", icon: "≡" },
];

export const hasPerm = (perms: string[] | undefined, perm: string) => perm === "" || !!perms?.includes(perm);
