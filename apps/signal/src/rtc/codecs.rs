//! Codec caps for the MVP media set (TKT-207b scope: Opus + VP8/H.264).
//!
//! The list is built here rather than taken from
//! `mediasoup::supported_rtp_capabilities::get_supported_rtp_capabilities()`,
//! because that helper advertises the full mediasoup set (PCMU/PCMA/VP9/AV1,
//! multi-channel Opus, …). ADR-022's MVP pins audio to Opus and video to
//! VP8 + H.264, and a router's advertised capabilities are what clients
//! negotiate against — advertising codecs the MVP does not carry is a
//! capability the SFU would then have to honour.

use std::num::{NonZeroU8, NonZeroU32};

use mediasoup::prelude::{
    MimeTypeAudio, MimeTypeVideo, RtcpFeedback, RtpCodecCapability, RtpCodecParametersParameters,
};

/// Opus clock rate (Hz).
const OPUS_CLOCK_RATE: u32 = 48_000;
/// Stereo Opus, matching the mediasoup reference capability.
const OPUS_CHANNELS: u8 = 2;
/// RTP video clock rate (Hz).
const VIDEO_CLOCK_RATE: u32 = 90_000;

/// The MVP media codec capabilities: Opus (audio), VP8 and H.264 (video).
#[must_use]
pub fn mvp_media_codecs() -> Vec<RtpCodecCapability> {
    vec![opus(), vp8(), h264()]
}

/// Opus — mandatory-to-implement WebRTC audio codec.
#[must_use]
pub fn opus() -> RtpCodecCapability {
    RtpCodecCapability::Audio {
        mime_type: MimeTypeAudio::Opus,
        preferred_payload_type: None,
        clock_rate: NonZeroU32::new(OPUS_CLOCK_RATE).expect("48 kHz is non-zero"),
        channels: NonZeroU8::new(OPUS_CHANNELS).expect("2 channels is non-zero"),
        parameters: RtpCodecParametersParameters::default(),
        rtcp_feedback: vec![RtcpFeedback::Nack, RtcpFeedback::TransportCc],
    }
}

/// VP8 — broad-compatibility video codec, simulcast-ready.
#[must_use]
pub fn vp8() -> RtpCodecCapability {
    RtpCodecCapability::Video {
        mime_type: MimeTypeVideo::Vp8,
        preferred_payload_type: None,
        clock_rate: NonZeroU32::new(VIDEO_CLOCK_RATE).expect("90 kHz is non-zero"),
        parameters: RtpCodecParametersParameters::default(),
        rtcp_feedback: video_feedback(),
    }
}

/// H.264 — hardware-decode video codec.
///
/// `level-asymmetry-allowed=1` mirrors the mediasoup reference capability and is
/// what lets an endpoint negotiate a different level in each direction.
#[must_use]
pub fn h264() -> RtpCodecCapability {
    RtpCodecCapability::Video {
        mime_type: MimeTypeVideo::H264,
        preferred_payload_type: None,
        clock_rate: NonZeroU32::new(VIDEO_CLOCK_RATE).expect("90 kHz is non-zero"),
        parameters: RtpCodecParametersParameters::from([("level-asymmetry-allowed", 1_u32.into())]),
        rtcp_feedback: video_feedback(),
    }
}

/// RTCP feedback set shared by the video codecs.
fn video_feedback() -> Vec<RtcpFeedback> {
    vec![
        RtcpFeedback::Nack,
        RtcpFeedback::NackPli,
        RtcpFeedback::CcmFir,
        RtcpFeedback::GoogRemb,
        RtcpFeedback::TransportCc,
    ]
}

#[cfg(test)]
mod tests {
    // `MimeType` and `RtpCodecParametersParametersValue` are deliberately not in
    // `mediasoup::prelude` (0.28.1's prelude re-exports the *codec capability*
    // surface, not these two discriminants), so the test reaches them through
    // `mediasoup::types` — the crate re-exports `mediasoup-types` wholesale.
    use mediasoup::types::rtp_parameters::{MimeType, RtpCodecParametersParametersValue};

    use super::*;

    #[test]
    fn mvp_set_is_opus_vp8_h264() {
        let codecs = mvp_media_codecs();
        assert_eq!(codecs.len(), 3, "MVP carries exactly three codecs");

        let opus = codecs
            .iter()
            .find(|codec| codec.mime_type() == MimeType::Audio(MimeTypeAudio::Opus));
        assert!(opus.is_some(), "Opus must be in the MVP set");

        let vp8 = codecs
            .iter()
            .find(|codec| codec.mime_type() == MimeType::Video(MimeTypeVideo::Vp8));
        assert!(vp8.is_some(), "VP8 must be in the MVP set");

        let h264 = codecs
            .iter()
            .find(|codec| codec.mime_type() == MimeType::Video(MimeTypeVideo::H264));
        assert!(h264.is_some(), "H.264 must be in the MVP set");
    }

    #[test]
    fn no_codec_outside_the_mvp_set_is_advertised() {
        let codecs = mvp_media_codecs();
        let extra: Vec<_> = codecs
            .iter()
            .filter(|codec| {
                !matches!(
                    codec.mime_type(),
                    MimeType::Audio(MimeTypeAudio::Opus)
                        | MimeType::Video(MimeTypeVideo::Vp8)
                        | MimeType::Video(MimeTypeVideo::H264)
                )
            })
            .collect();
        assert!(
            extra.is_empty(),
            "MVP must not advertise codecs outside Opus/VP8/H.264: {extra:?}"
        );
    }

    #[test]
    fn h264_allows_level_asymmetry() {
        let codec = h264();
        assert_eq!(
            codec.parameters().get("level-asymmetry-allowed"),
            Some(&RtpCodecParametersParametersValue::Number(1)),
            "H.264 must allow level asymmetry"
        );
    }
}
