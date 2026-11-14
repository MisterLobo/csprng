// lint-staged config — runs on staged files in the pre-commit hook.
//
// Per-file `eslint --fix` + `prettier --write` (formatter last so it has the
// final word; `eslint-config-prettier` already prevents rule conflicts).
// NOTE: intentionally NO `nx affected` here — full-graph lint/test/typecheck
// on every commit is slow and defeats lint-staged's per-file purpose. Those
// heavier gates belong in CI (and optionally pre-push), not pre-commit.
export default {
  '*.{js,jsx,ts,tsx}': [
    'eslint --fix --ignore-pattern "**/*.spec.ts" --ignore-pattern "**/*.test.ts" --ignore-pattern "**/*.spec.tsx" --ignore-pattern "**/*.test.tsx"',
    'prettier --write',
  ],
  // Node-only (JS, .mjs/.cjs) files never satisfy typescript-eslint's projectService
  // (they live outside every tsconfig project) — lint them as untyped JS instead of
  // tsconfig: skip eslint, prettier-only formatting.
  '*.{mjs,cjs}': ['prettier --write'],
  '*.{json,md,mdx,css,html,yml,yaml}': ['prettier --write'],
};
