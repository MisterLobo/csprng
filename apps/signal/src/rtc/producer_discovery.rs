//! TKT-207aj — the closed `room:producers` advertisement plane.
//!
//! One new server-initiated socket event carries the authoritative in-room
//! producer set to a late joiner. Its payload is exactly
//! `{ room_id, producers: [{ alias, producer_id, kind }] }`: no tenant id, sub,
//! peer id, ticket, credential, SDP/ICE candidate or rtp parameter ever crosses
//! this boundary. It is not a `ServerMessage` variant and adds no field to the
//! byte-frozen `room:peers` payload or the Join ack.
//!
//! Every operand is server-side. `producer_id` comes only from
//! [`ProducerRegistry::producers_in_room`], `alias` only from
//! [`PeerAliasRegistry::alias_for`] on the owner peer recorded at Produce time,
//! and `kind` is the server-retained kind of the mediasoup producer. A producer
//! with no owner, or an owner with no alias in that room, is omitted rather
//! than emitted with a guessed or empty alias. The sort/dedup step makes each
//! full snapshot deterministic.
//!
//! Delivery is a sibling seam of `PeerDiscoveryPort`: the no-infra in-memory
//! port is an explicit dev/test opt-in and refuses production boot; the real
//! socket.io adapter lives in `signaling::endpoint` and emits to the
//! tenant-scoped room. `authorize_consume` stays the final admission gate —
//! this emitter never treats a client-supplied id as authoritative.

use std::sync::{Arc, Mutex, MutexGuard};

use async_trait::async_trait;
use mediasoup::prelude::ProducerId;
use serde::{Deserialize, Serialize};

use crate::rtc::authorize::{ProducerKind, ProducerRegistry};
use crate::rtc::room_map::RoomId;
use crate::rtc::signaling::debug_cause::debug_fatal_reason;
use crate::rtc::signaling::peer_discovery::{PeerAliasRegistry, tenant_scoped_room};

/// The one server-initiated event name. Not a `ServerMessage` variant.
pub const ROOM_PRODUCERS_EVENT: &str = "room:producers";

/// One advertised tile. The alias is the opaque key already published on
/// `room:peers`; the id is an opaque Signal-side producer identifier.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ProducerDescriptor {
    /// The owner peer's opaque tile alias.
    pub alias: String,
    /// An id taken verbatim from `producers_in_room`.
    pub producer_id: String,
    /// The server-retained closed track kind (`audio` or `video`).
    pub kind: ProducerKind,
}

/// The closed payload: exactly `{ room_id, producers }`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct RoomProducers {
    /// The room identifier already present on `room:peers`, never the tenant.
    pub room_id: String,
    /// The complete, sorted and deduplicated in-room producer set.
    pub producers: Vec<ProducerDescriptor>,
}

/// A discovery refusal. Messages are class names only: no producer id, peer
/// id, tenant value or payload is carried into a log line.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ProducerDiscoveryError {
    /// The in-memory fake refuses to boot in a production environment.
    ProductionRefused,
    /// The in-memory fake requires explicit dev/test opt-in.
    OptInRequired,
    /// The tenant/room pair cannot form a tenant-scoped room name.
    InvalidRoom,
}

impl std::fmt::Display for ProducerDiscoveryError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::ProductionRefused => {
                write!(f, "producer discovery: fake port refuses production boot")
            }
            Self::OptInRequired => write!(f, "producer discovery: fake port opt-in required"),
            Self::InvalidRoom => write!(f, "producer discovery: invalid tenant/room identity"),
        }
    }
}

impl std::error::Error for ProducerDiscoveryError {}

/// Boot guard for the in-memory fake. Production is refused outright — with
/// or without the debug flag — and dev/test requires explicit opt-in. The
/// real `debug_fatal_reason` seam is consulted so the fake shares the same
/// fail-closed posture that keeps raw causes out of production logs.
pub fn fake_port_boot(enabled: bool, is_production: bool) -> Result<(), ProducerDiscoveryError> {
    if is_production || debug_fatal_reason(enabled, is_production).is_some() {
        return Err(ProducerDiscoveryError::ProductionRefused);
    }
    if !enabled {
        return Err(ProducerDiscoveryError::OptInRequired);
    }
    Ok(())
}

