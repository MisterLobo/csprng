import { Module } from '@nestjs/common';
import { ProvisionalController } from './provisional.controller';

/** Gateway module for provisional-guest web activation (TKT-051e). */
@Module({
  controllers: [ProvisionalController],
})
export class ProvisionalModule {}
