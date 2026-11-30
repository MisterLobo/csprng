import nextEslintPluginNext from '@next/eslint-plugin-next';
import nx from '@nx/eslint-plugin';
import baseConfig from '../../eslint.config.mjs';

export default [
  { plugins: { '@next/next': nextEslintPluginNext } },
  ...nx.configs['flat/react-typescript'],
  ...baseConfig,
  {
    // TKT-277e: the generator's config files are not in tsconfig include,
    // so typescript-eslint's projectService cannot place them and fails
    // with a parsing error (the same drift that keeps `nx run web:lint`
    // red on the sibling app). Lint them without type info; the only
    // type-aware rule affected is no-deprecated. Follows the root
    // config's TKT-051e spec-override precedent.
    //
    // NAMED REMOVAL TRIGGER (TKT-277e remediation): delete this override
    // only when the root typescript-eslint projectService placement fault
    // is fixed repo-wide so that BOTH `nx run admin:lint` AND
    // `nx run web:lint` exit 0 without any per-file projectService:false
    // override (i.e. the generator files are placed by projectService or
    // excluded repo-wide, and the sibling app's lint is green). Verified
    // 2026-11-05: trigger NOT satisfied — `nx run web:lint` remains red
    // on the sibling app, so the override stays.
    files: ['next.config.js', 'postcss.config.mjs'],
    languageOptions: {
      parserOptions: {
        projectService: false,
      },
    },
    rules: {
      '@typescript-eslint/no-deprecated': 'off',
    },
  },
  {
    // TKT-277e remediation: apps/admin/tsconfig.json excludes
    // `src/**/*.spec.ts` from the app program (so `tsc --noEmit` stays
    // green), so projectService cannot place the jest spec files and
    // eslint fails them with a parsing error (the same repo-wide fault
    // the root config's TKT-051e override documents for apps/web).
    // Lint specs without type info; all non-type-aware rules still run.
    //
    // NAMED REMOVAL TRIGGER (same repo-wide trigger as above): delete
    // this override when the projectService placement fault is fixed
    // repo-wide so BOTH `nx run admin:lint` AND `nx run web:lint` exit
    // 0 with specs placed by projectService.
    files: [
      'src/**/*.spec.ts',
      'src/**/*.test.ts',
      'src/**/*.spec.tsx',
      'src/**/*.test.tsx',
    ],
    languageOptions: {
      parserOptions: {
        projectService: false,
      },
    },
    rules: {
      '@typescript-eslint/no-deprecated': 'off',
    },
  },
  {
    ignores: ['.next/**/*', '**/out-tsc'],
  },
];
