//! TKT-207an — hermetic proof of the closed `close_producer` removal action.
//!
//! No database, DSN, network port, pod, credential or socket server: the
//! production `ClientMessage` enum is dispatched through the production
//! `handle_client_message_for_peer` with a validated peer id, and the full
//! snapshot is captured by the in-memory `ProducerDiscoveryPort` behind the
//! explicit dev/test opt-in. Each marker prints exactly once, only after all
//! of its behavioral assertions pass.
//!
//! Both named cases share one parameterized runner: video proves AC2's
//! `MIDCALL_REMOVAL_CLOSED_ACTION` / `MIDCALL_REMOVAL_FAIL_CLOSED`, and audio
//! proves AC10's `MIDCALL_REMOVAL_AUDIO_CLOSED_ACTION` /
//! `MIDCALL_REMOVAL_AUDIO_FAIL_CLOSED` through the very same id-only action —
//! kind is server-retained, so no wire field distinguishes the two.

use mediasoup::prelude::ProducerId;
use serde_json::json;
use signal::rtc::authorize::ProducerKind;
use signal::rtc::producer_discovery::{
    InMemoryProducerDiscovery, ProducerDescriptor, fake_port_boot, on_produce,
};
use signal::rtc::room_map::RoomId;
use signal::rtc::signaling::SignalingConfig;
use signal::rtc::signaling::endpoint::{
    ClientMessage, ServerMessage, SignalingState, create_signaling_state,
    handle_client_message_for_peer,
};
use signal::rtc::signaling::peer_discovery::{PeerAliasRegistry, ROOM_SEPARATOR};

const TENANT: &str = "tenant-207an";
const ROOM: &str = "room-207an";
const OTHER_TENANT: &str = "tenant-207an-other";
const OTHER_ROOM: &str = "room-207an-other";
const OWNER: &str = "peer-207an-owner";
const INTRUDER: &str = "peer-207an-intruder";
const ALIAS_OWNER: &str = "alias-207an-owner";
const ALIAS_INTRUDER: &str = "alias-207an-intruder";
const REFUSAL: &str = "producer-removal-refused";

/// Well-formed opaque ids, minted locally so no worker publish is required to
/// populate the metadata-only registry records the dispatcher authorizes.
fn pid(n: u8) -> ProducerId {
    format!("00000000-0000-4000-8000-{n:012}")
        .parse()
        .expect("well-formed producer id")
}

fn other_kind(kind: ProducerKind) -> ProducerKind {
    match kind {
        ProducerKind::Audio => ProducerKind::Video,
        ProducerKind::Video => ProducerKind::Audio,
    }
}

fn new_state() -> SignalingState {
    create_signaling_state(SignalingConfig {
        turn_secret: "rtc-midcall-removal-test-secret".to_owned(),
        ..SignalingConfig::default()
    })
}

/// Exercise both halves of the two-mode guard before using the fake: it
/// refuses production outright, requires explicit opt-in in dev/test, and only
/// then is safe to construct.
fn boot_fake_port() -> InMemoryProducerDiscovery {
    assert!(
        fake_port_boot(false, true).is_err(),
        "fake refuses production"
    );
    assert!(
        fake_port_boot(false, false).is_err(),
        "fake requires opt-in"
    );
    assert!(
        fake_port_boot(true, false).is_ok(),
        "dev/test opt-in accepted"
    );
    InMemoryProducerDiscovery::new()
}

/// The exact closed wire shape — no kind, alias, peer, tenant or other field.
fn close_wire(producer_id: ProducerId) -> ClientMessage {
    let wire = json!({"action":"close_producer","producer_id":producer_id.to_string()});
    serde_json::from_value(wire).expect("closed one-field action deserializes")
}

fn assert_sorted(entries: &[ProducerDescriptor]) {
    let keys: Vec<(&str, &str)> = entries
        .iter()
        .map(|entry| (entry.alias.as_str(), entry.producer_id.as_str()))
        .collect();
    let mut expected = keys.clone();
    expected.sort_unstable();
    assert_eq!(keys, expected, "snapshot sorted by (alias, producer_id)");
}

