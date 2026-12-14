<!-- Title must be a Conventional Commit. Into dev: squash-merge (the title becomes the commit). Promotion dev → stg: merge commit, never squash. prd takes no pull request: it moves by a push of a commit stg proved. -->

## What

<!-- One self-contained change. If this PR does two things, split it. -->

## Why

<!-- Link the issue that motivated it. -->

## Checklist

- [ ] `make check` green
- [ ] Every commit signed off (`git commit -s`, DCO)
- [ ] ≤400 changed lines (or a stated reason why not)
- [ ] Tests written first (TDD red step exists in history)
