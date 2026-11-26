import { Box, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography } from '@mui/material'
import { useTranslation } from 'react-i18next'
import type { QueryResult } from '../api'

/** A query result set as returned by the DBMS. */
export default function ResultTable({ result, maxHeight = 360 }: { result: QueryResult; maxHeight?: number }) {
  const { t } = useTranslation()
  // Results saved before the server always sent a list may hold null instead of one.
  const columns = result.columns ?? []
  const rows = result.rows ?? []
  const shown = rows.length
  return (
    <Box>
      <TableContainer sx={{ maxHeight, border: 1, borderColor: 'divider', borderRadius: 1 }}>
        <Table size="small" stickyHeader sx={{ '& td, & th': { fontFamily: 'monospace', fontSize: 13, whiteSpace: 'pre', py: 0.5 } }}>
          <TableHead>
            <TableRow>
              <TableCell sx={{ color: 'text.secondary', width: '1%' }}>#</TableCell>
              {columns.map((c, i) => (
                <TableCell key={i} align={c.kind === 'num' ? 'right' : 'left'} sx={{ fontWeight: 600 }}>
                  {c.name}
                </TableCell>
              ))}
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((row, i) => (
              <TableRow key={i} hover>
                <TableCell sx={{ color: 'text.secondary' }}>{i + 1}</TableCell>
                {row.map((cell, j) => (
                  <TableCell
                    key={j}
                    align={columns[j]?.kind === 'num' ? 'right' : 'left'}
                    sx={cell === null ? { color: 'text.disabled', fontStyle: 'italic' } : { maxWidth: 480, overflow: 'hidden', textOverflow: 'ellipsis' }}
                  >
                    {cell ?? 'NULL'}
                  </TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      <Typography variant="caption" color="text.secondary">
        {result.truncated
          ? t('result.truncated', { shown })
          : shown < result.rowCount
            ? t('result.partial', { shown, count: result.rowCount })
            : t('result.rows', { count: result.rowCount })}
      </Typography>
    </Box>
  )
}
