const nextJest = require('next/jest.js');

const createJestConfig = nextJest({
  dir: './',
});

const config = {
  displayName: '@csprng/web',
  preset: '../../jest.preset.js',
  transform: {
    '^(?!.*\\.(js|jsx|ts|tsx|css|json)$)': '@nx/react/plugins/jest',
  },
  moduleFileExtensions: ['ts', 'tsx', 'js', 'jsx'],
  moduleNameMapper: {
    // Jest 30 + @nx/jest: the resolver's TypeScript-paths fallback is skipped
    // entirely (resolver.js rethrows on jestMajorVersion >= 30), so the
    // `@/*` paths from tsconfig.json never resolve. Map them explicitly —
    // without this, any suite whose import graph touches a `@/` path fails
    // to run (TKT-125l).
    '^@/(.*)$': '<rootDir>/src/$1',
    '^@csprng/crypto-wasm$': '<rootDir>/../../crates/crypto/pkg/csprng_crypto.js',
  },
  coverageDirectory: '../../coverage/apps/web',
  testEnvironment: 'jsdom',
};

const jestConfig = createJestConfig(config);

module.exports = async () => {
  const resolved = await jestConfig();
  // Disable SWC path alias resolution — handled by Nx jest resolver.
  for (const value of Object.values(resolved.transform)) {
    if (Array.isArray(value) && value[1]?.resolvedBaseUrl) {
      value[1] = { ...value[1], resolvedBaseUrl: undefined };
    }
  }
  return resolved;
};
