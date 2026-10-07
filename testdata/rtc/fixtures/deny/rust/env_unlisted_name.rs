// Forbidden fixture: unlisted environment name (TKT-207a AC43)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

pub fn forbidden_env_unlisted_name() {
    // DENY: unlisted environment name
    let _value = env::var("CSPRNG_RTC_UNLISTED_VAR").unwrap_or_default();
}
