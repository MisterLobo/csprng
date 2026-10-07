// Forbidden fixture: package-root-then-.l1 member access (TKT-207a AC40)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: package-root-then-.l1 member access
use csprng_crypto;

pub fn forbidden_package_root_l1() {
    let _ = csprng_crypto.l1::some_function();
}
