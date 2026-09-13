use axum::Router as AxumRouter;
use loco_rs::prelude::*;
use std::net::SocketAddr;
use tonic::{async_trait, service::Interceptor, transport::Server};
use tonic_reflection::server::Builder as ReflectionBuilder;

use crate::{
    auth::service::OpaqueAuthService,
    grpc::{
        build_grpc_services, build_opaque_service,
        signal::opaque_auth_service_server::OpaqueAuthServiceServer,
    },
};

#[derive(Clone, Default)]
pub struct AuthInterceptor;

impl Interceptor for AuthInterceptor {
    fn call(
        &mut self,
        request: tonic::Request<()>,
    ) -> std::prelude::v1::Result<tonic::Request<()>, tonic::Status> {
        Ok(request)
    }
}

pub struct GrpcServerInitializer;

#[async_trait]
impl Initializer for GrpcServerInitializer {
    fn name(&self) -> String {
        "grpc-server-initializer".to_string()
    }

    async fn after_routes(&self, router: AxumRouter, _ctx: &AppContext) -> Result<AxumRouter> {
        let port = std::env::var("GRPC_PORT").unwrap_or_else(|_| "50051".to_string());
        let grpc_port = port
            .parse::<u16>()
            .map_err(|e| loco_rs::Error::string(&format!("invalid GRPC_PORT {port:?}: {e}")))?;
        tokio::spawn(async move {
            let (health_reporter, health_service, signal_service) = build_grpc_services();
            let opaque_service = build_opaque_service();

            health_reporter
                .set_serving::<crate::grpc::health::health_server::HealthServer<
                    tonic_health::server::HealthService,
                >>()
                .await;
            health_reporter.set_serving::<crate::grpc::signal::signal_server::SignalServer<crate::grpc::SignalService>>().await;
            health_reporter
                .set_serving::<OpaqueAuthServiceServer<OpaqueAuthService>>()
                .await;

            let descriptor_set = include_bytes!(concat!(env!("OUT_DIR"), "/descriptor.bin"));
            let reflection_service = ReflectionBuilder::configure()
                .register_encoded_file_descriptor_set(descriptor_set)
                .register_encoded_file_descriptor_set(tonic_reflection::pb::v1::FILE_DESCRIPTOR_SET)
                .build_v1()
                .expect("Failed to build reflection service");

            let grpc_addr = SocketAddr::from(([0, 0, 0, 0], grpc_port));
            println!("gRPC server listening on {grpc_port}");
            Server::builder()
                .layer(tonic::service::interceptor::InterceptorLayer::new(
                    AuthInterceptor,
                ))
                .add_service(health_service)
                .add_service(signal_service)
                .add_service(opaque_service)
                .add_service(reflection_service)
                .serve_with_shutdown(grpc_addr, loco_rs::boot::shutdown_signal())
                .await
                .unwrap();
        });
        Ok(router)
    }
}
