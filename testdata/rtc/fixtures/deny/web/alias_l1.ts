// Forbidden fixture: package alias followed by .l1 (TKT-207a AC38)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: package alias followed by .l1
import * as crypto from '@csprng/crypto';

export function forbiddenAliasL1(): void {
  crypto.l1.someFunction();
}
