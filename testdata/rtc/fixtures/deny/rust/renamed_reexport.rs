// Forbidden fixture: renamed re-export reaching l1 (TKT-207a AC39)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: renamed re-export reaching l1
pub use csprng_crypto::l1 as renamed_l1;

pub fn forbidden_renamed_reexport() {
    let _ = renamed_l1::some_function();
}
