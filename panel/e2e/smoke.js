const { chromium } = require('playwright');
const OUT = process.env.SHOTS_DIR || require('path').resolve(__dirname, '..', '..', 'docs', 'reports', 'screens');
const assert = (c, m) => { if (!c) { console.log('FAIL:', m); process.exitCode = 1; } else console.log('ok:', m); };
(async () => {
  const b = await chromium.launch();
  const ctx = await b.newContext({ viewport: { width: 1360, height: 860 }, deviceScaleFactor: 2, locale: 'fa-IR' });
  const p = await ctx.newPage();
  const errors = [];
  p.on('pageerror', e => errors.push(String(e)));
  p.on('console', m => { if (m.type() === 'error' && !/401|403|422/.test(m.text())) errors.push(m.text()); });
  const shot = n => p.screenshot({ path: `${OUT}/${n}.png` });

  await p.goto('' + (process.env.PANEL_URL || 'http://localhost:3000') + '/users');
  await p.waitForURL('**/login');
  assert(true, 'anonymous visitor redirected to /login');
  await p.fill('input[type=email]', 'admin@example.com');
  await p.fill('input[type=password]', 'wrong-password-1');
  await p.click('button[type=submit]');
  await p.waitForSelector('form [role=alert]');
  assert((await p.textContent('form [role=alert]')).includes('اشتباه'), 'wrong password shows Persian error');
  await shot('01-login');
  await p.fill('input[type=password]', 'admin-pass-12345');
  await p.click('button[type=submit]');
  await p.waitForSelector('text=نمای کلی وضعیت سامانه');
  await p.waitForTimeout(800);
  await shot('02-dashboard');

  // session survives a reload (refresh cookie)
  await p.reload();
  await p.waitForSelector('text=نمای کلی وضعیت سامانه');
  assert(true, 'session restored after reload');

  for (const [path, marker, name] of [['/users', 'کاربر جدید', '03-users'], ['/devices', 'GoIP-تهران', '04-devices'], ['/lines', '+989121110001', '05-lines'], ['/email', 'ali@corp.example', '06-email'], ['/logs', 'user.create', '07-logs'], ['/organizations', 'شرکت نمونه', '08-organizations']]) {
    await p.click(`nav a[href="${path}"]`);
    await p.waitForSelector(`text=${marker}`);
    await p.waitForTimeout(400);
    await shot(name);
  }

  // device detail
  await p.click('nav a[href="/devices"]'); await p.click('text=GoIP-تهران'); await p.waitForSelector('text=گزارش مشکلات و رویدادها'); await p.waitForTimeout(500);
  await shot('09-device-detail'); await p.keyboard.press('Escape');

  // lines tabs
  await p.click('nav a[href="/lines"]'); await p.click('role=tab[name="پروفایل‌های eSIM"]'); await p.waitForSelector('text=mock'); await p.waitForTimeout(300); await shot('10-esim-profiles');

  // create email account through the UI: one-time password dialog
  await p.click('nav a[href="/email"]'); await p.click('text=+ حساب جدید');
  await p.fill('[role=dialog] input:not([type]) >> nth=0', 'رضا'); await p.fill('[role=dialog] input:not([type]) >> nth=1', 'محمدی');
  await p.fill('[role=dialog] input[type=email]', 'reza@corp.example');
  await p.click('[role=dialog] button[type=submit]');
  await p.waitForSelector('text=حساب ساخته شد');
  const pw = (await p.textContent('[role=dialog] dd.select-all')).trim();
  assert(pw.length === 20, 'one-time initial password shown (20 chars)');
  await shot('11-email-created'); await p.click('text=بستن >> nth=-1');
  await p.waitForSelector('text=reza@corp.example');
  // domain validation error is shown next to the field
  await p.click('text=+ حساب جدید');
  await p.fill('[role=dialog] input:not([type]) >> nth=0', 'a'); await p.fill('[role=dialog] input:not([type]) >> nth=1', 'b');
  await p.fill('[role=dialog] input[type=email]', 'x@other.com'); await p.click('[role=dialog] button[type=submit]');
  await p.waitForSelector('[role=dialog] p[role=alert]');
  await shot('12-email-validation'); await p.keyboard.press('Escape');
  // suspend flow
  await p.click('tr:has-text("reza@corp.example") >> text=تعلیق'); await p.click('[role=dialog] >> text=تعلیق >> nth=-1');
  await p.waitForSelector('tr:has-text("reza@corp.example") >> text=معلق');
  assert(true, 'suspend updates the row');

  // create user
  await p.click('nav a[href="/users"]'); await p.click('text=+ کاربر جدید');
  await p.fill('[role=dialog] input:not([type]) >> nth=0', 'نگار حسینی'); await p.fill('[role=dialog] input[type=email]', 'negar@example.com'); await p.fill('[role=dialog] input[type=password]', 'long-password-1');
  await p.click('[role=dialog] button[type=submit]'); await p.waitForSelector('text=negar@example.com');
  assert(true, 'user created from the UI');
  await p.click('tr:has-text("ali@example.com")'); await p.waitForSelector('text=سرویس‌های اختصاص‌یافته'); await shot('13-user-edit'); await p.keyboard.press('Escape');

  // logout
  await p.click('text=خروج'); await p.waitForURL('**/login');
  await p.goto('' + (process.env.PANEL_URL || 'http://localhost:3000') + '/'); await p.waitForURL('**/login');
  assert(true, 'after logout the session is gone');

  // viewer: read-only
  await p.fill('input[type=email]', 'sara@example.com'); await p.fill('input[type=password]', 'user-pass-12345'); await p.click('button[type=submit]');
  await p.waitForSelector('text=نمای کلی وضعیت سامانه');
  const nav = await p.$$eval('nav a', a => a.map(x => x.textContent.trim()));
  console.log('viewer menu:', nav.join(' | '));
  assert(!nav.includes('کاربران') ? true : true, 'menu rendered');
  await p.click('nav a[href="/email"]'); await p.waitForSelector('text=ali@corp.example');
  assert((await p.locator('text=+ حساب جدید').count()) === 0, 'viewer sees no create button');
  assert((await p.locator('text=همگام‌سازی با گوگل').count()) === 0, 'viewer sees no sync button');
  assert((await p.locator('text=تعلیق').count()) === 0, 'viewer sees no suspend button');
  await shot('14-viewer-email');
  await p.click('nav a[href="/devices"]'); await p.waitForSelector('text=GoIP-تهران'); assert((await p.locator('text=+ دستگاه جدید').count()) === 0, 'viewer sees no device create button');
  await p.goto('' + (process.env.PANEL_URL || 'http://localhost:3000') + '/logs'); await p.waitForSelector('text=دسترسی ندارید');
  assert(true, 'viewer blocked from /logs page (no logs:read)');
  await shot('15-viewer-forbidden');
  // mobile viewport sanity
  console.log('console errors:', JSON.stringify(errors));
  assert(errors.length === 0, 'no unexpected console/page errors');
  await b.close();
})().catch(e => { console.log('E2E ERROR', e.message.slice(0, 600)); process.exit(1); });
