import nx from '@nx/eslint-plugin';

export default [
  ...nx.configs['flat/base'],
  ...nx.configs['flat/typescript'],
  ...nx.configs['flat/javascript'],
  {
    ignores: [
      '**/dist',
      '**/out-tsc',
      '**/test-output',
      'testdata/rtc/fixtures/deny/',
      '**/eslint.config.mjs',
    ],
  },
  {
    files: ['**/*.ts', '**/*.tsx', '**/*.js', '**/*.jsx'],
    rules: {
      '@nx/enforce-module-boundaries': [
        'error',
        {
          enforceBuildableLibDependency: true,
          allow: ['^.*/eslint(\\.base)?\\.config\\.[cm]?[jt]s$'],
          depConstraints: [
            {
              sourceTag: '*',
              onlyDependOnLibsWithTags: ['*'],
            },
          ],
        },
      ],
    },
  },
  {
    files: [
      '**/*.ts',
      '**/*.tsx',
      '**/*.cts',
      '**/*.mts',
      '**/*.js',
      '**/*.jsx',
      '**/*.cjs',
      '**/*.mjs',
    ],
    languageOptions: {
      parserOptions: {
        projectService: true,
        allowDefaultProject: true,
      },
    },
    // Override or add rules here
    rules: {
      '@typescript-eslint/no-deprecated': 'error',
    },
  },
  {
    // TKT-051e: apps/web/tsconfig.json excludes `src/**/*.spec.ts` from the
    // app project (so `tsc --noEmit` stays green), so typescript-eslint's
    // projectService cannot place .spec.ts files in any project and fails
    // them with a parsing error. Lint the 051e spec without type info and
    // disable the one type-aware rule (no-deprecated needs parser services);
    // all other rules still run. Repo-wide .spec.ts lint coverage is a
    // pre-existing config fault (every web spec.ts hits this); covering all
    // specs is out of 051e scope — recorded in the TKT-051e decision log.
    // TKT-307b: the new bookings-list adapter spec is added to this same
    // narrow list so AC11 can lint it without a projectService parse error.
    // TKT-416c: the two auth route specs join this same list for the same
    // reason (web tsconfig excludes `src/**/*.spec.ts`).
    // TKT-416d: the single-flight, protected-request and sign-out specs
    // join this same narrow list so AC10's scoped eslint can lint them.
    files: [
      'apps/web/src/lib/provisional/api.spec.ts',
      'src/lib/provisional/api.spec.ts',
      'apps/web/src/lib/booking/list-bookings.spec.ts',
      'src/lib/booking/list-bookings.spec.ts',
      'apps/web/src/app/api/auth/session/route.spec.ts',
      'src/app/api/auth/session/route.spec.ts',
      'apps/web/src/app/api/auth/refresh/route.spec.ts',
      'src/app/api/auth/refresh/route.spec.ts',
      'apps/web/src/lib/auth/refresh.spec.ts',
      'src/lib/auth/refresh.spec.ts',
      'apps/web/src/lib/auth/refresh-single-flight.spec.ts',
      'src/lib/auth/refresh-single-flight.spec.ts',
      'apps/web/src/app/auth/signout.spec.ts',
      'src/app/auth/signout.spec.ts',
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
];
