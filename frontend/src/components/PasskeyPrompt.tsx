import { useState } from 'react'
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material'
import FingerprintIcon from '@mui/icons-material/Fingerprint'
import { useTranslation } from 'react-i18next'
import { errorText, useNotify } from '../util'
import { createPasskey, dismissPasskeyPrompt } from '../passkey'

/** One-time offer for new accounts to create a passkey right after first sign-in. */
export default function PasskeyPrompt({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation()
  const { notify } = useNotify()
  const [busy, setBusy] = useState<'create' | 'later' | null>(null)
  const [error, setError] = useState('')

  const create = async () => {
    if (busy) return
    setBusy('create')
    setError('')
    try {
      await createPasskey()
      notify(t('passkeys.created'))
      onDone()
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(null)
    }
  }

  const later = async () => {
    if (busy) return
    setBusy('later')
    try {
      await dismissPasskeyPrompt()
    } catch {
      // Even if the preference could not be saved, do not block the user.
    } finally {
      setBusy(null)
      onDone()
    }
  }

  return (
    <Dialog open onClose={busy ? undefined : () => void later()} maxWidth="xs" fullWidth>
      <DialogTitle>{t('passkeys.promptTitle')}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Box
            aria-hidden
            sx={{
              display: 'grid', placeItems: 'center', width: 56, height: 56, borderRadius: 2.5,
              color: 'primary.main',
              background: 'linear-gradient(135deg, rgba(100, 210, 255, 0.28), rgba(0, 113, 227, 0.12))',
              border: 1, borderColor: 'divider',
            }}
          >
            <FingerprintIcon sx={{ fontSize: 34 }} />
          </Box>
          <Typography>{t('passkeys.promptText')}</Typography>
          <Typography variant="body2" color="text.secondary">
            {t('passkeys.promptHint')}
          </Typography>
          {error && <Alert severity="error">{error}</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}>
        <Button onClick={() => void later()} disabled={!!busy}>
          {t('passkeys.later')}
        </Button>
        <Button variant="contained" startIcon={<FingerprintIcon />} onClick={() => void create()} disabled={!!busy}>
          {busy === 'create' ? t('passkeys.waiting') : t('passkeys.create')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}
