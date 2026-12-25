import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Badge, Box, Divider, IconButton, ListItemText, Menu, MenuItem, Tooltip, Typography } from '@mui/material'
import WarningAmberIcon from '@mui/icons-material/WarningAmber'
import CheckIcon from '@mui/icons-material/Check'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type ProctorAlert } from '../api'
import { useFormat, useMe, useNotify } from '../util'

/** Unacknowledged "screen sharing stopped" alerts for organizers and admins. */
export default function ProctorAlertsBell() {
  const { t } = useTranslation()
  const fmt = useFormat()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const { isStaff } = useMe()
  const { fail } = useNotify()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const q = useQuery({
    queryKey: ['proctor-alerts'],
    queryFn: () => get<ProctorAlert[]>('/proctor/alerts'),
    enabled: isStaff,
    refetchInterval: isStaff ? 10_000 : false,
  })
  const ack = useMutation({
    mutationFn: (contestId: number) => api('POST', `/contests/${contestId}/proctor/ack`, {}),
    onSuccess: (_data, contestId) => {
      void qc.invalidateQueries({ queryKey: ['proctor-alerts'] })
      void qc.invalidateQueries({ queryKey: ['proctor-overview', contestId] })
    },
    onError: fail,
  })
  const alerts = q.data ?? []
  if (!isStaff) return null

  return (
    <>
      <Tooltip title={t('proctor.alertsBell')}>
        <IconButton color="inherit" onClick={(e) => setAnchor(e.currentTarget)} aria-label={t('proctor.alertsBell')}>
          <Badge badgeContent={alerts.length} color="error" invisible={alerts.length === 0}>
            <WarningAmberIcon />
          </Badge>
        </IconButton>
      </Tooltip>
      <Menu
        anchorEl={anchor}
        open={!!anchor}
        onClose={() => setAnchor(null)}
        slotProps={{ paper: { sx: { width: 400, maxWidth: '92vw' } } }}
      >
        <Box sx={{ px: 2, py: 1 }}>
          <Typography variant="subtitle2">{t('proctor.alertsBell')}</Typography>
          <Typography variant="caption" color="text.secondary">
            {alerts.length > 0 ? t('proctor.alertsHint') : t('proctor.alertsEmpty')}
          </Typography>
        </Box>
        {alerts.length > 0 && <Divider />}
        {alerts.map((a) => (
          <MenuItem
            key={a.id}
            onClick={() => {
              setAnchor(null)
              navigate(`/contests/${a.contestId}/proctoring`)
            }}
            sx={{ alignItems: 'flex-start', whiteSpace: 'normal' }}
          >
            <ListItemText
              primary={`${a.userName}${a.group ? ` (${a.group})` : ''}`}
              secondary={`${a.contestTitle} · ${fmt.dateTimeSec(a.createdAt)}${
                a.detail ? ` · ${t(`proctor.stopReason.${a.detail}`, { defaultValue: a.detail })}` : ''
              }`}
              slotProps={{ secondary: { sx: { whiteSpace: 'normal' } } }}
            />
            <Tooltip title={t('proctor.ack')}>
              <IconButton
                size="small"
                edge="end"
                disabled={ack.isPending}
                onClick={(e) => {
                  e.stopPropagation()
                  ack.mutate(a.contestId)
                }}
                aria-label={t('proctor.ack')}
              >
                <CheckIcon fontSize="small" />
              </IconButton>
            </Tooltip>
          </MenuItem>
        ))}
      </Menu>
    </>
  )
}