/// The delivery seam: emit one full snapshot to the members of a tenant-scoped
/// room. The in-memory implementation is the no-infra dev/test mode; the real
/// socket.io implementation is the production mode.
#[async_trait]
pub trait ProducerDiscoveryPort: Send + Sync + std::fmt::Debug {
    /// Emit the closed snapshot to every member of the named room.
    async fn emit_producer_snapshot(&self, room: &str, payload: &RoomProducers);
}

/// Deterministic order for a full snapshot: `(alias, producer_id)`, with exact
/// duplicates collapsed. A snapshot is authoritative replacement state, so the
/// client can compare two emissions byte-for-byte.
pub(crate) fn sort_dedup_entries(entries: &mut Vec<ProducerDescriptor>) {
    entries.sort_by(|a, b| (&a.alias, &a.producer_id).cmp(&(&b.alias, &b.producer_id)));
    entries.dedup_by(|a, b| a.alias == b.alias && a.producer_id == b.producer_id);
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(|poison| poison.into_inner())
}

/// Build the complete snapshot from the two authoritative registries. No other
/// path can contribute a producer id or an alias.
#[must_use]
pub fn build_producer_snapshot(
    tenant_id: &str,
    room_id: &str,
    producers: &ProducerRegistry,
    aliases: &PeerAliasRegistry,
) -> RoomProducers {
    let room = RoomId::new(room_id);
    let mut entries = Vec::new();
    for producer_id in producers.producers_in_room(tenant_id, &room) {
        let Some((owner, kind)) = producers.production_of(&producer_id) else {
            continue;
        };
        let Some(owner) = owner else {
            continue;
        };
        let Some(alias) = aliases.alias_for(tenant_id, room_id, &owner) else {
            continue;
        };
        entries.push(ProducerDescriptor {
            alias,
            producer_id: producer_id.to_string(),
            kind,
        });
    }
    sort_dedup_entries(&mut entries);
    RoomProducers {
        room_id: room_id.to_owned(),
        producers: entries,
    }
}

fn room_name(tenant_id: &str, room_id: &str) -> Result<String, ProducerDiscoveryError> {
    tenant_scoped_room(tenant_id, room_id).map_err(|_| ProducerDiscoveryError::InvalidRoom)
}

/// Join emit point: a non-empty full snapshot only. A late joiner with nothing
/// to show receives no `room:producers` event at all.
pub async fn on_join(
    tenant_id: &str,
    room_id: &str,
    producers: &ProducerRegistry,
    aliases: &PeerAliasRegistry,
    discovery: &dyn ProducerDiscoveryPort,
) -> Result<bool, ProducerDiscoveryError> {
    let room = room_name(tenant_id, room_id)?;
    let payload = build_producer_snapshot(tenant_id, room_id, producers, aliases);
    if payload.producers.is_empty() {
        return Ok(false);
    }
    discovery.emit_producer_snapshot(&room, &payload).await;
    Ok(true)
}

/// Post-Produce emit point: the complete snapshot after a successful publish.
pub async fn on_produce(
    tenant_id: &str,
    room_id: &str,
    producers: &ProducerRegistry,
    aliases: &PeerAliasRegistry,
    discovery: &dyn ProducerDiscoveryPort,
) -> Result<(), ProducerDiscoveryError> {
    let room = room_name(tenant_id, room_id)?;
    let payload = build_producer_snapshot(tenant_id, room_id, producers, aliases);
    discovery.emit_producer_snapshot(&room, &payload).await;
    Ok(())
}

