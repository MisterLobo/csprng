fn main() -> Result<(), Box<dyn std::error::Error>> {
    // Shared contracts (TKT-058): .proto sources live once at the repo-root
    // `proto/` (Buf module). Paths anchor on CARGO_MANIFEST_DIR so the build
    // script is independent of the Loco runtime CWD constraint (TKT-057);
    // no HTTP/Loco behavior changes here.
    let manifest_dir =
        std::env::var("CARGO_MANIFEST_DIR").expect("CARGO_MANIFEST_DIR not set");
    let proto_root = std::path::Path::new(&manifest_dir).join("../../proto");
    let signal_proto = proto_root.join("csprng/signal/v1/signal.proto");
    let opaque_proto = proto_root.join("csprng/signal/v1/opaque.proto");
    let health_proto = proto_root.join("grpc/health/v1/health.proto");

    // descriptor.bin stays a per-build artifact in Cargo OUT_DIR (gitignored
    // via root `target/` rule); it is never shared back into `proto/`.
    let out_dir = std::env::var("OUT_DIR").expect("OUT_DIR not set");
    let descriptor = std::path::Path::new(&out_dir).join("descriptor.bin");

    // tonic-build 0.14 split prost codegen into tonic-prost-build; same
    // builder surface (`build_server`/`build_client`/
    // `file_descriptor_set_path`), same descriptor.bin pipeline for
    // gRPC reflection.
    tonic_prost_build::configure()
        .build_server(true)
        .build_client(true)
        .file_descriptor_set_path(&descriptor)
        .compile_protos(
            &[
                signal_proto.clone(),
                opaque_proto.clone(),
                health_proto.clone(),
            ],
            &[proto_root],
        )?;

    // Re-run codegen only when the shared contracts change.
    println!("cargo:rerun-if-changed={}", signal_proto.display());
    println!("cargo:rerun-if-changed={}", opaque_proto.display());
    println!("cargo:rerun-if-changed={}", health_proto.display());
    Ok(())
}
