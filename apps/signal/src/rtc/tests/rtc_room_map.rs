//! Room → Router map (TKT-207b AC4).
//!
//! Proves ADR-022 D3's isolation boundary on the real map: one `Router` per
//! room, an unmapped room yields no router handle, a router id no room owns
//! yields no handle either, and two rooms never resolve to the same router.
//! The routers are created on real mediasoup workers.

#[path = "support.rs"]
mod support;

use signal::rtc::room_map::RouterLookupError;
use signal::rtc::{RoomRouterMap, Sfu};

/// A fresh room maps to a router, and the map reports it.
#[tokio::test(flavor = "multi_thread")]
async fn a_mapped_room_resolves_to_its_router() {
    let sfu = Sfu::new(support::loopback_config(1));

    let route = sfu
        .create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");

    assert_eq!(route.room_id().as_str(), "room-alpha");
    assert_eq!(sfu.rooms().room_count(), 1, "one room is mapped");

    let looked_up = sfu
        .router_for("tenant-1", "room-alpha")
        .expect("the room resolves");
    assert_eq!(
        looked_up.router_id(),
        route.router_id(),
        "the map returns the same router it recorded"
    );
    assert_eq!(
        looked_up.worker_id(),
        route.worker_id(),
        "the route remembers its worker"
    );

    println!(
        "router_not_found=false room={} router={} worker={}",
        looked_up.room_id(),
        looked_up.router_id(),
        looked_up.worker_id()
    );
}

/// An unmapped room yields **no router handle**, and the refusal is typed.
#[tokio::test(flavor = "multi_thread")]
async fn an_unmapped_room_yields_no_router() {
    let sfu = Sfu::new(support::loopback_config(1));
    sfu.create_room("tenant-1", "room-alpha")
        .await
        .expect("room is created");

    let refusal = sfu
        .router_for("tenant-1", "room-beta")
        .expect_err("an unmapped room must not yield a router");

    match &refusal {
        RouterLookupError::NoRouter { tenant_id, room_id } => {
            assert_eq!(room_id.as_str(), "room-beta", "the refusal names the room");
            assert_eq!(tenant_id, "tenant-1", "the refusal names the tenant");
        }
        other => panic!("expected NoRouter, got {other:?}"),
    }

    println!("no_router room=room-beta err={refusal}");
    assert!(
        refusal.to_string().contains("no_router"),
        "the refusal is self-describing: {refusal}"
    );
    assert_eq!(
        sfu.rooms().room_count(),
        1,
        "a refused lookup must not create anything"
    );
}

/// A router id no room owns yields no handle, through the reverse map.
#[tokio::test(flavor = "multi_thread")]
async fn an_unmapped_router_yields_no_handle() {
    let sfu = Sfu::new(support::loopback_config(1));
    let alpha = sfu
        .create_room("tenant-1", "room-alpha")
        .await
        .expect("alpha is created");
    let beta = sfu
        .create_room("tenant-1", "room-beta")
        .await
        .expect("beta is created");

    // A router that is mapped resolves to its owning room.
    let owner = sfu
        .rooms()
        .lookup_router(&alpha.router_id())
        .expect("a mapped router resolves");
    assert_eq!(owner.room_id().as_str(), "room-alpha");

    // Remove the room: its router id is now owned by nobody.
    assert!(
        sfu.rooms().remove_room("tenant-1", "room-alpha"),
        "the room is removed from the map"
    );

    let refusal = sfu
        .rooms()
        .lookup_router(&alpha.router_id())
        .expect_err("a router no room owns must not yield a handle");

    match &refusal {
        RouterLookupError::RouterNotOwned { router_id } => {
            assert_eq!(
                *router_id,
                alpha.router_id(),
                "the refusal names the router"
            );
        }
        other => panic!("expected RouterNotOwned, got {other:?}"),
    }

    println!("unmapped_router router={} err={refusal}", alpha.router_id());
    assert!(
        refusal.to_string().contains("unmapped_router"),
        "the refusal is self-describing: {refusal}"
    );
    assert!(
        sfu.router_for("tenant-1", "room-alpha").is_err(),
        "the removed room is gone from the forward map too"
    );
    assert_eq!(sfu.rooms().room_count(), 1, "beta is untouched");
    assert_eq!(
        sfu.router_for("tenant-1", "room-beta")
            .expect("beta resolves")
            .router_id(),
        beta.router_id(),
        "the surviving room still resolves to its own router"
    );
}