/// Removal emit point: the clearing snapshot, including the explicit empty
/// `{ room_id, producers: [] }` tombstone when the room's last producer is
/// gone. No other path emits an empty snapshot.
pub async fn on_removal(
    tenant_id: &str,
    room_id: &str,
    producers: &ProducerRegistry,
    aliases: &PeerAliasRegistry,
    discovery: &dyn ProducerDiscoveryPort,
) -> Result<(), ProducerDiscoveryError> {
    let room = room_name(tenant_id, room_id)?;
    let payload = build_producer_snapshot(tenant_id, room_id, producers, aliases);
    discovery.emit_producer_snapshot(&room, &payload).await;
    Ok(())
}

/// Removal emit with a removal-driven gate. The async disposal callers use
/// this instead of gating on the room lifecycle result: a refused leave
/// (`PeerNotInRoom`) still forgets stale producers, and those survivors need
/// the same clearing snapshot. Returns whether an emit actually happened.
pub async fn on_removal_if_any(
    removed: &[ProducerId],
    tenant_id: &str,
    room_id: &str,
    producers: &ProducerRegistry,
    aliases: &PeerAliasRegistry,
    discovery: &dyn ProducerDiscoveryPort,
) -> Result<bool, ProducerDiscoveryError> {
    if removed.is_empty() {
        return Ok(false);
    }
    on_removal(tenant_id, room_id, producers, aliases, discovery).await?;
    Ok(true)
}

/// No-infra recorder: captures room names and emitted snapshots so hermetic
/// tests assert the exact wire shape without a socket server, port, credential
/// or venue. Never wired by a production composer; [`fake_port_boot`] refuses
/// such a boot before any listener starts.
#[derive(Debug, Default, Clone)]
pub struct InMemoryProducerDiscovery {
    emitted: Arc<Mutex<Vec<(String, RoomProducers)>>>,
}

impl InMemoryProducerDiscovery {
    /// Construct the dev/test fake (explicit opt-in; call [`fake_port_boot`]
    /// with the runtime's production flag before using it).
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Every `(room, payload)` emitted, in order.
    #[must_use]
    pub fn emissions(&self) -> Vec<(String, RoomProducers)> {
        lock(&self.emitted).clone()
    }

    /// The most recently emitted payload, if any.
    #[must_use]
    pub fn last_payload(&self) -> Option<RoomProducers> {
        lock(&self.emitted)
            .last()
            .map(|(_, payload)| payload.clone())
    }
}

#[async_trait]
impl ProducerDiscoveryPort for InMemoryProducerDiscovery {
    async fn emit_producer_snapshot(&self, room: &str, payload: &RoomProducers) {
        lock(&self.emitted).push((room.to_owned(), payload.clone()));
    }
}

#[cfg(test)]
mod tests {
    use mediasoup::prelude::ProducerId;

    use super::*;
    use crate::rtc::authorize::producer_authorized_for;

    const TENANT: &str = "tenant-aj";
    const ROOM: &str = "room-aj";

    fn producer_id(n: u8) -> ProducerId {
        format!("00000000-0000-4000-8000-{n:012}")
            .parse()
            .expect("well-formed producer id")
    }

    fn descriptor(alias: &str, id: ProducerId, kind: ProducerKind) -> ProducerDescriptor {
        ProducerDescriptor {
            alias: alias.to_owned(),
            producer_id: id.to_string(),
            kind,
        }
    }

    #[test]
    fn snapshot_shape_is_closed() {
        let producers = ProducerRegistry::new();
        let aliases = PeerAliasRegistry::default();
        let id = producer_id(1);
        producers.record(
            id,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-a"),
            ProducerKind::Audio,
        );
        aliases.insert(TENANT, ROOM, "peer-a", "alias-a");

        assert_eq!(ROOM_PRODUCERS_EVENT, "room:producers");
        let payload = build_producer_snapshot(TENANT, ROOM, &producers, &aliases);
        let json = serde_json::to_value(&payload).expect("payload serializes");
        let object = json.as_object().expect("object payload");
        assert_eq!(object.len(), 2);
        assert!(object.contains_key("room_id"));
        assert!(object.contains_key("producers"));
        for forbidden in [
            "tenant_id",
            "sub",
            "peer_id",
            "ticket",
            "credential",
            "sdp",
            "rtp_parameters",
        ] {
            assert!(!object.contains_key(forbidden), "leaked {forbidden}");
        }
        assert_eq!(payload.room_id, ROOM);
        assert_eq!(payload.producers.len(), 1);

        let entry = serde_json::to_value(&payload.producers[0]).expect("entry serializes");
        let entry_object = entry.as_object().expect("object entry");
        assert_eq!(entry_object.len(), 3);
        assert_eq!(entry_object["kind"], "audio");
        assert!(
            serde_json::from_str::<ProducerDescriptor>(
                r#"{"alias":"a","producer_id":"p","kind":"screen"}"#
            )
            .is_err()
        );
        assert!(
            serde_json::from_str::<RoomProducers>(
                r#"{"room_id":"r","producers":[],"tenant_id":"leak"}"#
            )
            .is_err()
        );
        println!("ROOM_PRODUCERS_SHAPE_OK");
    }

