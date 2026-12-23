import { useState, type FormEvent } from 'react'
import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField } from '@mui/material'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { errorText, useNotify } from '../util'

/** Changes the password of the signed-in user; accounts without a password may set one. */
export default function ChangePasswordDialog({ hasPassword, onClose }: { hasPassword: boolean; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify } = useNotify()
  const [oldPassword, setOldPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const mismatch = confirm !== '' && confirm !== newPassword
  const valid = (!hasPassword || oldPassword !== '') && newPassword.length >= 8 && confirm === newPassword

  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (!valid) return
    setBusy(true)
    setError('')
    try {
      await api('POST', '/auth/change-password', { oldPassword: hasPassword ? oldPassword : '', newPassword })
      qc.invalidateQueries({ queryKey: ['me'] })
      notify(t('auth.passwordChanged'))
      onClose()
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{t('auth.changePasswordTitle')}</DialogTitle>
      <Stack component="form" onSubmit={save} noValidate>
        <DialogContent dividers>
          <Stack spacing={2}>
            {!hasPassword && (
              <Alert severity="info">{t('auth.setPasswordHint')}</Alert>
            )}
            {error && <Alert severity="error">{error}</Alert>}
            {hasPassword && (
              <TextField
                label={t('auth.currentPassword')}
                type="password"
                autoComplete="current-password"
                value={oldPassword}
                onChange={(e) => setOldPassword(e.target.value)}
                required
                autoFocus
              />
            )}
            <TextField
              label={t('auth.newPassword')}
              type="password"
              autoComplete="new-password"
              value={newPassword}
              onChange={(e) => setNewPassword(e.target.value)}
              helperText={t('auth.passwordHint')}
              required
              autoFocus={!hasPassword}
            />
            <TextField
              label={t('auth.confirmPassword')}
              type="password"
              autoComplete="new-password"
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
              error={mismatch}
              helperText={mismatch ? t('auth.passwordMismatch') : undefined}
              required
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button type="submit" variant="contained" disabled={busy || !valid}>
            {t('auth.changePassword')}
          </Button>
        </DialogActions>
      </Stack>
    </Dialog>
  )
}
