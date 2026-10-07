// Forbidden fixture: grouped import reaching l1 (TKT-207a AC37)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: grouped import reaching l1
import { l1, otherModule } from '@csprng/crypto';

export function forbiddenGroupedImport(): void {
  // This function exists only to make the import reachable.
  l1.someFunction();
}
