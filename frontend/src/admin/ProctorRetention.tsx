import { useEffect, useState } from 'react'
import { Box, Button, Chip, Paper, Stack, TextField, Typography } from '@mui/material'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, type ProctorRetention } from '../api'
import { useNotify } from '../util'

/** How many days proctoring snapshots are kept after a contest ends. */
export default function ProctorRetentionControl({ state }: { state: ProctorRetention }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [days, setDays] = useState(String(state.days))

  useEffect(() => setDays(String(state.days)), [state.days])

  const parsed = Number(days)
  const valid = days.trim() !== '' && Number.isInteger(parsed) && parsed >= state.minDays && parsed <= state.maxDays

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ['status'] })
    void qc.invalidateQueries({ queryKey: ['proctor-storage'] })
    void qc.invalidateQueries({ queryKey: ['proctor-overview'] })
    void qc.invalidateQueries({ queryKey: ['proctor-session'] })
  }
  const save = useMutation({
    mutationFn: () => api<ProctorRetention>('PUT', '/admin/proctoring/retention', { days: parsed }),
    onSuccess: () => {
      notify(t('status.proctorRetentionSaved'))
      refresh()
    },
    onError: fail,
  })
  const reset = useMutation({
    mutationFn: () => api<ProctorRetention>('DELETE', '/admin/proctoring/retention'),
    onSuccess: () => {
      notify(t('status.proctorRetentionResetDone'))
      refresh()
    },
    onError: fail,
  })
  const busy = save.isPending || reset.isPending

  return (
    <Paper variant="outlined" sx={{ p: 2 }}>
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        spacing={1.5}
        useFlexGap
        sx={{ alignItems: { xs: 'flex-start', md: 'center' }, flexWrap: 'wrap' }}
      >
        <Box sx={{ flexGrow: 1, minWidth: 0 }}>
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
            <Typography variant="h6">{t('status.proctorRetention')}</Typography>
            {state.saved && <Chip size="small" variant="outlined" label={t('status.proctorRetentionChanged')} />}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            {t('status.proctorRetentionHint', { def: state.defaultDays })}
          </Typography>
        </Box>
        <TextField
          size="small"
          type="number"
          label={t('status.proctorRetentionDays')}
          value={days}
          onChange={(e) => setDays(e.target.value)}
          error={!valid}
          helperText={
            valid
              ? t('status.proctorRetentionCurrent', { days: state.days, def: state.defaultDays })
              : t('status.proctorRetentionRange', { min: state.minDays, max: state.maxDays })
          }
          slotProps={{ htmlInput: { min: state.minDays, max: state.maxDays, step: 1 } }}
          sx={{ width: { xs: '100%', sm: 260 } }}
        />
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
          <Button
            variant="contained"
            disabled={busy || !valid || parsed === state.days}
            onClick={() => save.mutate()}
          >
            {t('common.save')}
          </Button>
          <Button variant="outlined" disabled={busy || !state.saved} onClick={() => reset.mutate()}>
            {t('status.proctorRetentionReset')}
          </Button>
        </Stack>
      </Stack>
    </Paper>
  )
}
