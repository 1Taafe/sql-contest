import { useEffect, useState } from 'react'
import { Box, Button, Chip, MenuItem, Paper, Stack, TextField, Typography } from '@mui/material'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, type ProctorVideoQuality } from '../api'
import { useNotify } from '../util'

/** Quality preset for the video proctoring mode (resolution, frame rate, bitrate). */
export default function ProctorVideoQualityControl({ state }: { state: ProctorVideoQuality }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [quality, setQuality] = useState(state.quality)

  useEffect(() => setQuality(state.quality), [state.quality])

  const presetLabel = (key: string) => {
    const p = state.presets.find((item) => item.key === key)
    if (!p) return key
    return t(`status.proctorVideoPreset.${p.key}`, {
      width: p.width,
      height: p.height,
      fps: p.fps,
      kbps: Math.round(p.bitrate / 1000),
      defaultValue: `${p.width}×${p.height}, ${p.fps} fps, ${Math.round(p.bitrate / 1000)} кбит/с`,
    })
  }
  const refresh = () => void qc.invalidateQueries({ queryKey: ['status'] })
  const save = useMutation({
    mutationFn: () => api<ProctorVideoQuality>('PUT', '/admin/proctoring/video-quality', { quality }),
    onSuccess: () => {
      notify(t('status.proctorVideoQualitySaved'))
      refresh()
    },
    onError: fail,
  })
  const reset = useMutation({
    mutationFn: () => api<ProctorVideoQuality>('DELETE', '/admin/proctoring/video-quality'),
    onSuccess: () => {
      notify(t('status.proctorVideoQualityResetDone'))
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
            <Typography variant="h6">{t('status.proctorVideoQuality')}</Typography>
            {state.saved && <Chip size="small" variant="outlined" label={t('status.proctorVideoQualityChanged')} />}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            {t('status.proctorVideoQualityHint', { def: presetLabel(state.defaultQuality) })}
          </Typography>
        </Box>
        <TextField
          select
          size="small"
          label={t('status.proctorVideoQualityField')}
          value={quality}
          onChange={(e) => setQuality(e.target.value)}
          sx={{ width: { xs: '100%', sm: 320 } }}
        >
          {state.presets.map((p) => (
            <MenuItem key={p.key} value={p.key}>
              {presetLabel(p.key)}
            </MenuItem>
          ))}
        </TextField>
        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
          <Button variant="contained" disabled={busy || quality === state.quality} onClick={() => save.mutate()}>
            {t('common.save')}
          </Button>
          <Button variant="outlined" disabled={busy || !state.saved} onClick={() => reset.mutate()}>
            {t('status.proctorVideoQualityReset')}
          </Button>
        </Stack>
      </Stack>
    </Paper>
  )
}
