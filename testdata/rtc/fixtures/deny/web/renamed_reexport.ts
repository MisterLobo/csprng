// Forbidden fixture: renamed re-export reaching l1 (TKT-207a AC39)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: renamed re-export reaching l1
export { l1 as renamedL1 } from '@csprng/crypto';

export function forbiddenRenamedReexport(): void {
  renamedL1.someFunction();
}
