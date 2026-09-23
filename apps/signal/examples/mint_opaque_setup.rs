//! Mint a dev-only OPAQUE `ServerSetup` file (TKT-162 Phase 1).
//!
//! Usage:
//! ```sh
//! cargo run -p signal --example mint_opaque_setup -- /run/signal/opaque-setup.bin
//! ```
//!
//! Writes raw `ServerSetup::serialize` bytes with `0600` permissions and
//! refuses to overwrite an existing file (rotating a live file invalidates
//! every enrollment bound to the old setup — that must be explicit, never a
//! re-run accident). Dev-only: no KV, no ceremony, no prod wiring.
//!
//! The program prints the path only — never the bytes.

use std::env;
use std::fs;
use std::path::Path;

use signal::auth::opaque::VerifierStore;

fn main() {
    let path = env::args().nth(1).unwrap_or_else(|| {
        eprintln!("usage: mint_opaque_setup <output-path>");
        std::process::exit(2);
    });
    if Path::new(&path).exists() {
        eprintln!("refusing to overwrite existing file: {path}");
        std::process::exit(2);
    }
    let store = VerifierStore::new();
    fs::write(&path, store.export_setup()).unwrap_or_else(|e| {
        eprintln!("failed to write {path}: {e}");
        std::process::exit(1);
    });
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&path, fs::Permissions::from_mode(0o600)).unwrap_or_else(|e| {
            eprintln!("failed to chmod 600 {path}: {e}");
            std::process::exit(1);
        });
    }
    println!(
        "wrote fresh OPAQUE setup to {path} (dev-only; adopting it rotates the setup — re-enroll all users)"
    );
}
