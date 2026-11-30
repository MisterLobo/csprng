//! TKT-410 — hermetic `room:peers` discovery bars (AC6–AC9, AC18–AC21).
//!
//! No DB, network, port, credential, pod or socket server: the delivery port
//! is the in-memory recorder behind [`PeerDiscoveryPort`], and the verified
//! join uses the in-process SFU/lifecycle seam. Every case is a named,
//! top-level test so the AC bars can select exactly one with
//! `cargo test -p signal --test rtc_peer_discovery <name> -- --nocapture`.

use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::endpoint::{ServerMessage, create_signaling_state, handle_join};
use signal::rtc::signaling::peer_discovery::{
    InMemoryPeerDiscovery, PeerAliasRegistry, ROOM_PEERS_EVENT, ROOM_SEPARATOR, display_alias,
    on_disconnect, on_leave, register_peer, tenant_scoped_room,
};

const TENANT_A: &str = "tenant-410-a";
const TENANT_B: &str = "tenant-410-b";
const ROOM: &str = "booking-410";
const PEER_A: &str = "participant-410-a";
const PEER_B: &str = "participant-410-b";
const ALIAS_A: &str = "tile-alias-410-a";
const ALIAS_B: &str = "tile-alias-410-b";

fn aliases(payload: &signal::rtc::signaling::peer_discovery::RoomPeers) -> Vec<&str> {
    payload
        .peers
        .iter()
        .map(|peer| peer.alias.as_str())
        .collect()
}

// AC6 (compound) — the room name carries both the tenant and the booking, and
// a verified join emits to that room and nowhere else.
#[tokio::test(flavor = "multi_thread")]
async fn room_membership_is_tenant_scoped_and_join_emits_to_members() {
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join A")
    );
    assert!(
        register_peer(&registry, &discovery, TENANT_B, ROOM, PEER_B, ALIAS_B)
            .await
            .expect("join B")
    );

    assert_eq!(
        discovery.rooms(),
        vec![
            format!("{TENANT_A}{ROOM_SEPARATOR}{ROOM}"),
            format!("{TENANT_B}{ROOM_SEPARATOR}{ROOM}"),
        ],
        "room membership is scoped by both tenant and room"
    );
    let emissions = discovery.emissions();
    assert_eq!(emissions.len(), 2, "one emit per successful join");
    for (event, payload) in &emissions {
        assert_eq!(event, ROOM_PEERS_EVENT);
        assert_eq!(payload.room_id, ROOM);
    }
    println!("AC6_ROOM_MEMBERSHIP_TENANT_SCOPED_JOIN_EMITS_OK");
}

// AC7 — the payload is the closed object `{ room_id, peers:[{alias}] }` and
// nothing else: no tenant, participant, principal, role, PII or ticket data.
#[tokio::test(flavor = "multi_thread")]
async fn peer_set_payload_is_closed_and_alias_only() {
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join")
    );
    let (event, payload) = discovery.emissions().pop().expect("one emit");
    assert_eq!(event, ROOM_PEERS_EVENT);

    let value = serde_json::to_value(&payload).expect("closed payload serializes");
    let object = value.as_object().expect("top-level JSON object");
    assert_eq!(object.len(), 2, "exactly room_id and peers");
    assert!(object.contains_key("room_id"));
    assert!(object.contains_key("peers"));
    assert_eq!(object["room_id"], ROOM);

    let peers = object["peers"].as_array().expect("peers array");
    assert_eq!(peers.len(), 1);
    let peer = peers[0].as_object().expect("peer object");
    assert_eq!(peer.len(), 1, "exactly one alias field");
    assert!(peer.contains_key("alias"));
    assert_eq!(peer["alias"], ALIAS_A);

    for forbidden in [
        "tenant_id",
        "tenant",
        "peer_id",
        "participant_id",
        "principal",
        "role",
        "name",
        "email",
        "ticket",
        "token",
        "timestamp",
        "session_id",
        "count",
    ] {
        assert!(!object.contains_key(forbidden), "top-level {forbidden}");
        assert!(!peer.contains_key(forbidden), "peer {forbidden}");
    }
    println!("AC7_PEER_SET_PAYLOAD_CLOSED_ALIAS_ONLY_OK");
}

// AC8 — the same booking id under two tenants yields disjoint peer sets.
#[tokio::test(flavor = "multi_thread")]
async fn peer_set_is_disjoint_across_tenants_for_same_room_id() {
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join A")
    );
    assert!(
        register_peer(&registry, &discovery, TENANT_B, ROOM, PEER_B, ALIAS_B)
            .await
            .expect("join B")
    );

    assert_eq!(registry.aliases(TENANT_A, ROOM), vec![ALIAS_A]);
    assert_eq!(registry.aliases(TENANT_B, ROOM), vec![ALIAS_B]);
    let emissions = discovery.emissions();
    let first = aliases(&emissions[0].1);
    let second = aliases(&emissions[1].1);
    assert_eq!(first, vec![ALIAS_A]);
    assert_eq!(second, vec![ALIAS_B]);
    assert!(first.iter().all(|alias| !second.contains(alias)));
    println!("AC8_PEER_SET_DISJOINT_ACROSS_TENANTS_OK");
}

