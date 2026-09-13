//! gRPC server implementation for the signal runtime.

use std::collections::HashMap;

use tonic::{Request, Response, Status};
use tonic_health::server::{HealthReporter, health_reporter};
use tracing::info;

pub mod health {
    tonic::include_proto!("grpc.health.v1");
}

pub mod signal {
    tonic::include_proto!("csprng.signal.v1");
}

use signal::{
    EnrichRequest, EnrichResponse, EnrichedEntity, GraphQueryRequest, GraphQueryResponse,
    GraphResult, HealthCheckRequest as SignalHealthCheckRequest,
    HealthCheckResponse as SignalHealthCheckResponse,
    opaque_auth_service_server::OpaqueAuthServiceServer,
    signal_server::{Signal, SignalServer},
};

use crate::auth::service::OpaqueAuthService;

/// Signal service implementation for relation graph operations.
#[derive(Debug, Clone)]
pub struct SignalService;

#[tonic::async_trait]
impl Signal for SignalService {
    async fn enrich(
        &self,
        request: Request<EnrichRequest>,
    ) -> Result<Response<EnrichResponse>, Status> {
        let req = request.into_inner();
        info!(
            "Enrich request: query={}, entities={:?}",
            req.query, req.entity_ids
        );

        // Placeholder implementation - returns mock enriched entities
        let entities = req
            .entity_ids
            .iter()
            .map(|id| EnrichedEntity {
                id: id.clone(),
                r#type: "entity".to_string(),
                attributes: {
                    let mut attrs = HashMap::new();
                    attrs.insert("enriched".to_string(), "true".to_string());
                    attrs.insert("query".to_string(), req.query.clone());
                    attrs
                },
                score: 0.95,
            })
            .collect();

        Ok(Response::new(EnrichResponse { entities }))
    }

    async fn query(
        &self,
        request: Request<GraphQueryRequest>,
    ) -> Result<Response<GraphQueryResponse>, Status> {
        let req = request.into_inner();
        info!(
            "Graph query: query={}, limit={}, offset={}",
            req.query, req.limit, req.offset
        );

        // Placeholder implementation - returns mock results
        let results = (0..req.limit.min(10))
            .map(|i| GraphResult {
                id: format!("result-{}", i),
                r#type: "node".to_string(),
                properties: {
                    let mut props = HashMap::new();
                    props.insert("query".to_string(), req.query.clone());
                    props.insert("index".to_string(), i.to_string());
                    props
                },
            })
            .collect();

        Ok(Response::new(GraphQueryResponse {
            results,
            total_count: 100,
        }))
    }

    async fn health_check(
        &self,
        request: Request<SignalHealthCheckRequest>,
    ) -> Result<Response<SignalHealthCheckResponse>, Status> {
        let _req = request.into_inner();
        Ok(Response::new(SignalHealthCheckResponse {
            healthy: true,
            message: "Signal service is healthy".to_string(),
        }))
    }
}

/// Build the gRPC services: returns (HealthReporter, HealthServer, SignalServer)
pub fn build_grpc_services() -> (
    HealthReporter,
    tonic_health::pb::health_server::HealthServer<impl tonic_health::pb::health_server::Health>,
    SignalServer<SignalService>,
) {
    let (health_reporter, health_service) = health_reporter();
    let signal_service = SignalService;

    (
        health_reporter,
        health_service,
        SignalServer::new(signal_service),
    )
}

/// Build the OPAQUE PAKE service (TKT-070 Phase 2): thin handlers over the
/// existing `auth::opaque` + `token` logic. Served mesh-internally beside
/// `Signal`; the Gateway dials it in Phase 3.
pub fn build_opaque_service() -> OpaqueAuthServiceServer<OpaqueAuthService> {
    OpaqueAuthServiceServer::new(OpaqueAuthService::new())
}