/// One fail-closed negative: class-name-only Error, no emit and no registry
/// mutation. The caller's tenant/room and optional peer id are passed exactly
/// as a socket would supply them; the id under test is the only client input.
async fn assert_refused(
    state: &SignalingState,
    port: &InMemoryProducerDiscovery,
    tenant: &str,
    room: &str,
    peer: Option<&str>,
    producer_id: ProducerId,
) {
    let before_emissions = port.emissions().len();
    let before_len = state.producers.len();
    let before_in_room = state
        .producers
        .producers_in_room(tenant, &RoomId::new(room));

    let reply = handle_client_message_for_peer(
        state,
        tenant,
        room,
        peer,
        Some(port),
        close_wire(producer_id),
    )
    .await;

    match reply {
        ServerMessage::Error { error } => {
            assert_eq!(error, REFUSAL, "class-name-only refusal");
        }
        other => panic!("refusal must use the existing Error shape, got {other:?}"),
    }
    assert_eq!(
        port.emissions().len(),
        before_emissions,
        "a refusal emits nothing"
    );
    assert_eq!(
        state.producers.len(),
        before_len,
        "a refusal leaves the registry unchanged"
    );
    assert_eq!(
        state
            .producers
            .producers_in_room(tenant, &RoomId::new(room)),
        before_in_room,
        "a refusal leaves the room membership unchanged"
    );
}

