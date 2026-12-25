import { onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { useStepUp, StepUpCancelledError, isStepUpBlocked, stepUpBlockReason } from '@/composables/useStepUp'
import { extractI18nErrorMessage } from '@/utils/apiError'

/** Keep step-up tied to the open dialog, including on route changes. */
export function useDirectAccessWrite() {
  const stepUp = useStepUp()
  const { t } = useI18n()
  let disposed = false
  onBeforeUnmount(() => {
    disposed = true
    stepUp.onCancel()
  })

  function run<T>(write: () => Promise<T>) {
    return stepUp.run(async () => {
      if (disposed) throw new StepUpCancelledError()
      let result: T
      try {
        result = await write()
      } catch (error) {
        if (disposed) throw new StepUpCancelledError()
        throw error
      }
      if (disposed) throw new StepUpCancelledError()
      return result
    })
  }

  function message(error: unknown, fallback: string) {
    if (isStepUpBlocked(error)) {
      return stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
        ? t('stepUp.adminApiKeyForbidden')
        : t('stepUp.notEnabled')
    }
    return extractI18nErrorMessage(error, t, 'admin.directAccess.errors', fallback)
  }
  return { stepUp, run, message }
}
