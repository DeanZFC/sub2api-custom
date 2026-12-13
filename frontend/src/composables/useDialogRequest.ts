import { readonly, shallowRef } from 'vue'

interface CommonOptions {
  title?: string
  confirmText?: string
  danger?: boolean
}

interface TextOptions extends CommonOptions {
  label: string
  initialValue?: string
  type?: 'text' | 'password'
  required?: boolean
  maxlength?: number
}

type Request =
  | { kind: 'confirm'; message: string; options: CommonOptions }
  | { kind: 'text'; message: string; options: TextOptions }

const request = shallowRef<Request | null>(null)
let resolveRequest: ((value: string | boolean | null) => void) | undefined

export const currentDialogRequest = readonly(request)

function openDialog(next: Request): Promise<string | boolean | null> {
  // A second trigger cannot answer a different operation's prompt.
  if (request.value) return Promise.resolve(null)
  return new Promise(resolve => {
    resolveRequest = resolve
    request.value = next
  })
}

export function answerDialog(value: string | boolean | null): void {
  const resolve = resolveRequest
  resolveRequest = undefined
  request.value = null
  resolve?.(value)
}

export async function requestConfirmation(message: string, options: CommonOptions = {}): Promise<boolean> {
  return (await openDialog({ kind: 'confirm', message, options })) === true
}

export async function requestText(message: string, options: TextOptions): Promise<string | null> {
  const result = await openDialog({ kind: 'text', message, options })
  return typeof result === 'string' ? result : null
}
