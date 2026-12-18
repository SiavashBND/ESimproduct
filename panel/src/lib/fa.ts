// Persian labels and formatters. UI text is Persian; identifiers stay English.
const nf = new Intl.NumberFormat("fa-IR");
const df = new Intl.DateTimeFormat("fa-IR", { dateStyle: "medium", timeStyle: "short" });
const dd = new Intl.DateTimeFormat("fa-IR", { dateStyle: "medium" });

export const num = (n: number | null | undefined) => (n == null ? "—" : nf.format(n));
export const dateTime = (s: string | null | undefined) => (s ? df.format(new Date(s)) : "—");
export const dateOnly = (s: string | null | undefined) => (s ? dd.format(new Date(s)) : "—");

export const bytes = (n: number | null | undefined) => {
  if (n == null) return "—";
  const u = ["بایت", "کیلوبایت", "مگابایت", "گیگابایت", "ترابایت"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${new Intl.NumberFormat("fa-IR", { maximumFractionDigits: 1 }).format(v)} ${u[i]}`;
};

export type Tone = "green" | "red" | "amber" | "slate" | "blue";

const maps: Record<string, Record<string, [string, Tone]>> = {
  userStatus: { active: ["فعال", "green"], disabled: ["غیرفعال", "red"] },
  deviceStatus: { online: ["آنلاین", "green"], offline: ["آفلاین", "red"], unknown: ["نامشخص", "slate"] },
  portStatus: {
    up: ["متصل", "green"], down: ["قطع", "amber"], no_sim: ["بدون سیم‌کارت", "slate"],
    error: ["خطا", "red"], unknown: ["نامشخص", "slate"], offline: ["دستگاه آفلاین", "red"],
  },
  lineStatus: {
    inactive: ["غیرفعال", "slate"], active: ["فعال", "green"], suspended: ["معلق", "amber"],
    expired: ["منقضی", "red"], terminated: ["بسته‌شده", "slate"],
  },
  lineType: { physical: ["فیزیکی", "blue"], esim: ["eSIM", "blue"] },
  profileState: {
    unknown: ["نامشخص", "slate"], available: ["آماده", "blue"], active: ["فعال", "green"],
    suspended: ["معلق", "amber"], expired: ["منقضی", "red"],
  },
  emailStatus: {
    pending: ["در انتظار", "amber"], active: ["فعال", "green"], suspended: ["معلق", "amber"], missing: ["حذف‌شده در سرویس‌دهنده", "red"],
  },
  opStatus: {
    pending: ["در انتظار", "slate"], running: ["در حال اجرا", "blue"], succeeded: ["موفق", "green"], failed: ["ناموفق", "red"],
  },
  severity: { info: ["اطلاعات", "slate"], warning: ["هشدار", "amber"], error: ["خطا", "red"] },
};

export function label(kind: keyof typeof maps, v: string | null | undefined): [string, Tone] {
  if (!v) return ["—", "slate"];
  return maps[kind][v] ?? [v, "slate"];
}

export const roleNames: Record<string, string> = { admin: "مدیر", operator: "اپراتور", viewer: "مشاهده‌گر" };

const errorMessages: Record<string, string> = {
  INVALID_CREDENTIALS: "ایمیل یا رمز عبور اشتباه است.",
  ACCOUNT_DISABLED: "این حساب غیرفعال شده است.",
  RATE_LIMITED: "تعداد درخواست‌ها زیاد است؛ کمی بعد دوباره تلاش کنید.",
  FORBIDDEN: "شما به این بخش دسترسی ندارید.",
  UNAUTHORIZED: "نشست شما پایان یافته است؛ دوباره وارد شوید.",
  VALIDATION_ERROR: "اطلاعات واردشده معتبر نیست.",
  USER_EXISTS: "کاربری با این ایمیل وجود دارد.",
  DEVICE_EXISTS: "دستگاهی با این نام یا نشانی وجود دارد.",
  LINE_EXISTS: "خطی با این شماره، ICCID یا پروفایل وجود دارد.",
  PORT_OCCUPIED: "این پورت به خط دیگری اختصاص یافته است.",
  OPERATOR_EXISTS: "اپراتوری با این نام یا MCC/MNC وجود دارد.",
  ORGANIZATION_EXISTS: "سازمانی با این نام وجود دارد.",
  EMAIL_EXISTS: "حسابی با این نشانی ایمیل وجود دارد.",
  EMAIL_PROVIDER_UNAVAILABLE: "سرویس‌دهنده ایمیل پیکربندی نشده است.",
  EMAIL_NOT_PROVISIONED: "این حساب هنوز در سرویس‌دهنده ساخته نشده است.",
  LINE_NOT_ESIM: "فقط خطوط eSIM قابل همگام‌سازی هستند.",
  IDEMPOTENCY_KEY_REUSED: "این کلید یکتا قبلاً برای عملیات دیگری استفاده شده است.",
  OPERATION_IN_PROGRESS: "عملیات مشابه هنوز در حال اجراست.",
  LAST_ADMIN: "آخرین مدیر فعال را نمی‌توان تغییر داد.",
};

export function errorText(code: string | undefined, fallback?: string): string {
  return (code && errorMessages[code]) || fallback || "خطای ناشناخته رخ داد.";
}
