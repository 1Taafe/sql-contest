import { api, ApiError, get, type PasskeyInfo, type User } from './api'

/** WebAuthn needs a secure context (HTTPS or localhost) and PublicKeyCredential. */
export function passkeysSupported(): boolean {
  return typeof window !== 'undefined' &&
    window.isSecureContext === true &&
    typeof window.PublicKeyCredential !== 'undefined' &&
    !!navigator.credentials
}

function decodeBase64url(value: string): ArrayBuffer {
  const base64 = value.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64 + '='.repeat((4 - (base64.length % 4)) % 4)
  const binary = atob(padded)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes.buffer
}

function encodeBase64url(value: ArrayBuffer | null | undefined): string | undefined {
  if (!value) return undefined
  const bytes = new Uint8Array(value)
  let binary = ''
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i])
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '')
}

interface RawCredentialCreationOptions {
  publicKey?: Record<string, unknown>
  [key: string]: unknown
}

interface RawCredentialRequestOptions {
  publicKey?: Record<string, unknown>
  [key: string]: unknown
}

function prepareCreationOptions(raw: RawCredentialCreationOptions): PublicKeyCredentialCreationOptions {
  const pk = (raw.publicKey ?? raw) as Record<string, unknown>
  const user = pk.user as Record<string, unknown> | undefined
  const exclude = pk.excludeCredentials as Record<string, unknown>[] | undefined
  return {
    ...pk,
    challenge: decodeBase64url(String(pk.challenge)),
    ...(user ? { user: { ...user, id: decodeBase64url(String(user.id)) } } : {}),
    ...(Array.isArray(exclude)
      ? { excludeCredentials: exclude.map((c) => ({ ...c, id: decodeBase64url(String(c.id)) })) }
      : {}),
  } as unknown as PublicKeyCredentialCreationOptions
}

function prepareRequestOptions(raw: RawCredentialRequestOptions): PublicKeyCredentialRequestOptions {
  const pk = (raw.publicKey ?? raw) as Record<string, unknown>
  const allow = pk.allowCredentials as Record<string, unknown>[] | null | undefined
  return {
    ...pk,
    challenge: decodeBase64url(String(pk.challenge)),
    ...(Array.isArray(allow)
      ? { allowCredentials: allow.map((c) => ({ ...c, id: decodeBase64url(String(c.id)) })) }
      : {}),
  } as unknown as PublicKeyCredentialRequestOptions
}

function credentialToJSON(cred: PublicKeyCredential): Record<string, unknown> {
  const response = cred.response as AuthenticatorAttestationResponse & AuthenticatorAssertionResponse
  const authenticatorAttachment = (cred as PublicKeyCredential & { authenticatorAttachment?: string }).authenticatorAttachment
  const base = {
    id: cred.id,
    rawId: encodeBase64url(cred.rawId),
    type: cred.type,
    ...(authenticatorAttachment ? { authenticatorAttachment } : {}),
    clientExtensionResults: cred.getClientExtensionResults ? cred.getClientExtensionResults() : {},
  }
  if ('attestationObject' in response) {
    const att = response as AuthenticatorAttestationResponse & { getTransports?: () => string[] }
    const transports = typeof att.getTransports === 'function' ? att.getTransports() : undefined
    return {
      ...base,
      response: {
        clientDataJSON: encodeBase64url(att.clientDataJSON),
        attestationObject: encodeBase64url(att.attestationObject),
        ...(transports ? { transports } : {}),
      },
    }
  }
  const assertion = response as AuthenticatorAssertionResponse
  return {
    ...base,
    response: {
      clientDataJSON: encodeBase64url(assertion.clientDataJSON),
      authenticatorData: encodeBase64url(assertion.authenticatorData),
      signature: encodeBase64url(assertion.signature),
      ...(assertion.userHandle ? { userHandle: encodeBase64url(assertion.userHandle) } : {}),
    },
  }
}

function passkeyError(error: unknown): ApiError {
  if (error instanceof ApiError) return error
  if (error instanceof DOMException) {
    if (error.name === 'NotAllowedError' || error.name === 'AbortError') return new ApiError(0, 'passkey_cancelled')
    if (error.name === 'InvalidStateError') return new ApiError(409, 'passkey_exists')
    if (error.name === 'NotSupportedError' || error.name === 'SecurityError') return new ApiError(0, 'passkeys_unsupported')
  }
  return new ApiError(0, 'passkey_failed')
}

export async function createPasskey(): Promise<void> {
  if (!passkeysSupported()) throw new ApiError(0, 'passkeys_unsupported')
  const begin = await api<{ ceremony: string; options: RawCredentialCreationOptions }>('POST', '/auth/passkeys/register/begin', {})
  let credential: Credential | null
  try {
    credential = await navigator.credentials.create({ publicKey: prepareCreationOptions(begin.options) })
  } catch (error) {
    throw passkeyError(error)
  }
  if (!credential || !(credential instanceof PublicKeyCredential)) throw new ApiError(0, 'passkey_failed')
  await api(
    'POST',
    `/auth/passkeys/register/finish?ceremony=${encodeURIComponent(begin.ceremony)}`,
    credentialToJSON(credential),
  )
}

export async function loginWithPasskey(): Promise<User> {
  if (!passkeysSupported()) throw new ApiError(0, 'passkeys_unsupported')
  const begin = await api<{ ceremony: string; options: RawCredentialRequestOptions }>('POST', '/auth/passkeys/login/begin', {})
  let credential: Credential | null
  try {
    credential = await navigator.credentials.get({ publicKey: prepareRequestOptions(begin.options) })
  } catch (error) {
    throw passkeyError(error)
  }
  if (!credential || !(credential instanceof PublicKeyCredential)) throw new ApiError(0, 'passkey_invalid')
  return api<User>(
    'POST',
    `/auth/passkeys/login/finish?ceremony=${encodeURIComponent(begin.ceremony)}`,
    credentialToJSON(credential),
  )
}

export async function listPasskeys(): Promise<PasskeyInfo[]> {
  const res = await get<{ passkeys: PasskeyInfo[] }>('/auth/passkeys')
  return res.passkeys
}

export async function deletePasskey(id: number): Promise<void> {
  await api('DELETE', `/auth/passkeys/${id}`)
}

export async function dismissPasskeyPrompt(): Promise<void> {
  await api('POST', '/auth/passkeys/prompted', {})
}
