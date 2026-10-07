// Forbidden fixture: computed environment name (TKT-207a AC44)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

export function forbiddenEnvComputedName(): void {
  // DENY: computed environment name
  const key = 'CSPRNG_RTC_COMPUTED_VAR';
  const value = process.env[key] ?? '';
}
