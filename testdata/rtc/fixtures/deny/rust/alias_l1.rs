// Forbidden fixture: crate alias followed by .l1 (TKT-207a AC38)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: crate alias followed by .l1
use csprng_crypto as crypto;

pub fn forbidden_alias_l1() {
    let _ = crypto::l1::some_function();
}
