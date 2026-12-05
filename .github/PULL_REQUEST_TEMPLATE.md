# Pull request

## What this changes

<!-- One or two sentences. Link the issue if there is one: Closes #123 -->

## How it was tested

<!-- Real output, not intentions: commands run, test names, what you saw in the panel. -->

## Checklist

- [ ] `cd backend && pytest -q` passes locally
- [ ] `for f in scripts/*.sh; do bash -n "$f"; done` passes
- [ ] No secrets, `.env` values or live proxy links in the diff
- [ ] Docs updated in **both** languages when behaviour changed (`*.md` + `docs/*.fa.md`)
- [ ] No new numbers invented that the official MTProxy cannot measure
