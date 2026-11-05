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
    ignores: ['.next/**/*', '**/out-tsc'],
  },
];
