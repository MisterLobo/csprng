// Dev-only: emit a HS256 join ticket signed with the hermetic test key
// (signal::rtc::signaling::auth::TEST_JWT_KEY / TEST_JWT_KID) so the
// surface UI can be exercised against a real, dev-run signal runtime
// without the Core issuance path (which does not exist yet).
//
// Only compile with `CSPRNG_DEV_ISSUER=1`.
#![cfg_attr(not(test), forbid(unsafe_code))]

use signal::rtc::signaling::auth::{TicketClaims, build_test_jwt};
use std::env;

fn main() {
    let now = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .expect("clock")
        .as_secs();

    let tenant = env::var("CSPRNG_DEV_TENANT").unwrap_or_else(|_| "dev-tenant".to_owned());
    let room = env::var("CSPRNG_DEV_ROOM").unwrap_or_else(|_| "dev-room".to_owned());
    let peer = env::var("CSPRNG_DEV_PEER").unwrap_or_else(|_| "dev-peer".to_owned());

    let claims = TicketClaims {
        sub: peer.clone(),
        aud: room.clone(),
        tenant: tenant.clone(),
        jti: format!("dev-{tenant}-{room}-{peer}-{now}"),
        iat: now,
        exp: now + 60 * 60, // 1h
    };
    println!("{}", build_test_jwt(&claims));
}