/// One `Router` per room: two rooms never share a router, and a room's second
/// create is refused rather than silently re-mapping it.
#[tokio::test(flavor = "multi_thread")]
async fn one_router_per_room() {
    let sfu = Sfu::new(support::loopback_config(1));

    let alpha = sfu
        .create_room("tenant-1", "room-alpha")
        .await
        .expect("alpha is created");
    let beta = sfu
        .create_room("tenant-1", "room-beta")
        .await
        .expect("beta is created");

    assert_ne!(
        alpha.router_id(),
        beta.router_id(),
        "two rooms must not share a router"
    );
    assert_eq!(sfu.rooms().room_count(), 2, "both rooms are mapped");

    let duplicate = sfu
        .create_room("tenant-1", "room-alpha")
        .await
        .expect_err("re-creating a room must be refused");
    println!("unmapped_router=false duplicate_create={duplicate}");

    assert_eq!(
        sfu.router_for("tenant-1", "room-alpha")
            .expect("alpha still resolves")
            .router_id(),
        alpha.router_id(),
        "the refused re-create left the original mapping intact"
    );
    assert_eq!(sfu.rooms().room_count(), 2, "no third entry appeared");
}

/// Every room on one worker still gets its own router, so packing rooms onto a
/// worker does not merge them.
#[tokio::test(flavor = "multi_thread")]
async fn rooms_pack_onto_one_worker_without_sharing_a_router() {
    let sfu = Sfu::new(support::loopback_config(4));

    let mut routers = Vec::new();
    for index in 0..3 {
        let room = format!("room-{index}");
        let route = sfu
            .create_room("tenant-1", &room)
            .await
            .expect("room is created");
        routers.push(route.router_id());
        println!(
            "router_not_found=false room={room} router={} worker={}",
            route.router_id(),
            route.worker_id()
        );
    }

    assert_eq!(
        sfu.worker_count(),
        1,
        "a bounded pool packs rooms onto one worker instead of one worker per room"
    );
    assert_eq!(sfu.rooms().room_count(), 3, "all three rooms are mapped");

    let mut unique = routers.clone();
    unique.sort();
    unique.dedup();
    assert_eq!(unique.len(), 3, "each room has a distinct router");
}

/// The map is empty until a room is created, and a lookup on an empty map
/// refuses — no implicit router, no lazy creation.
#[tokio::test(flavor = "multi_thread")]
async fn an_empty_map_refuses_every_lookup() {
    let map = RoomRouterMap::new();

    assert_eq!(map.room_count(), 0, "a new map holds nothing");
    let refusal = map
        .lookup("tenant-1", "room-alpha")
        .expect_err("an empty map yields no router");
    assert!(
        matches!(refusal, RouterLookupError::NoRouter { .. }),
        "expected NoRouter, got {refusal:?}"
    );
    println!("no_router empty_map=true err={refusal}");
}

/// A direct duplicate `create_room` on the map is refused, and the original
/// mapping is left intact — the old router id still resolves to the same room.
#[tokio::test(flavor = "multi_thread")]
async fn duplicate_create_is_refused_and_original_mapping_survives() {
    let pool = signal::rtc::WorkerPool::new(support::loopback_config(1));
    let worker_id = pool.spawn_worker().await.expect("worker spawns");
    let worker = pool.worker(worker_id).expect("worker handle");

    let map = RoomRouterMap::new();
    let route = map
        .create_room("tenant-1", "room-alpha", &worker, worker_id)
        .await
        .expect("room is created");
    let original_router_id = route.router_id();

    // Direct duplicate create on the map must be refused.
    let duplicate = map
        .create_room("tenant-1", "room-alpha", &worker, worker_id)
        .await
        .expect_err("duplicate create must be refused");
    println!("unmapped_router=false duplicate_create={duplicate}");

    // The original mapping is intact: the old router id still resolves to the
    // same room, and the room count is unchanged.
    let resolved = map
        .lookup_router(&original_router_id)
        .expect("original router still resolves");
    assert_eq!(
        resolved.room_id().as_str(),
        "room-alpha",
        "the original mapping survives"
    );
    assert_eq!(
        resolved.router_id(),
        original_router_id,
        "the original router id is unchanged"
    );
    assert_eq!(map.room_count(), 1, "no extra entry appeared");
}
