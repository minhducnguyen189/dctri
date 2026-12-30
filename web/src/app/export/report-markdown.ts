import { safeUrl } from '../scans/safe-url';
import { Inline, Report, ReportTable, clean, joinLine } from './report';

/** The report as GitHub-flavored Markdown. */
export function reportMarkdown(r: Report): string {
  const blocks = [
    `# ${joinLine(r.title, escape, inline)}`,
    escape(r.summary),
    r.facts.map((f) => `- ${escape(f.label)}: ${escape(f.value)}`).join('\n'),
  ];
  if (r.steps)
    blocks.push(
      `## ${escape(r.steps.heading)}`,
      r.steps.items.map((s, i) => `${i + 1}. ${joinLine(s, escape, inline)}`).join('\n'),
    );
  for (const t of r.tables) {
    blocks.push(`## ${escape(t.heading)}`);
    if (t.note) blocks.push(escape(t.note));
    blocks.push(table(t));
  }
  return blocks.join('\n\n') + '\n';
}

function table(t: ReportTable): string {
  const row = (cells: string[]) => `| ${cells.join(' | ')} |`;
  return [
    row(t.columns.map(escape)),
    row(t.columns.map(() => '---')),
    ...t.rows.map((r) => row(r.map(inline))),
  ].join('\n');
}

function inline(c: Inline): string {
  if (typeof c === 'string') return escape(c);
  if ('code' in c) {
    const code = clean(c.code);
    // A backtick would end the code early, so such a value is written as text.
    if (!code || code.includes('`')) return escape(code);
    return `\`${code.replace(/\|/g, '\\|')}\``;
  }
  return safeUrl(c.url) ? `[${escape(c.text)}](${linkTarget(c.url)})` : escape(c.text);
}

/** One line of plain text, without anything Markdown would act on. */
function escape(s: string): string {
  return clean(s).replace(/[\\`*_~[\]<>|&]/g, '\\$&');
}

/** Characters that would end the link or the table cell, percent-encoded. */
function linkTarget(url: string): string {
  return clean(url).replace(
    /[ ()<>|\\`]/g,
    (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0'),
  );
}
