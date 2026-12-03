## ELI5

<!-- Explain the change in plain language. -->

## What Changed

<!-- Describe what the user saw before, what they see now, and what changed in the code. -->

## Why

<!-- Explain the problem and why you chose this approach. -->

## Linked Issue

<!-- Link the issue if there is one. Use `Fixes #123` to close it on merge or `Refs #123` to reference it. -->

## Visual Proof

<!-- For UI or interaction changes, attach before-and-after screenshots or a short video. Show light and dark themes when colors change. If there is no visible change, write `N/A` with a brief reason. -->

## Testing

<!-- List steps reviewers can repeat, the targeted tests you ran, and the platforms you actually tried. Use `RUN=TestName scripts/test.sh` for focused app tests and add `-full` if the targeted tests start a shell. Include Remote SSH or WSL when tested. -->

- [ ] I tested the change by hand where applicable
- [ ] I added or updated tests, or explained why I didn’t
- [ ] I verified that new regression tests fail before the fix

## Performance

<!-- Describe the effect on speed, memory, or package size and how you checked it. Consider startup, typing, scrolling, large files, terminals, file watching, Git, language servers, and remote operations where relevant. Use `TestBudgets` for frame costs. Explain any budget increase in the same commit. -->

None, because

## Risk

<!-- Explain what could break, who would be affected, and how to roll back. Consider saved settings or state, plugin compatibility, platforms, keybindings, and remote hosts where relevant. -->

**Level:** <!-- Low, Medium, or High -->

## AI Disclosure

<!-- Name any AI tools or models you used and what they helped with, or write `None`. -->

## Review

<!-- Optional. Point reviewers to the parts that need the closest look. -->

## Agent skill upstream boundary

- [ ] Any upstream agent skill, prompt, script, or tooling material copied or adapted is listed with its source and license, or this is N/A

## Notes

<!-- Add any remaining context about security, macOS, Windows, Linux, Remote SSH, WSL, plugins, or compatibility with older settings and saved state. -->

## Checklist

- [ ] The PR is small and focused
- [ ] I explained what changed and why
- [ ] I described relevant risks and rollback
- [ ] I attached visual proof for UI changes or explained why it’s N/A
- [ ] I reviewed correctness, security, and performance, and checked UI changes against `docs/DESIGN.md`
- [ ] I considered platform, remote, path, and shortcut behavior where relevant
- [ ] `sh scripts/lint.sh` and relevant targeted tests pass
- [ ] User-facing changes have a bullet under `## Unreleased` in `CHANGELOG.md`
