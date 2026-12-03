// Tests of check.mjs: node --test .github/pr-description/check.test.mjs

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { check, summary } from './check.mjs';

const template = readFileSync(new URL('../pull_request_template.md', import.meta.url), 'utf8');

const missing = (body) => check(body).missing.map((m) => m.key);

const filled = `## ELI5
Videos open in a tab.
## What Changed
x
## Why
y
## Testing
z
## AI Disclosure
None
`;

test('a filled description passes', () => {
  assert.equal(check(filled).pass, true);
});

test('the template as it comes asks for every required section', () => {
  assert.deepEqual(check(template).missing, [
    { key: 'eli5', empty: true },
    { key: 'changed', empty: true },
    { key: 'why', empty: true },
    { key: 'testing', empty: true },
    { key: 'ai', empty: true },
  ]);
});

test('the template filled in only where required passes', () => {
  const body = template
    .replace('## ELI5\n', '## ELI5\n\nVideos open in a tab.\n')
    .replace('## What Changed\n', '## What Changed\n\nx\n')
    .replace('## Why\n', '## Why\n\ny\n')
    .replace('## Testing\n', '## Testing\n\nRUN=TestVideo scripts/test.sh\n')
    .replace('## AI Disclosure\n', '## AI Disclosure\n\nNone\n');
  assert.equal(check(body).pass, true);
});

test('an empty or missing description asks for every section', () => {
  assert.deepEqual(missing(''), ['eli5', 'changed', 'why', 'testing', 'ai']);
  assert.deepEqual(missing(undefined), ['eli5', 'changed', 'why', 'testing', 'ai']);
});

test('headings inside comments do not count', () => {
  assert.equal(check(`<!--\n${filled}-->\n`).pass, false);
});

test('a comment left open hides the rest', () => {
  assert.deepEqual(missing(filled.replace('## Testing', '<!-- ## Testing')), ['testing', 'ai']);
});

test('text only in a comment under a heading counts as empty', () => {
  assert.deepEqual(check(filled.replace('\ny\n', '\n<!-- y -->\n')).missing, [{ key: 'why', empty: true }]);
});

test('headings inside fenced code do not count', () => {
  assert.equal(check('```md\n' + filled + '```\n').pass, false);
  assert.equal(check('~~~~\n' + filled + '~~~~\n').pass, false);
  assert.equal(check('````\n```\n' + filled + '````\n').pass, false);
});

test('fenced code under a heading is content', () => {
  assert.equal(check(filled.replace('\nz\n', '\n```sh\nRUN=TestVideo scripts/test.sh\n```\n')).pass, true);
});

test('heading variants and other names count', () => {
  const body = '# eli5:\r\nShort.\r\n### what changed:\r\n修复了视频预览。\r\n**Why**\r\n用户需要它。\r\n## Verification ##\r\nmacOS\r\n## AI disclosure\r\nNone\r\n';
  const r = check(body);
  assert.equal(r.pass, true);
  assert.deepEqual(r.found.map((f) => f.heading), ['eli5', 'what changed', 'Why', 'Verification', 'AI disclosure']);
});

test('an indented or quoted heading is not one', () => {
  assert.deepEqual(missing(filled.replace('## Why', '    ## Why')), ['why']);
  assert.deepEqual(missing(filled.replace('## Why', '> ## Why')), ['why']);
});

test('unticked or ticked boxes alone count as empty', () => {
  assert.deepEqual(missing(filled.replace('\nz\n', '\n- [ ] I tested the change by hand where applicable\n- [x] I added tests\n')), ['testing']);
});

test('the prefill counts as empty', () => {
  assert.deepEqual(missing(filled.replace('\nNone\n', '\nNone, because\n')), ['ai']);
  assert.deepEqual(missing(filled.replace('\nNone\n', '\n**Level:** <!-- Low, Medium, or High -->\n')), ['ai']);
});

test('a link alone is content', () => {
  assert.equal(check(filled.replace('\nx\n', '\nhttps://example.com/v.mp4\n')).pass, true);
});

test('an unknown heading ends a section', () => {
  assert.deepEqual(missing(filled.replace('## Why\ny', '## Why\n## Summary\ny')), ['why']);
});

test('optional sections are never asked for', () => {
  assert.equal(check(filled + '## Review\n## Notes\n## Checklist\n- [ ] The PR is small and focused\n').pass, true);
});

test('a repeated heading adds to the first', () => {
  assert.equal(check(filled.replace('\ny\n', '\n\n## Why\ny\n')).pass, true);
});

// The description of #330 on 2026-12-03, before the check existed.
const pr330 = `Open a local video in Explorer to preview it in a workspace tab. Opening it again keeps the same tab, and a split gets its own player. Video files have a distinct icon in the tree and tabs.

The system webview requests byte ranges from a loopback listener scoped to the file. Closing the tab or project releases the player and listener. Recognized extensions include MP4, M4V, MOV, WebM, OGV, MKV, AVI, MPG/MPEG and 3GP/3G2. Playback depends on system codecs.

## Verification

- Checked playback, pause and seeking in a real macOS window with MP4, M4V, MOV, WebM, MPG, 3GP and 3G2 samples.
- The macOS player rejected the MKV sample and reported an incorrect duration for the AVI sample. OGV playback and Windows/Linux playback were not exercised.
- Focused tests passed for file recognition, icons, MIME types, tab reuse, splits and range requests. The repository lint script passed.
`;

test('#330 is asked for the four sections it lacks, and its summary says so', () => {
  const url = 'https://github.com/sorrycc/Mayoi/blob/main/.github/pull_request_template.md';
  assert.equal(summary(check(pr330), url), `### PR description: 4 template sections to fill in

This check reads only the pull request description. Edit the description and it runs again; no new push is needed.

- **## ELI5**: add this heading with the change in plain language.
- **## What Changed**: add this heading with what users saw before, what they see now, and what changed in the code.
- **## Why**: add this heading with the problem and why you chose this approach.
- **## AI Disclosure**: add this heading with AI tools or models you used and what they helped with, or \`None\`.

Found: ## Testing (as “Verification”).

The headings and prompts are in [the pull request template](${url}). Text inside \`<!-- -->\` comments does not count.
`);
});

test('#330 rearranged under the template headings passes', () => {
  const [intro, verification] = pr330.split('## Verification\n');
  const body = `## ELI5\n\nVideos in the workspace open in their own tab.\n\n## What Changed\n\n${intro}\n## Why\n\n视频文件此前只能用外部播放器打开。\n\n## Testing\n${verification}\n## AI Disclosure\n\nNone\n`;
  assert.equal(check(body).pass, true);
  assert.equal(summary(check(body), ''), '### PR description: the required template sections are filled in\n');
});

test('an empty section says to write under it', () => {
  assert.match(summary(check(filled.replace('\ny\n', '\n\n')), ''), /\*\*## Why\*\*: write under this heading/);
});
