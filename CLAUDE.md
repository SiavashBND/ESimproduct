# CLAUDE.md

منبع اصلی حقیقت پروژه: [`docs/TECHNICAL_SPEC.md`](docs/TECHNICAL_SPEC.md) — **قبل از هر کاری بخش ۰ (قوانین اجرایی) را بخوان.**

## قوانین کلیدی (خلاصه)
- پروژه در ۶ مرحله انجام می‌شود؛ هر بار فقط یک مرحله. وضعیت فعلی در [`docs/PROGRESS.md`](docs/PROGRESS.md).
- بدون تأیید صریح کاربر («شروع مرحله N») وارد مرحله بعد نشو.
- پایان هر مرحله: تست‌ها پاس ← `PROGRESS.md` ← گزارش PDF (`make report PHASE=N`) ← کامیت `phase-N: ...` + تگ `phase-N-done` ← توقف.
- ارتباط با GoIP / eSIM / Google بدون مستندات رسمی در `docs/vendor/` فقط Interface + Mock.
- هیچ secret ای کامیت نشود. کامنت‌های کد انگلیسی، متن UI فارسی.

## دستورات
```bash
make env          # ساخت .env با secret های تصادفی
make up           # بالا آوردن PostgreSQL + API (Docker)
make test         # تست‌ها (TEST_DATABASE_URL یا testcontainers)
make sqlc         # بازتولید کد کوئری‌ها بعد از تغییر backend/db/queries
make migrate-up   # اجرای migration ها
make report PHASE=1
```

## معماری
Modular monolith در `backend/internal/<module>`: handler → service → (sqlc `dbgen`) و adapter برای سرویس‌های بیرونی.
Migration ها: `backend/db/migrations` (goose، embed شده و در شروع API خودکار اجرا می‌شوند).
کوئری‌ها: `backend/db/queries/*.sql` → `internal/platform/dbgen` (تولیدشده، دستی ویرایش نشود).
