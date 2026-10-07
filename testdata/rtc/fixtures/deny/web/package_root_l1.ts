// Forbidden fixture: package-root-then-.l1 member access (TKT-207a AC40)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: package-root-then-.l1 member access
import '@csprng/crypto';

export function forbiddenPackageRootL1(): void {
  // @ts-ignore
  const crypto = await import('@csprng/crypto');
  crypto.l1.someFunction();
}