    #[test]
    fn ids_only_from_registry_and_alias_for() {
        let producers = ProducerRegistry::new();
        let aliases = PeerAliasRegistry::default();
        let owned = producer_id(2);
        let no_owner = producer_id(3);
        let no_alias = producer_id(4);
        let guessed = producer_id(5);
        producers.record(
            owned,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-a"),
            ProducerKind::Video,
        );
        producers.record(
            no_owner,
            TENANT,
            RoomId::new(ROOM),
            None,
            ProducerKind::Audio,
        );
        producers.record(
            no_alias,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-without-alias"),
            ProducerKind::Audio,
        );
        producers.record(
            producer_id(6),
            "other-tenant",
            RoomId::new(ROOM),
            Some("peer-a"),
            ProducerKind::Audio,
        );
        producers.record(
            producer_id(7),
            TENANT,
            RoomId::new("other-room"),
            Some("peer-a"),
            ProducerKind::Audio,
        );
        aliases.insert(TENANT, ROOM, "peer-a", "alias-a");

        let payload = build_producer_snapshot(TENANT, ROOM, &producers, &aliases);
        assert_eq!(payload.producers.len(), 1);
        assert_eq!(payload.producers[0].producer_id, owned.to_string());
        assert_eq!(
            payload.producers[0].alias,
            aliases.alias_for(TENANT, ROOM, "peer-a").expect("alias")
        );
        assert_eq!(payload.producers[0].kind, ProducerKind::Video);
        for omitted in [no_owner, no_alias, guessed] {
            assert!(
                !payload
                    .producers
                    .iter()
                    .any(|entry| entry.producer_id == omitted.to_string()),
                "omitted id {omitted} leaked"
            );
        }
        println!("ROOM_PRODUCERS_SOURCE_OK");
    }

    #[tokio::test]
    async fn snapshot_sorted_deduped_on_join_and_produce() {
        let mut entries = vec![
            descriptor("z-alias", producer_id(10), ProducerKind::Audio),
            descriptor("a-alias", producer_id(11), ProducerKind::Video),
            descriptor("a-alias", producer_id(11), ProducerKind::Video),
        ];
        sort_dedup_entries(&mut entries);
        assert_eq!(entries.len(), 2);
        assert_eq!(entries[0].alias, "a-alias");
        assert_eq!(entries[1].alias, "z-alias");

        let producers = ProducerRegistry::new();
        let aliases = PeerAliasRegistry::default();
        let port = InMemoryProducerDiscovery::new();
        assert!(fake_port_boot(true, false).is_ok());

        // A join with no producers emits nothing.
        assert!(
            !on_join(TENANT, ROOM, &producers, &aliases, &port)
                .await
                .expect("join")
        );
        assert!(port.emissions().is_empty());

        let first = producer_id(12);
        let second = producer_id(13);
        producers.record(
            first,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-z"),
            ProducerKind::Audio,
        );
        producers.record(
            second,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-a"),
            ProducerKind::Video,
        );
        aliases.insert(TENANT, ROOM, "peer-z", "z-alias");
        aliases.insert(TENANT, ROOM, "peer-a", "a-alias");

        // The join now emits one complete, ordered snapshot.
        assert!(
            on_join(TENANT, ROOM, &producers, &aliases, &port)
                .await
                .expect("join")
        );
        // A successful Produce emits the full snapshot again, byte-identical.
        on_produce(TENANT, ROOM, &producers, &aliases, &port)
            .await
            .expect("produce");
        let emissions = port.emissions();
        assert_eq!(emissions.len(), 2);
        assert_eq!(emissions[0].0, format!("{TENANT}\u{1f}{ROOM}"));
        assert_eq!(emissions[0].1, emissions[1].1);
        let payload = &emissions[1].1;
        assert_eq!(payload.producers.len(), 2);
        assert_eq!(payload.producers[0].alias, "a-alias");
        assert_eq!(payload.producers[1].alias, "z-alias");
        println!("ROOM_PRODUCERS_SNAPSHOT_OK");
    }

