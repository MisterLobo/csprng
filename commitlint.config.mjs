// commitlint config — Conventional Commits enforcement.
//
// Uses @commitlint/config-conventional defaults with no overrides:
// - type-enum: build, chore, ci, docs, feat, fix, perf, refactor, revert,
//   style, test
// - header-max-length: 100 (error); body/footer leading-blank are warnings.
// Merge/Revert commits need no custom `ignores`: commitlint's
// `defaultIgnores: true` (the default) already skips `Merge ...`, `Revert ...`,
// semver tags, and automatic merges.
export default { extends: ['@commitlint/config-conventional'] };
