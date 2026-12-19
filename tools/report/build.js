#!/usr/bin/env node
// Builds a Persian RTL phase report PDF from data/phase-NN.json.
// Usage: node build.js <phase-number>
// Renders HTML (Vazirmatn embedded as base64, no CDN) and prints it to PDF with headless Chromium (Playwright).
'use strict';
const fs = require('fs');
const path = require('path');

// `node build.js final` builds the comprehensive final report from data/final.json
const isFinal = process.argv[2] === 'final';
const phaseNo = isFinal ? 0 : parseInt(process.argv[2], 10);
if (!isFinal && !phaseNo) { console.error('usage: node build.js <phase|final>'); process.exit(2); }
const nn = isFinal ? 'final' : String(phaseNo).padStart(2, '0');
const root = path.resolve(__dirname, '..', '..');
const data = JSON.parse(fs.readFileSync(path.join(__dirname, 'data', isFinal ? 'final.json' : `phase-${nn}.json`), 'utf8'));
const outDir = path.join(root, 'docs', 'reports');
fs.mkdirSync(outDir, { recursive: true });

const raw = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
// esc: escape + render `inline code`; use raw() inside <pre>.
const esc = (s) => raw(s).replace(/`([^`]+)`/g, '<code>$1</code>');
const font = (f) => fs.readFileSync(path.join(__dirname, 'fonts', f)).toString('base64');

const when = data.date ? new Date(data.date + 'T12:00:00Z') : new Date();
const jalali = new Intl.DateTimeFormat('fa-IR-u-ca-persian', { year: 'numeric', month: 'long', day: 'numeric', timeZone: 'UTC' }).format(when);
const gregorian = when.toISOString().slice(0, 10);

const STATUS = { done: ['✅', 'تمام‌شده', 'ok'], doing: ['🔄', 'در حال انجام', 'wip'], todo: ['⏳', 'مانده', 'todo'], partial: ['⚠️', 'جزئی', 'warn'] };
const chip = (k) => { const [i, t, c] = STATUS[k] || STATUS.todo; return `<span class="chip ${c}">${i} ${t}</span>`; };
const table = (head, rows, opts = {}) => `<table><thead><tr>${head.map((h) => `<th>${esc(h)}</th>`).join('')}</tr></thead><tbody>${rows
  .map((r) => `<tr>${r.map((c, i) => `<td${opts.ltr?.includes(i) ? ' class="ltr"' : ''}>${typeof c === 'object' && c !== null ? c.html : esc(c)}</td>`).join('')}</tr>`).join('')}</tbody></table>`;
const list = (items) => `<ul>${items.map((i) => `<li>${esc(i)}</li>`).join('')}</ul>`;
const section = (n, title, body) => `<section><h2><span class="num">${n}</span>${esc(title)}</h2>${body}</section>`;

const doneCount = data.phases.filter((p) => p.status === 'done').length;
const doingCount = data.phases.filter((p) => p.status === 'doing' || p.status === 'partial').length;
const percent = Math.round(((doneCount + doingCount * 0.5) / data.phases.length) * 100);

const t = data.tests;
const html = `<!doctype html><html lang="fa" dir="rtl"><head><meta charset="utf-8"><title>${isFinal ? 'گزارش نهایی پروژه' : 'گزارش مرحله ' + phaseNo}</title>
<style>
@font-face{font-family:Vazirmatn;font-weight:400;src:url(data:font/woff2;base64,${font('Vazirmatn-Regular.woff2')}) format('woff2')}
@font-face{font-family:Vazirmatn;font-weight:700;src:url(data:font/woff2;base64,${font('Vazirmatn-Bold.woff2')}) format('woff2')}
@page{size:A4;margin:18mm 14mm 18mm 14mm}
*{box-sizing:border-box}
body{font-family:Vazirmatn,sans-serif;font-size:10.5pt;line-height:1.85;color:#1b2430;margin:0}
h1{font-size:22pt;margin:0 0 4px;color:#0b3d62}
.sub{color:#5b6775;margin-bottom:18px}
.cover{border-bottom:3px solid #0b3d62;padding-bottom:12px;margin-bottom:18px}
h2{font-size:14pt;color:#0b3d62;border-bottom:1px solid #d5dde5;padding-bottom:4px;margin:22px 0 10px;break-after:avoid}
h2 .num{display:inline-block;background:#0b3d62;color:#fff;border-radius:50%;width:24px;height:24px;line-height:24px;text-align:center;font-size:10pt;margin-left:8px}
section{break-inside:auto}
table{width:100%;border-collapse:collapse;margin:8px 0;font-size:9.5pt;break-inside:auto}
tr{break-inside:avoid}
th{background:#eaf1f7;text-align:right;font-weight:700}
th,td{border:1px solid #cfd9e3;padding:4px 8px;vertical-align:top}
td.ltr,.ltr,code,pre{direction:ltr;text-align:left;unicode-bidi:plaintext;font-family:'DejaVu Sans Mono',Menlo,monospace;font-size:8.8pt}
pre{background:#f3f6f9;border:1px solid #d9e1e8;border-radius:6px;padding:8px 10px;white-space:pre-wrap;word-break:break-all;margin:6px 0}
code{background:#f0f3f6;padding:0 3px;border-radius:3px}
ul{margin:4px 0;padding-right:20px}
.chip{display:inline-block;padding:0 8px;border-radius:10px;font-size:9pt;white-space:nowrap}
.chip.ok{background:#dff5e4;color:#14692b}.chip.wip{background:#fff2cc;color:#8a6100}.chip.todo{background:#e8ecf0;color:#4b5967}.chip.warn{background:#ffe3d6;color:#9a3d12}
.bar{height:14px;background:#e3e9ef;border-radius:7px;overflow:hidden;margin:6px 0}
.bar i{display:block;height:100%;background:#1f8f4e}
.kpis{display:flex;gap:10px;margin:8px 0}.kpi{flex:1;border:1px solid #cfd9e3;border-radius:8px;padding:6px 10px;text-align:center}
.kpi b{display:block;font-size:16pt;color:#0b3d62}.kpi span{font-size:9pt;color:#5b6775}
.box{background:#fff8e6;border:1px solid #f0d58a;border-radius:8px;padding:8px 12px}
  .shots{display:flex;flex-wrap:wrap;gap:8px}
  .shots figure{width:48.5%;margin:0;break-inside:avoid}
  .shots img{width:100%;border:1px solid #cbd5e1;border-radius:6px}
  .shots figcaption{font-size:10px;color:#475569;text-align:center;margin:2px 0 8px}
</style></head><body>
<div class="cover">
<h1>${isFinal ? 'گزارش نهایی جامع پروژه' : 'گزارش پیشرفت — مرحله ' + phaseNo}: ${esc(data.title)}</h1>
<div class="sub">${esc(jalali)} &nbsp;|&nbsp; <span class="ltr">${gregorian}</span></div>
</div>

${section(2, 'خلاصه مدیریتی', `<p>${esc(data.summary)}</p>`)}

${section(3, 'وضعیت کلی پروژه', `
<div class="bar"><i style="width:${percent}%"></i></div><p>پیشرفت کل پروژه: <b>${percent}٪</b> (${doneCount} مرحله از ${data.phases.length} مرحله تمام شده)</p>
${table(['مرحله', 'نام', 'وضعیت'], data.phases.map((p, i) => [i + 1, p.name, { html: chip(p.status) }]))}`)}

${section(4, 'چک‌لیست وظایف این مرحله', table(['وظیفه', 'وضعیت', 'توضیح'], data.tasks.map((x) => [x.task, { html: chip(x.status) }, x.note || ''])))}

${section(5, 'ماژول‌ها و فایل‌های اصلی', table(['مسیر', 'توضیح'], data.modules, { ltr: [0] }))}

${section(6, 'Endpointهای جدید API', table(['متد', 'مسیر', 'توضیح'], data.endpoints, { ltr: [0, 1] }))}

${section(7, 'تغییرات دیتابیس', table(['Migration', 'جداول', 'توضیح'], data.db, { ltr: [0] }))}

${section(8, 'نتیجه تست‌ها', `
<div class="kpis"><div class="kpi"><b>${t.total}</b><span>تعداد تست</span></div><div class="kpi"><b>${t.passed}</b><span>پاس</span></div><div class="kpi"><b>${t.failed}</b><span>رد</span></div><div class="kpi"><b>${t.skipped}</b><span>Skip</span></div><div class="kpi"><b>${t.coverage_total}٪</b><span>Coverage کل</span></div></div>
${table(['ماژول', 'Coverage'], t.coverage.map((c) => [c[0], c[1] + '٪']), { ltr: [0] })}
<p>${esc(t.note)}</p>`)}

${section(9, 'نحوه اجرا و بررسی', data.run.map((r) => `<p>${esc(r.title)}</p><pre>${raw(r.cmd)}</pre>`).join(''))}

${data.screens ? section('★', 'تصاویر پنل (اسکرین‌شات از اجرای واقعی با API و PostgreSQL)', `<div class="shots">${data.screens.map(([f, cap]) => `<figure><img src="data:image/png;base64,${fs.readFileSync(path.join(root, 'docs', 'reports', 'screens', f)).toString('base64')}"><figcaption>${esc(cap)}</figcaption></figure>`).join('')}</div>`) : ''}

${section(10, 'تصمیم‌های فنی و دلیل آن‌ها', table(['تصمیم', 'دلیل'], data.decisions))}

${section(11, 'مشکلات، ریسک‌ها و بدهی‌های فنی', table(['مورد', 'شرح'], data.risks))}

${section(12, 'نیازمندی‌ها از کارفرما برای مرحله بعد', `<div class="box">${list(data.client_needs)}</div>`)}

${section(13, 'برنامه مرحله بعد', list(data.next_plan))}
</body></html>`;

const htmlPath = path.join(outDir, `${isFinal ? 'final' : 'phase-' + nn}-report.html`);
const pdfPath = path.join(outDir, `${isFinal ? 'final' : 'phase-' + nn}-report.pdf`);
fs.writeFileSync(htmlPath, html);

(async () => {
  const { chromium } = require('playwright');
  const browser = await chromium.launch();
  const page = await browser.newPage();
  await page.goto('file://' + htmlPath);
  await page.evaluate(() => document.fonts.ready);
  await page.pdf({
    path: pdfPath, format: 'A4', printBackground: true, displayHeaderFooter: true,
    headerTemplate: '<span></span>',
    footerTemplate: '<div style="width:100%;font-size:8px;color:#777;text-align:center"><span class="pageNumber"></span> / <span class="totalPages"></span></div>',
    margin: { top: '18mm', bottom: '18mm', left: '14mm', right: '14mm' },
  });
  await browser.close();
  console.log('wrote', path.relative(root, pdfPath));
})().catch((e) => { console.error(e); process.exit(1); });
