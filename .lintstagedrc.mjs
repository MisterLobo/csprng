// lint-staged config — runs on staged files in the pre-commit hook.
//
// Per-file `eslint --fix` + `prettier --write` (formatter last so it has the
// final word; `eslint-config-prettier` already prevents rule conflicts).
// NOTE: intentionally NO `nx affected` here — full-graph lint/test/typecheck
// on every commit is slow and defeats lint-staged's per-file purpose. Those
// heavier gates belong in CI (and optionally pre-push), not pre-commit.
export default {
  '*.{js,jsx,ts,tsx,mjs,cjs}': ['eslint --fix', 'prettier --write'],
  '*.{json,md,mdx,css,html,yml,yaml}': ['prettier --write'],
};