    #[tokio::test]
    async fn removal_emits_clearing_tombstone() {
        let producers = ProducerRegistry::new();
        let aliases = PeerAliasRegistry::default();
        let port = InMemoryProducerDiscovery::new();
        let first = producer_id(14);
        let second = producer_id(15);
        producers.record(
            first,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-a"),
            ProducerKind::Audio,
        );
        producers.record(
            second,
            TENANT,
            RoomId::new(ROOM),
            Some("peer-a"),
            ProducerKind::Video,
        );
        aliases.insert(TENANT, ROOM, "peer-a", "alias-a");
        on_produce(TENANT, ROOM, &producers, &aliases, &port)
            .await
            .expect("produce");
        assert_eq!(port.last_payload().expect("snapshot").producers.len(), 2);

        let removed = producers.forget_by_owner(TENANT, ROOM, "peer-a");
        assert_eq!(removed.len(), 2);
        on_removal(TENANT, ROOM, &producers, &aliases, &port)
            .await
            .expect("removal");

        let last = port.last_payload().expect("tombstone");
        assert_eq!(last.room_id, ROOM);
        assert!(last.producers.is_empty());
        assert_eq!(port.emissions().len(), 2);
        println!("ROOM_PRODUCERS_TOMBSTONE_OK");
    }

    #[test]
    fn fake_port_refuses_production() {
        assert!(fake_port_boot(true, false).is_ok());
        assert_eq!(
            fake_port_boot(false, false),
            Err(ProducerDiscoveryError::OptInRequired)
        );
        assert_eq!(
            fake_port_boot(true, true),
            Err(ProducerDiscoveryError::ProductionRefused)
        );
        assert_eq!(
            fake_port_boot(false, true),
            Err(ProducerDiscoveryError::ProductionRefused)
        );
        assert!(debug_fatal_reason(true, true).is_some());
        assert!(debug_fatal_reason(false, true).is_none());
        println!("PRODUCER_PORT_TWO_MODES_OK");
    }

    #[test]
    fn client_guessed_id_refused_by_consume_gate() {
        let producers = ProducerRegistry::new();
        let aliases = PeerAliasRegistry::default();
        let room = RoomId::new(ROOM);
        let authorized = producer_id(16);
        producers.record(
            authorized,
            TENANT,
            room.clone(),
            Some("peer-a"),
            ProducerKind::Audio,
        );
        aliases.insert(TENANT, ROOM, "peer-a", "alias-a");

        assert!(producer_authorized_for(
            &producers,
            TENANT,
            &room,
            &authorized
        ));
        let guessed = producer_id(17);
        assert!(!producer_authorized_for(
            &producers, TENANT, &room, &guessed
        ));
        assert!(!producer_authorized_for(
            &producers,
            TENANT,
            &RoomId::new("other-room"),
            &authorized
        ));
        assert!(!producer_authorized_for(
            &producers,
            "other-tenant",
            &room,
            &authorized
        ));
        let payload = build_producer_snapshot(TENANT, ROOM, &producers, &aliases);
        assert_eq!(payload.producers.len(), 1);
        assert_eq!(payload.producers[0].producer_id, authorized.to_string());
        println!("CONSUME_FINAL_GATE_OK");
    }
}
