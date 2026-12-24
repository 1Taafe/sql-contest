import { useEffect, useState } from 'react'
import { Alert, AlertTitle, Box, Button, Checkbox, FormControlLabel, Stack, Typography } from '@mui/material'
import ScreenShareIcon from '@mui/icons-material/ScreenShare'
import { useTranslation } from 'react-i18next'
import type { Contest } from '../api'
import type { ProctorController } from '../proctor'
import { readStored, useMe, writeStored } from '../util'

/** Mandatory consent screen shown before a proctored contest opens its tasks. */
export default function ProctorGate({ contest, proctor, consentKey }: {
  contest: Contest
  proctor: ProctorController
  consentKey: string
}) {
  const { t } = useTranslation()
  const { proctorRetentionDays } = useMe()
  const [consent, setConsent] = useState(false)
  const supported = typeof navigator !== 'undefined' && !!navigator.mediaDevices?.getDisplayMedia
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
      <Alert severity="warning">
        <AlertTitle>{t('proctor.consentTitle')}</AlertTitle>
        <Typography variant="body2" sx={{ mb: 1 }}>
          {t('proctor.consentIntro')}
        </Typography>
        <Box component="ul" sx={{ pl: 2.5, my: 1 }}>
          <Typography component="li" variant="body2" sx={{ mb: 0.5 }}>
            {t('proctor.consentPointCapture', { seconds: contest.proctoringIntervalSec })}
          </Typography>
          <Typography component="li" variant="body2" sx={{ mb: 0.5 }}>
            {t('proctor.consentPointStore', { days: proctorRetentionDays })}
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
