import { useEffect, useState } from 'react'
import { Alert, AlertTitle, Box, Button, Checkbox, FormControlLabel, Stack, Typography } from '@mui/material'
import ScreenShareIcon from '@mui/icons-material/ScreenShare'
import { useTranslation } from 'react-i18next'
import type { ProctorController } from '../proctor'
import type { ProctorMode } from '../api'
import { readStored, writeStored } from '../util'

/** Mandatory consent screen shown before a proctored contest opens its tasks. */
export default function ProctorGate({ proctor, consentKey, mode = 'snapshots' }: {
  proctor: ProctorController
  consentKey: string
  mode?: ProctorMode
}) {
  const { t } = useTranslation()
  const [consent, setConsent] = useState(false)
  const videoUnsupported = mode !== 'snapshots' && (
    typeof MediaRecorder === 'undefined' || typeof HTMLCanvasElement.prototype.captureStream !== 'function'
  )
  const supported = typeof navigator !== 'undefined' && !!navigator.mediaDevices?.getDisplayMedia && !videoUnsupported
  const firefox = typeof navigator !== 'undefined' && /Firefox\//.test(navigator.userAgent)
  const requesting = proctor.phase === 'requesting'

  useEffect(() => {
    setConsent(readStored(consentKey) === '1')
  }, [consentKey])

  const begin = () => {
    if (!consent || !supported || requesting) return
    writeStored(consentKey, '1')
    proctor.start()
  }

  return (
    <Stack spacing={2}>
      {proctor.stoppedWarning && (
        <Alert severity="error">
          <AlertTitle>{t('proctor.statusStopped')}</AlertTitle>
          {t('proctor.stoppedWarning')}
        </Alert>
      )}
      {!supported && <Alert severity="error">{t('proctor.unsupported')}</Alert>}
      {proctor.errorCode && proctor.errorCode !== 'proctor_unsupported' && (
        <Alert severity="error">{t(`errors.${proctor.errorCode}`, { defaultValue: t('errors.unknown', { code: proctor.errorCode }) })}</Alert>
      )}
      {firefox && <Alert severity="info">{t('proctor.firefoxFullScreen')}</Alert>}
      <Alert severity="warning">
        <AlertTitle>{t('proctor.consentTitle')}</AlertTitle>
        <Typography variant="body2" sx={{ mb: 1 }}>
          {t(mode === 'live' ? 'proctor.consentIntroLive' : mode === 'video' ? 'proctor.consentIntroVideo' : 'proctor.consentIntro')}
        </Typography>
        <Box component="ul" sx={{ pl: 2.5, my: 1 }}>
          <Typography component="li" variant="body2" sx={{ mb: 0.5 }}>
            {t('proctor.consentPointFullScreen')}
          </Typography>
          <Typography component="li" variant="body2" sx={{ mb: 0.5 }}>
            {t('proctor.consentPointKeepOn')}
          </Typography>
          <Typography component="li" variant="body2" sx={{ mb: 0.5 }}>
            {t('proctor.consentPointStop')}
          </Typography>
          <Typography component="li" variant="body2">
            {t('proctor.consentPointDevice')}
          </Typography>
        </Box>
      </Alert>
      <FormControlLabel
        control={<Checkbox checked={consent} onChange={(e) => setConsent(e.target.checked)} disabled={requesting || !supported} />}
        label={t('proctor.consentCheckbox')}
      />
      <Box>
        <Button
          variant="contained"
          size="large"
          startIcon={<ScreenShareIcon />}
          disabled={!consent || !supported || requesting}
          onClick={begin}
        >
          {requesting ? t('proctor.requesting') : t('proctor.start')}
        </Button>
      </Box>
      {proctor.stoppedWarning && (
        <Typography variant="body2" color="text.secondary">
          {t('proctor.resumeHint')}
        </Typography>
      )}
    </Stack>
  )
}
