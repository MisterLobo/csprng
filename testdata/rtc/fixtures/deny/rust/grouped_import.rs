// Forbidden fixture: grouped import reaching l1 (TKT-207a AC37)
// This file is a negative test fixture and must be denied by the scanner.
// Do NOT import or use this module in production code.

// DENY: grouped import reaching l1
use csprng_crypto::{l1, other_module};

pub fn forbidden_grouped_import() {
    // This function exists only to make the import reachable.
    let _ = l1::some_function();
}