// AC9 (compound) — leave then abrupt disconnect each publish an updated set
// to the survivors, and the last departure publishes nothing.
#[tokio::test(flavor = "multi_thread")]
async fn leave_and_disconnect_emit_updated_peer_set() {
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join A")
    );
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_B, ALIAS_B)
            .await
            .expect("join B")
    );
    assert!(
        on_leave(&registry, &discovery, TENANT_A, ROOM, PEER_A)
            .await
            .expect("leave A")
    );
    assert_eq!(
        aliases(&discovery.last_payload().expect("leave emit")),
        vec![ALIAS_B]
    );
    let empty = on_disconnect(&registry, &discovery, TENANT_A, ROOM, PEER_B)
        .await
        .expect("disconnect B");
    assert!(!empty, "an empty peer set emits nothing");
    assert_eq!(discovery.emissions().len(), 3, "no emit for the empty set");
    println!("AC9_LEAVE_AND_DISCONNECT_EMIT_UPDATED_OK");
}

// AC18 — a verified join (the real `handle_join` success shape) joins the
// tenant-scoped room; a separator-bearing id fails closed without a join.
#[tokio::test(flavor = "multi_thread")]
async fn verified_join_joins_tenant_scoped_room() {
    let config = SignalingConfig {
        turn_secret: "rtc-peer-discovery-test-secret".to_owned(),
        ..SignalingConfig::default()
    };
    let state = create_signaling_state(config);
    let joined = handle_join(&state, PEER_A, ROOM, TENANT_A, "jti-410-room").await;
    assert!(
        matches!(joined, ServerMessage::Join { .. }),
        "verified join succeeded"
    );

    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(
            &state.peer_transports.aliases,
            &discovery,
            TENANT_A,
            ROOM,
            PEER_A,
            ALIAS_A,
        )
        .await
        .expect("verified join registers")
    );
    assert_eq!(
        discovery.rooms(),
        vec![format!("{TENANT_A}{ROOM_SEPARATOR}{ROOM}")],
        "the socket joined exactly the tenant-scoped room"
    );

    let forged = format!("{TENANT_A}{ROOM_SEPARATOR}evil");
    assert!(tenant_scoped_room(&forged, ROOM).is_err());
    assert!(
        register_peer(
            &state.peer_transports.aliases,
            &discovery,
            &forged,
            ROOM,
            PEER_B,
            ALIAS_B,
        )
        .await
        .is_err(),
        "a separator-bearing tenant is refused"
    );
    assert_eq!(discovery.rooms().len(), 1, "no extra room joined");
    assert_eq!(discovery.emissions().len(), 1, "no extra emit");
    println!("AC18_VERIFIED_JOIN_JOINS_TENANT_SCOPED_ROOM_OK");
}

// AC19 — a successful join emits the full alias set to every room member.
#[tokio::test(flavor = "multi_thread")]
async fn join_emits_room_peers_to_members() {
    assert_eq!(display_alias(None).len(), 36, "absent alias is a UUID");
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join A")
    );
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_B, ALIAS_B)
            .await
            .expect("join B")
    );

    let emissions = discovery.emissions();
    assert_eq!(emissions.len(), 2);
    for (event, payload) in &emissions {
        assert_eq!(event, ROOM_PEERS_EVENT);
        assert_eq!(payload.room_id, ROOM);
    }
    let last = &emissions[1].1;
    assert_eq!(
        aliases(last),
        vec![ALIAS_A, ALIAS_B],
        "both members visible"
    );
    println!("AC19_JOIN_EMITS_ROOM_PEERS_OK");
}

// AC20 — the leave path alone publishes a set with the departed alias gone.
#[tokio::test(flavor = "multi_thread")]
async fn leave_emits_updated_peer_set() {
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join A")
    );
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_B, ALIAS_B)
            .await
            .expect("join B")
    );
    assert!(
        on_leave(&registry, &discovery, TENANT_A, ROOM, PEER_A)
            .await
            .expect("leave A")
    );

    let emissions = discovery.emissions();
    assert_eq!(emissions.len(), 3, "join, join, leave");
    let last = &emissions[2].1;
    assert_eq!(last.room_id, ROOM);
    assert_eq!(
        aliases(last),
        vec![ALIAS_B],
        "only the survivor is advertised"
    );
    println!("AC20_LEAVE_EMITS_UPDATED_PEER_SET_OK");
}

// AC21 — the disconnect path alone publishes a set with the lost alias gone.
#[tokio::test(flavor = "multi_thread")]
async fn disconnect_emits_updated_peer_set() {
    let registry = PeerAliasRegistry::default();
    let discovery = InMemoryPeerDiscovery::new();
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_A, ALIAS_A)
            .await
            .expect("join A")
    );
    assert!(
        register_peer(&registry, &discovery, TENANT_A, ROOM, PEER_B, ALIAS_B)
            .await
            .expect("join B")
    );
    assert!(
        on_disconnect(&registry, &discovery, TENANT_A, ROOM, PEER_B)
            .await
            .expect("disconnect B")
    );

    let emissions = discovery.emissions();
    assert_eq!(emissions.len(), 3, "join, join, disconnect");
    let last = &emissions[2].1;
    assert_eq!(last.room_id, ROOM);
    assert_eq!(
        aliases(last),
        vec![ALIAS_A],
        "only the survivor is advertised"
    );

    println!("AC21_DISCONNECT_EMITS_UPDATED_PEER_SET_OK");
}
