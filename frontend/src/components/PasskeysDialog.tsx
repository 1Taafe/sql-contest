import {
  Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, List, ListItem, ListItemText, Stack, Tooltip, Typography,
} from '@mui/material'
import DeleteIcon from '@mui/icons-material/Delete'
import FingerprintIcon from '@mui/icons-material/Fingerprint'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Loading } from '../App'
import { errorText, useFormat, useNotify } from '../util'
import { createPasskey, deletePasskey, listPasskeys, passkeysSupported } from '../passkey'

/** Create, list and remove the signed-in user's passkeys. */
export default function PasskeysDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const supported = passkeysSupported()
  const q = useQuery({ queryKey: ['passkeys'], queryFn: listPasskeys })
  const invalidate = () => {
    void qc.invalidateQueries({ queryKey: ['passkeys'] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const create = useMutation({
    mutationFn: createPasskey,
    onSuccess: () => {
      notify(t('passkeys.created'))
      invalidate()
    },
    onError: fail,
  })
  const remove = useMutation({
    mutationFn: deletePasskey,
    onSuccess: () => {
      notify(t('passkeys.deleted'))
      invalidate()
    },
    onError: fail,
  })
  const list = q.data ?? []

  return (
    <Dialog open onClose={create.isPending ? undefined : onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{t('passkeys.title')}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Typography variant="body2" color="text.secondary">
            {t('passkeys.hint')}
          </Typography>
          {!supported && <Alert severity="info">{t('passkeys.unsupported')}</Alert>}
          {q.isLoading && <Loading inline />}
          {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
          {!q.isLoading && !q.error && list.length === 0 && (
            <Typography color="text.secondary">{t('passkeys.empty')}</Typography>
          )}
          {list.length > 0 && (
            <List dense disablePadding>
              {list.map((p) => (
                <ListItem
                  key={p.id}
                  disablePadding
                  sx={{ py: 0.5 }}
                  secondaryAction={
                    <Tooltip title={t('passkeys.delete')}>
                      <span>
                        <IconButton
                          edge="end"
                          aria-label={t('passkeys.delete')}
                          disabled={remove.isPending}
                          onClick={() => {
                            if (window.confirm(t('passkeys.deleteConfirm'))) remove.mutate(p.id)
                          }}
                        >
                          <DeleteIcon fontSize="small" />
                        </IconButton>
                      </span>
                    </Tooltip>
                  }
                >
                  <ListItemText
                    primary={p.name || t('passkeys.defaultName')}
                    secondary={
                      p.lastUsedAt
                        ? t('passkeys.lastUsed', { date: fmt.dateTimeSec(p.lastUsedAt) })
                        : t('passkeys.createdAt', { date: fmt.dateTimeSec(p.createdAt) })
                    }
                  />
                </ListItem>
              ))}
            </List>
          )}
          {supported && (
            <Button
              variant="contained"
              startIcon={<FingerprintIcon />}
              disabled={create.isPending}
              onClick={() => create.mutate()}
              sx={{ alignSelf: 'flex-start' }}
            >
              {create.isPending ? t('passkeys.waiting') : t('passkeys.create')}
            </Button>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={create.isPending}>
          {t('common.close')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}
