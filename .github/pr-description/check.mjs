// Checks that a pull request's description fills in the sections of
// .github/pull_request_template.md that it must: ELI5, What Changed, Why,
// Testing and AI Disclosure. It looks for words under each heading, not at
// how good they are, and never asks for ticked boxes.
//
// Run by .github/workflows/pr-description.yml with the description in BODY,
// the template's address in TEMPLATE_URL and the job summary's file in
// GITHUB_STEP_SUMMARY. The description is untrusted: it is never printed to
// the log, where a line of it could pass for a workflow command.

import { appendFileSync } from 'node:fs';
import { pathToFileURL } from 'node:url';

// Every heading of the template, so that one section ends where the next
// begins, with the other names people give them.
export const SECTIONS = {
  eli5: { title: 'ELI5', aliases: ['eli5', 'explain like im five', 'tldr', 'tl dr'], hint: 'the change in plain language' },
  changed: { title: 'What Changed', aliases: ['what changed', 'whats changed', 'changes', 'change'], hint: 'what users saw before, what they see now, and what changed in the code' },
  why: { title: 'Why', aliases: ['why', 'motivation', 'why this change'], hint: 'the problem and why you chose this approach' },
  issue: { title: 'Linked Issue', aliases: ['linked issue', 'linked issues', 'related issue', 'related issues', 'issue', 'issues'] },
  visual: { title: 'Visual Proof', aliases: ['visual proof', 'screenshots', 'screenshot', 'screen recording', 'demo'] },
  testing: { title: 'Testing', aliases: ['testing', 'tests', 'test', 'test plan', 'verification', 'how tested', 'how was this tested'], hint: 'steps reviewers can repeat, the targeted tests you ran, and the platforms you tried' },
  perf: { title: 'Performance', aliases: ['performance', 'perf'] },
  risk: { title: 'Risk', aliases: ['risk', 'risks'] },
  ai: { title: 'AI Disclosure', aliases: ['ai disclosure', 'ai usage', 'ai use', 'use of ai'], hint: 'AI tools or models you used and what they helped with, or `None`' },
  review: { title: 'Review', aliases: ['review', 'review focus', 'reviewer notes'] },
  upstream: { title: 'Agent skill upstream boundary', aliases: ['agent skill upstream boundary'] },
  notes: { title: 'Notes', aliases: ['notes', 'additional notes', 'other notes'] },
  checklist: { title: 'Checklist', aliases: ['checklist'] },
};

export const REQUIRED = ['eli5', 'changed', 'why', 'testing', 'ai'];

const aliasToKey = new Map();
for (const [key, s] of Object.entries(SECTIONS)) for (const a of s.aliases) aliasToKey.set(a, key);

// Lowercase words only, so that "### What changed:" and "## What Changed ##"
// name the same section.
const words = (t) => t.toLowerCase().replace(/[’']/g, '').replace(/[^\p{L}\p{N}]+/gu, ' ').trim();

// The template's own text, which counts as empty when left as it is.
const PREFILL = new Set(['none, because', '**level:**']);
const BOX = /^[-*+]\s+\[[ xX]\]\s+/;

// Splits the description into the lines under each known heading. HTML
// comments go first, and one left open hides the rest, as GitHub shows it.
// A heading in fenced code is text, and any other heading ends a section.
export function parse(body) {
  const text = (body ?? '').replace(/\r\n?/g, '\n').replace(/<!--[\s\S]*?(?:-->|$)/g, '');
  const sections = new Map();
  let cur = [];
  let fence = null;
  for (const line of text.split('\n')) {
    if (fence) {
      cur.push(line);
      if (fence.test(line)) fence = null;
      continue;
    }
    const f = line.match(/^ {0,3}(`{3,}|~{3,})/);
    if (f) {
      fence = new RegExp(`^ {0,3}${f[1][0]}{${f[1].length},}\\s*$`);
      cur.push(line);
      continue;
    }
    const atx = line.match(/^ {0,3}#{1,6}\s+(.*?)(?:\s+#+)?\s*$/);
    const bold = line.match(/^\s*\*\*([^*]+?)\*\*\s*:?\s*$/);
    const key = (atx || bold) && aliasToKey.get(words((atx || bold)[1]));
    if (key) {
      if (!sections.has(key)) sections.set(key, { heading: (atx || bold)[1].replace(/:$/, ''), lines: [] });
      cur = sections.get(key).lines;
    } else if (atx) {
      cur = [];
    } else {
      cur.push(line);
    }
  }
  return sections;
}

// Whether the lines hold something a person wrote: a letter or digit in any
// script, or a link, beyond the template's prefill and boxes.
function written(lines) {
  return lines.some((l) => {
    const t = l.trim();
    if (!t || PREFILL.has(t.toLowerCase()) || BOX.test(t)) return false;
    return /[\p{L}\p{N}]/u.test(t) || /https?:\/\//.test(t);
  });
}

export function check(body) {
  const sections = parse(body);
  const missing = [];
  const found = [];
  for (const key of REQUIRED) {
    const s = sections.get(key);
    if (!s) missing.push({ key, empty: false });
    else if (!written(s.lines)) missing.push({ key, empty: true });
    else found.push({ key, heading: s.heading });
  }
  return { pass: missing.length === 0, missing, found };
}

export function summary(result, templateURL) {
  if (result.pass) return '### PR description: the required template sections are filled in\n';
  const n = result.missing.length;
  const out = [
    `### PR description: ${n} template section${n > 1 ? 's' : ''} to fill in`,
    '',
    'This check reads only the pull request description. Edit the description and it runs again; no new push is needed.',
    '',
  ];
  for (const m of result.missing) {
    const s = SECTIONS[m.key];
    out.push(`- **## ${s.title}**: ${m.empty ? 'write under this heading' : 'add this heading with'} ${s.hint}.`);
  }
  const renamed = result.found.filter((f) => f.heading !== SECTIONS[f.key].title);
  if (renamed.length) {
    out.push('', 'Found: ' + renamed.map((f) => `## ${SECTIONS[f.key].title} (as “${f.heading}”)`).join(', ') + '.');
  }
  out.push('', `The headings and prompts are in [the pull request template](${templateURL}). Text inside \`<!-- -->\` comments does not count.`);
  return out.join('\n') + '\n';
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const result = check(process.env.BODY);
  const text = summary(result, process.env.TEMPLATE_URL);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, text);
  if (result.pass) {
    console.log('The required template sections are filled in.');
  } else {
    const names = result.missing.map((m) => SECTIONS[m.key].title).join(', ');
    console.log(`::error title=PR description::Fill in these template sections: ${names}. See the job summary.`);
    process.exitCode = 1;
  }
}
