export default {
  displayName: 'gateway',
  preset: '../../jest.preset.js',
  testEnvironment: 'node',
  transform: {
    '^.+\\.[tj]s$': ['ts-jest', { tsconfig: '<rootDir>/tsconfig.spec.json' }],
  },
  moduleFileExtensions: ['ts', 'js'],
  // Pin the standard reporter: this install's default reporter resolution
  // silently yields a summary-only run, so `--verbose` prints no per-test
  // names (AC20/AC24 grep them). Harmless when resolution is healthy.
  reporters: ['default'],
  coverageDirectory: '../../coverage/apps/gateway',
  collectCoverageFrom: [
    'src/**/*.ts',
    '!src/proto/**',
    '!src/**/*.spec.ts',
    '!src/main.ts',
  ],
};
