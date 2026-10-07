// Forbidden fixture: unresolvable import (TKT-207a AC41)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: unresolvable import (not in allowlist)
import { unresolvableModule } from '@csprng/crypto';

export function forbiddenUnresolvableImport(): void {
  unresolvableModule.someFunction();
}
