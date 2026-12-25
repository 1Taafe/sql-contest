import { useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { Link as RouterLink, useSearchParams } from 'react-router-dom'
import { Alert, Box, Button, Paper, Stack, TextField, Typography } from '@mui/material'
import BugReportIcon from '@mui/icons-material/BugReport'
import AttachFileIcon from '@mui/icons-material/AttachFile'
import DeleteIcon from '@mui/icons-material/Delete'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { errorText } from '../util'

const maxPhotoBytes = 3 * 1024 * 1024
const photoMimes = new Set(['image/png', 'image/jpeg', 'image/webp', 'image/gif'])

function reportLocation(from: string): string {
  if (from.startsWith('/') && !from.startsWith('//')) return from
  try {
    const referrer = document.referrer
    const origin = window.location.origin
    if (referrer.startsWith(origin + '/')) return referrer.slice(origin.length)
  } catch {
    // document.referrer may be unavailable in unusual browser modes
  }
  return ''
}

/** Public error-report form: guests and signed-in users can upload one screenshot. */
export default function ReportError() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const [message, setMessage] = useState('')
  const [comment, setComment] = useState('')
  const [photo, setPhoto] = useState<string | null>(null)
  const [photoName, setPhotoName] = useState('')
  const [photoError, setPhotoError] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)
  const pageUrl = reportLocation(params.get('from') ?? '')

  const send = useMutation({
    mutationFn: () =>
      api<{ id: number }>('POST', '/error-reports', {
        message: message.trim(),
        comment: comment.trim(),
        pageUrl,
        image: photo ?? '',
      }),
  })

  const onPhoto = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (!photoMimes.has(file.type) || file.size > maxPhotoBytes) {
      setPhotoError(t('errors.invalid_image'))
      return
    }
    const reader = new FileReader()
    reader.onload = () => {
      setPhoto(reader.result as string)
      setPhotoName(file.name)
      setPhotoError('')
    }
    reader.onerror = () => setPhotoError(t('errors.invalid_image'))
    reader.readAsDataURL(file)
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (send.isPending || message.trim() === '') return
    send.mutate()
  }

  const another = () => {
    send.reset()
    setMessage('')
    setComment('')
    setPhoto(null)
    setPhotoName('')
    setPhotoError('')
  }

  if (send.isSuccess) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center' }}>
        <Paper variant="outlined" sx={{ p: { xs: 2, sm: 3 }, width: '100%', maxWidth: 720 }}>
          <Stack spacing={2}>
            <Alert severity="success">{t('reports.sent')}</Alert>
            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
              <Button variant="contained" onClick={another}>
                {t('reports.sendAnother')}
              </Button>
              <Button component={RouterLink} to="/" variant="outlined">
                {t('reports.home')}
              </Button>
            </Stack>
          </Stack>
        </Paper>
      </Box>
    )
  }

  return (
    <Box sx={{ display: 'flex', justifyContent: 'center' }}>
      <Paper variant="outlined" sx={{ p: { xs: 2, sm: 3 }, width: '100%', maxWidth: 720 }}>
        <Stack component="form" spacing={2} onSubmit={submit} noValidate>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <BugReportIcon color="primary" />
            <Typography variant="h5">{t('reports.title')}</Typography>
          </Stack>
          <Typography color="text.secondary">{t('reports.intro')}</Typography>
          {send.error && <Alert severity="error">{errorText(t, send.error)}</Alert>}
          <TextField
            label={t('reports.message')}
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            required
            autoFocus
            multiline
            minRows={4}
            maxRows={12}
            helperText={t('reports.messageHint')}
            slotProps={{ htmlInput: { maxLength: 4000 } }}
          />
          <TextField
            label={t('reports.comment')}
            value={comment}
            onChange={(e) => setComment(e.target.value)}
            multiline
            minRows={2}
            maxRows={6}
            helperText={t('reports.commentHint')}
            slotProps={{ htmlInput: { maxLength: 2000 } }}
          />
          <Box>
            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ alignItems: { sm: 'center' } }}>
              <Button variant="outlined" startIcon={<AttachFileIcon />} onClick={() => fileInput.current?.click()}>
                {photo ? t('reports.photoReplace') : t('reports.photo')}
              </Button>
              {photo && (
                <Button
                  color="error"
                  startIcon={<DeleteIcon />}
                  onClick={() => {
                    setPhoto(null)
                    setPhotoName('')
                  }}
                >
                  {t('reports.photoRemove')}
                </Button>
              )}
              {photoName && (
                <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
                  {photoName}
                </Typography>
              )}
            </Stack>
            <input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden onChange={onPhoto} />
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.5 }}>
              {t('reports.photoHint')}
            </Typography>
            {photoError && (
              <Alert severity="warning" sx={{ mt: 1 }}>
                {photoError}
              </Alert>
            )}
            {photo && (
              <Box
                component="img"
                src={photo}
                alt=""
                sx={{ mt: 1.5, maxWidth: '100%', maxHeight: 260, borderRadius: 1, border: 1, borderColor: 'divider', display: 'block' }}
              />
            )}
          </Box>
          {pageUrl && (
            <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
              {t('reports.page')}: <code>{pageUrl}</code>
            </Typography>
          )}
          <Box>
            <Button type="submit" variant="contained" size="large" disabled={send.isPending || message.trim() === ''}>
              {send.isPending ? t('reports.sending') : t('reports.send')}
            </Button>
          </Box>
        </Stack>
      </Paper>
    </Box>
  )
}
