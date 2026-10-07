// Forbidden fixture: computed environment name (TKT-207a AC44)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

pub fn forbidden_env_computed_name() {
    // DENY: computed environment name
    let var_name = format!("CSPRNG_RTC_{}_VAR", "COMPUTED");
    let _value = env::var(&var_name).unwrap_or_default();
}
