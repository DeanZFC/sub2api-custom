import ovhIPv6 from './ovhIPv6'
import qqbot from './qqbot'
import accountPerformance from './accountPerformance'
import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import invoice from './invoice'
import coupon from './coupon'
import activities from './activities'

export default {
  ovhIPv6,
  ...qqbot,
 accountPerformance,
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  ...misc,
  invoice,
  coupon,
  activities,
}
