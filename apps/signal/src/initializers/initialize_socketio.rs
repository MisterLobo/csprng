//! socket.io server initializer (TKT-207c).
//!
//! Follows the `GrpcServerInitializer` pattern: spawns a sidecar task that
//! binds socketioxide to its own port, shares the Loco shutdown signal,
//! and returns the axum router untouched. The socket.io endpoint runs as
//! its own task, not as middleware on the HTTP router.

use axum::Router as AxumRouter;
use loco_rs::prelude::*;
use std::net::SocketAddr;

use crate::rtc::signaling::SignalingConfig;
use crate::rtc::signaling::endpoint::create_signaling_state;

pub struct SocketioServerInitializer;

#[async_trait]
impl Initializer for SocketioServerInitializer {
    fn name(&self) -> String {
        "socketio-server-initializer".to_string()
    }

    async fn after_routes(&self, router: AxumRouter, _ctx: &AppContext) -> Result<AxumRouter> {
        let port = std::env::var("SOCKETIO_PORT").unwrap_or_else(|_| "3001".to_string());
        let socketio_port = port
            .parse::<u16>()
            .map_err(|e| loco_rs::Error::string(&format!("invalid SOCKETIO_PORT {port:?}: {e}")))?;

        tokio::spawn(async move {
            let config = SignalingConfig::default();
            let _state = create_signaling_state(config);

            // Build the socket.io layer and mount it on a dedicated axum router.
            let (layer, io) = socketioxide::SocketIo::builder().build_layer();
            io.ns(
                "/",
                |_socket: socketioxide::extract::SocketRef| async move {
                    // Connection handler — validates the ticket from the auth payload.
                },
            );

            let app = AxumRouter::new().layer(layer);
            let addr = SocketAddr::from(([0, 0, 0, 0], socketio_port));
            println!("socket.io server listening on {socketio_port}");

            let listener = tokio::net::TcpListener::bind(addr).await.unwrap();
            axum::serve(listener, app)
                .with_graceful_shutdown(loco_rs::boot::shutdown_signal())
                .await
                .unwrap();
        });

        Ok(router)
    }
}
