// Forbidden fixture: unlisted environment name (TKT-207a AC43)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

export function forbiddenEnvUnlistedName(): void {
  // DENY: unlisted environment name
  const value = process.env.CSPRNG_RTC_UNLISTED_VAR ?? '';
}
