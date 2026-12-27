import { useMemo, useState } from 'react'
import {
  Alert, Box, Paper, Stack, Table, TableBody, TableCell, TableContainer, TableHead, TablePagination, TableRow, TextField, Typography,
} from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type UserChange } from '../api'
import { errorText, useFormat } from '../util'
import { Loading } from '../App'

const labels: Record<string, string> = {
  lastName: 'auth.lastName',
  firstName: 'auth.firstName',
  middleName: 'auth.middleName',
  course: 'auth.course',
  group: 'auth.group',
  role: 'users.role',
  isActive: 'users.active',
  password: 'users.password',
}
const pageSize = 50

/** The fields changed in one save, one line per field: "Группа: ИСиТ-2 → ИСиТ-3". */
function Changes({ entry }: { entry: UserChange }) {
  const { t } = useTranslation()
  const value = (field: string, v: unknown) => {
    if (v === null || v === '') return '—'
    if (field === 'role') return t(`roles.${v}`)
    if (field === 'isActive') return t(v ? 'users.on' : 'users.off')
    if (field === 'password') return t('users.passwordResetValue')
    return String(v)
  }
  return (
    <Stack spacing={0.25}>
      {entry.changes.map((c) => (
        <Box key={c.field}>
          <Typography component="span" variant="body2" color="text.secondary">
            {t(labels[c.field] ?? c.field)}:{' '}
          </Typography>
          <Typography component="span" variant="body2" sx={{ textDecoration: 'line-through', color: 'text.secondary' }}>
            {value(c.field, c.old)}
          </Typography>
          {' → '}
          <Typography component="span" variant="body2" sx={{ fontWeight: 600 }}>
            {value(c.field, c.new)}
          </Typography>
        </Box>
      ))}
    </Stack>
  )
}

/** History of changes of one user (userId set) or of everybody, newest first. */
export default function UserChanges({ userId }: { userId?: number }) {
  const { t } = useTranslation()
  const fmt = useFormat()
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(0)
  const q = useQuery({
    queryKey: ['userChanges', userId ?? 0],
    queryFn: () => get<UserChange[]>(`/admin/user-changes${userId ? `?userId=${userId}` : ''}`),
    staleTime: 0,
  })
  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase()
    if (!needle) return q.data ?? []
    return (q.data ?? []).filter((c) =>
      [c.userName, c.userEmail, c.byName, c.comment, ...c.changes.flatMap((x) => [String(x.old ?? ''), String(x.new ?? '')])]
        .join(' ')
        .toLowerCase()
        .includes(needle),
    )
  }, [q.data, search])

  if (q.isLoading) return <Loading inline />
  if (q.error) return <Alert severity="error">{errorText(t, q.error)}</Alert>
  if (userId && filtered.length === 0) return <Typography color="text.secondary">{t('users.noChanges')}</Typography>
  const visible = userId ? filtered : filtered.slice(page * pageSize, (page + 1) * pageSize)

  return (
    <Stack spacing={2}>
      {!userId && (
        <TextField
          size="small"
          label={t('users.changesSearch')}
          value={search}
          onChange={(e) => {
            setSearch(e.target.value)
            setPage(0)
          }}
        />
      )}
      {filtered.length === 0 ? (
        <Alert severity="info">{t('users.noChanges')}</Alert>
      ) : (
        <Paper variant="outlined">
          <TableContainer sx={userId ? { maxHeight: 320 } : undefined}>
            <Table size="small" stickyHeader={!!userId}>
              <TableHead>
                <TableRow>
                  <TableCell>{t('users.changedAt')}</TableCell>
                  {!userId && <TableCell>{t('users.user')}</TableCell>}
                  <TableCell>{t('users.changes')}</TableCell>
                  <TableCell>{t('users.comment')}</TableCell>
                  <TableCell>{t('users.changedBy')}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {visible.map((c) => (
                  <TableRow key={c.id} sx={{ verticalAlign: 'top' }}>
                    <TableCell sx={{ whiteSpace: 'nowrap' }}>{fmt.dateTimeSec(c.at)}</TableCell>
                    {!userId && (
                      <TableCell>
                        {c.userName}
                        <Typography variant="caption" color="text.secondary" component="div">
                          {c.userEmail}
                        </Typography>
                      </TableCell>
                    )}
                    <TableCell>
                      <Changes entry={c} />
                    </TableCell>
                    <TableCell sx={{ whiteSpace: 'pre-wrap', maxWidth: 280 }}>{c.comment}</TableCell>
                    <TableCell>{c.byName || '—'}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
          {!userId && (
            <TablePagination
              component="div"
              count={filtered.length}
              page={page}
              onPageChange={(_, p) => setPage(p)}
              rowsPerPage={pageSize}
              rowsPerPageOptions={[pageSize]}
            />
          )}
        </Paper>
      )}
    </Stack>
  )
}
