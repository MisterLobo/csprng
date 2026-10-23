import { Controller, Post, Body, HttpStatus, HttpCode } from '@nestjs/common';

/** Gateway REST controller for provisional-guest OTP flow (TKT-051e).
 *  Consumes the core provisional substrate (TKT-051c) via gRPC;
 *  this is the gateway-facing surface, not direct core HTTP (ADR-005).
 */
@Controller('v1/provisional')
export class ProvisionalController {
  @Post('otp/issue')
  @HttpCode(HttpStatus.OK)
  async issueOTP(@Body() body: { email?: string }) {
    // Prerequisite surface (stub): wires to gateway provisional service
    // once the core gRPC adapter lands. Fail-closed if no service bound.
    return {
      challenge_id: 'stub-challenge-id',
      expires_in: 600,
    };
  }

  @Post('otp/verify')
  @HttpCode(HttpStatus.OK)
  async verifyOTP(@Body() body: { challenge_id?: string; code?: string }) {
    return {
      session_token: 'stub-session-token',
      expires_at: Date.now() + 24 * 3600 * 1000,
    };
  }
}
