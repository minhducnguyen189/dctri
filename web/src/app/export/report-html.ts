import { safeUrl } from '../scans/safe-url';
import { Inline, Report, ReportTable, clean, joinLine } from './report';

/** The file's own styles: light and printable, because it is read outside dctri. */
const STYLES = `
body{font:15px/1.55 system-ui,"Segoe UI",sans-serif;max-width:1000px;margin:32px auto;padding:0 20px;color:#2b2420;background:#fff}
h1{font-size:24px;line-height:1.25;margin:0 0 6px;overflow-wrap:anywhere}
h1 code{font-size:20px}
h2{font-size:17px;margin:28px 0 8px;overflow-wrap:anywhere}
.sum{font-size:16px;font-weight:600;margin:0 0 10px}
dl{display:flex;flex-wrap:wrap;gap:4px 24px;margin:0;font-size:13.5px}
dl div{display:flex;gap:6px}
dt,th,.note,footer{color:#6b5a48}
dd{margin:0}
li{margin:4px 0}
.note{font-size:13px;margin:0 0 6px}
.wrap{overflow-x:auto}
table{border-collapse:collapse;width:100%;font-size:13.5px}
th,td{text-align:left;vertical-align:top;padding:7px 10px 7px 0;border-bottom:1px solid #ded5c6}
th{font-size:12.5px}
code{font:12.5px ui-monospace,Menlo,monospace;background:#f3eee4;padding:1px 4px;border-radius:4px;overflow-wrap:anywhere}
a{color:#2f5583}
.sev{display:inline-block;padding:1px 8px;border-radius:6px;font-size:12px;font-weight:700}
.critical{background:#c23b2f;color:#fff}
.high{background:#b8562a;color:#fff}
.medium{background:#e2b348}
.low{background:#3d5a80;color:#fff}
.unknown{background:#cfc5b5}
footer{margin-top:32px;font-size:12.5px}
@media print{body{margin:0;max-width:none}tr{break-inside:avoid}.sev{border:1px solid #2b2420;background:none;color:#2b2420}}
`;

const SEVERITY = /^(critical|high|medium|low|unknown)$/i;

/** The report as one HTML file that loads nothing and runs no scripts. */
export function reportHtml(r: Report): string {
  const title = r.title
    .map((p) => (typeof p === 'string' ? p : 'code' in p ? p.code : p.text))
    .join('');
  const steps = r.steps
    ? `<h2>${escape(r.steps.heading)}</h2>\n<ol>\n${r.steps.items
        .map((s) => `<li>${joinLine(s, escape, inline)}</li>`)
        .join('\n')}\n</ol>\n`
    : '';
  return `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>${escape(title)}</title>
<style>${STYLES}</style>
</head>
<body>
<h1>${joinLine(r.title, escape, inline)}</h1>
<p class="sum">${escape(r.summary)}</p>
<dl>${r.facts
    .map((f) => `<div><dt>${escape(f.label)}</dt><dd>${escape(f.value)}</dd></div>`)
    .join('')}</dl>
${steps}${r.tables.map(table).join('')}<footer>Made with dctri</footer>
</body>
</html>
`;
}

function table(t: ReportTable): string {
  const severity = t.columns.indexOf('Severity');
  const cell = (c: Inline, i: number) =>
    i === severity && typeof c === 'string' && SEVERITY.test(c)
      ? `<td><span class="sev ${c.toLowerCase()}">${c}</span></td>`
      : `<td>${inline(c)}</td>`;
  return `<h2>${escape(t.heading)}</h2>
${t.note ? `<p class="note">${escape(t.note)}</p>\n` : ''}<div class="wrap"><table>
<thead><tr>${t.columns.map((c) => `<th scope="col">${escape(c)}</th>`).join('')}</tr></thead>
<tbody>
${t.rows.map((r) => `<tr>${r.map(cell).join('')}</tr>`).join('\n')}
</tbody>
</table></div>
`;
}

function inline(c: Inline): string {
  if (typeof c === 'string') return escape(c);
  if ('code' in c) return c.code ? `<code>${escape(c.code)}</code>` : '';
  return safeUrl(c.url)
    ? `<a href="${escape(c.url)}" rel="noopener noreferrer">${escape(c.text)}</a>`
    : escape(c.text);
}

const ENTITIES: Record<string, string> = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
};

function escape(s: string): string {
  return clean(s).replace(/[&<>"']/g, (c) => ENTITIES[c]);
}