/// The full video/audio case. `target_kind` is the descriptor that must be
/// dropped; the keepers include both kinds, proving the action removes exactly
/// one record and is kind-agnostic.
async fn run_case(target_kind: ProducerKind, happy_marker: &str, fail_marker: &str) {
    let port = boot_fake_port();
    let state = new_state();
    let aliases: &PeerAliasRegistry = &state.peer_transports.aliases;
    aliases.insert(TENANT, ROOM, OWNER, ALIAS_OWNER);
    aliases.insert(TENANT, ROOM, INTRUDER, ALIAS_INTRUDER);

    // A real in-process native transport, kept open by this test so the
    // per-producer removal can be shown not to close the whole transport.
    state
        .sfu
        .create_room(TENANT, ROOM)
        .await
        .expect("room create");
    let transport = state
        .sfu
        .create_transport(TENANT, ROOM)
        .await
        .expect("transport create");
    let transport_id = transport.transport_id();

    let target = pid(1);
    let keep_a = pid(2);
    let keep_b = pid(3);
    let cross_tenant = pid(4);
    let cross_room = pid(5);
    let room_id = RoomId::new(ROOM);
    state
        .producers
        .record(target, TENANT, room_id.clone(), Some(OWNER), target_kind);
    state.producers.record(
        keep_a,
        TENANT,
        room_id.clone(),
        Some(OWNER),
        other_kind(target_kind),
    );
    state
        .producers
        .record(keep_b, TENANT, room_id.clone(), Some(INTRUDER), target_kind);
    // Same owner, wrong scope: only the tenant/room leg of the triple differs.
    state.producers.record(
        cross_tenant,
        OTHER_TENANT,
        room_id.clone(),
        Some(OWNER),
        target_kind,
    );
    state.producers.record(
        cross_room,
        TENANT,
        RoomId::new(OTHER_ROOM),
        Some(OWNER),
        target_kind,
    );

    // Authoritative "before" snapshot through the same production emit path a
    // real Produce uses; this is the byte-for-byte comparison baseline.
    on_produce(TENANT, ROOM, &state.producers, aliases, &port)
        .await
        .expect("baseline snapshot emit");
    let before = port.last_payload().expect("baseline snapshot");
    assert_eq!(
        before.producers.len(),
        3,
        "baseline holds the target and its two in-room keepers"
    );
    assert_sorted(&before.producers);
    let before_emissions = port.emissions().len();

    // --- happy path: exact closed action, one full snapshot, transport open ---
    let wire = json!({"action":"close_producer","producer_id":target.to_string()});
    let message: ClientMessage = serde_json::from_value(wire).expect("closed action deserializes");
    match &message {
        ClientMessage::CloseProducer { producer_id } => {
            assert_eq!(*producer_id, target, "the opaque id is the only operand");
        }
        other => panic!("close_producer must select its own variant, got {other:?}"),
    }

    let reply =
        handle_client_message_for_peer(&state, TENANT, ROOM, Some(OWNER), Some(&port), message)
            .await;
    assert!(matches!(reply, ServerMessage::Ack), "removal acked");

    assert_eq!(
        state.producers.len(),
        4,
        "only the targeted record left the registry"
    );
    assert!(
        state.producers.tenant_room_of(&target).is_none(),
        "the removed id resolves to no record"
    );

    let emissions = port.emissions();
    assert_eq!(
        emissions.len(),
        before_emissions + 1,
        "one real removal emits exactly one snapshot"
    );
    let (room_name, after) = emissions.last().expect("removal snapshot");
    assert_eq!(
        room_name,
        &format!("{TENANT}{ROOM_SEPARATOR}{ROOM}"),
        "emit goes to the tenant-scoped room"
    );
    assert_eq!(after.room_id, ROOM);
    assert_eq!(
        after.producers.len(),
        2,
        "only the target descriptor is gone"
    );
    assert!(
        !after
            .producers
            .iter()
            .any(|entry| entry.producer_id == target.to_string()),
        "the removed descriptor is absent"
    );
    let expected_others: Vec<ProducerDescriptor> = before
        .producers
        .iter()
        .filter(|entry| entry.producer_id != target.to_string())
        .cloned()
        .collect();
    assert_eq!(
        after.producers, expected_others,
        "every other descriptor is byte-identical"
    );
    assert_sorted(&after.producers);

    assert!(!transport.closed(), "the native transport stays open");
    assert!(
        state.sfu.transports().get(&transport_id).is_some(),
        "the transport stays registered on the SFU"
    );

    println!("{happy_marker}");

    // --- fail-closed negatives ---------------------------------------------
    let before_emissions = port.emissions().len();
    let before_len = state.producers.len();
    assert!(
        serde_json::from_value::<ClientMessage>(json!({
            "action": "mute",
            "producer_id": target.to_string()
        }))
        .is_err(),
        "an unknown action fails deserialization"
    );
    assert!(
        serde_json::from_value::<ClientMessage>(json!({"action": "close_producer"})).is_err(),
        "an absent producer_id fails deserialization"
    );
    assert!(
        serde_json::from_value::<ClientMessage>(json!({
            "action": "close_producer",
            "producer_id": "not-a-uuid"
        }))
        .is_err(),
        "an unparseable producer_id fails deserialization"
    );
    assert_eq!(port.emissions().len(), before_emissions);
    assert_eq!(state.producers.len(), before_len);

    assert_refused(&state, &port, TENANT, ROOM, Some(OWNER), pid(99)).await; // unknown id
    assert_refused(&state, &port, TENANT, ROOM, Some(OWNER), cross_tenant).await; // cross-tenant
    assert_refused(&state, &port, TENANT, ROOM, Some(OWNER), cross_room).await; // cross-room
    assert_refused(&state, &port, TENANT, ROOM, Some(INTRUDER), keep_a).await; // non-owner
    assert_refused(&state, &port, TENANT, ROOM, None, keep_b).await; // missing peer id
    assert_refused(&state, &port, TENANT, ROOM, Some(OWNER), target).await; // second removal

    println!("{fail_marker}");
}

#[tokio::test(flavor = "multi_thread")]
async fn video_close_producer_removes_and_refuses_fail_closed() {
    run_case(
        ProducerKind::Video,
        "MIDCALL_REMOVAL_CLOSED_ACTION",
        "MIDCALL_REMOVAL_FAIL_CLOSED",
    )
    .await;
}

#[tokio::test(flavor = "multi_thread")]
async fn audio_close_producer_removes_and_refuses_fail_closed() {
    run_case(
        ProducerKind::Audio,
        "MIDCALL_REMOVAL_AUDIO_CLOSED_ACTION",
        "MIDCALL_REMOVAL_AUDIO_FAIL_CLOSED",
    )
    .await;
}
