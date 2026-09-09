export default {
  displayName: 'gateway',
  preset: '../../jest.preset.js',
  testEnvironment: 'node',
  transform: {
    '^.+\\.[tj]s$': ['ts-jest', { tsconfig: '<rootDir>/tsconfig.spec.json' }],
  },
  moduleFileExtensions: ['ts', 'js'],
  coverageDirectory: '../../coverage/apps/gateway',
  collectCoverageFrom: [
    'src/**/*.ts',
    '!src/proto/**',
    '!src/**/*.spec.ts',
    '!src/main.ts',
  ],
};
