import { Alert, Box, Chip, Stack, Tooltip, Typography } from '@mui/material'
import { useTranslation } from 'react-i18next'
import type { QueryResult, ScriptOutcome } from '../api'
import ResultTable from './ResultTable'

const mono = { fontFamily: 'monospace', fontSize: 13 }

/** The error of a statement: a message of the DBMS or a code translated here. */
export function ScriptError({ out }: { out: Pick<ScriptOutcome, 'dbError' | 'errorCode'> }) {
  const { t } = useTranslation()
  if (out.errorCode) return <Alert severity="error">{t(`errors.${out.errorCode}`, { defaultValue: out.errorCode })}</Alert>
  if (out.dbError)
    return (
      <Alert severity="error" sx={{ whiteSpace: 'pre-wrap', ...mono }}>
        {out.dbError}
      </Alert>
    )
  return null
}

/**
 * What every statement of a script did, in order: the command tag, messages
 * (RAISE NOTICE, DBMS_OUTPUT) and rows. A failed statement is the last one
 * and carries the error; a failure of the check script is shown at the end.
 */
export default function ScriptOutput({ out, maxHeight = 240 }: { out: ScriptOutcome; maxHeight?: number }) {
  const { t } = useTranslation()
  const failedAt = out.errorAt && !out.errorInCheck ? out.errorAt : 0
  return (
    <Stack spacing={1.5}>
      {out.outputs.map((o, i) => (
        <Box key={i} sx={{ borderLeft: 3, borderColor: failedAt === i + 1 ? 'error.main' : 'divider', pl: 1.5 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'baseline', minWidth: 0 }}>
            <Typography variant="body2" color="text.secondary" sx={{ flexShrink: 0 }}>
              {i + 1}.
            </Typography>
            <Tooltip title={<Box sx={{ whiteSpace: 'pre-wrap', ...mono }}>{o.sql}</Box>} placement="bottom-start">
              <Typography
                variant="body2"
                sx={{ ...mono, flexGrow: 1, minWidth: 0, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }}
              >
                {o.sql.replace(/\s+/g, ' ')}
              </Typography>
            </Tooltip>
            {o.tag && <Chip size="small" variant="outlined" label={o.tag} sx={mono} />}
            <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>
              {t('status.ms', { ms: o.durationMs })}
            </Typography>
          </Stack>
          {o.messages && o.messages.length > 0 && (
            <Box component="pre" sx={{ ...mono, m: 0, mt: 0.5, p: 1, bgcolor: 'action.hover', borderRadius: 1, whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>
              {o.messages.join('\n')}
            </Box>
          )}
          {o.result && (
            <Box sx={{ mt: 0.5 }}>
              <ResultTable result={o.result} maxHeight={maxHeight} />
            </Box>
          )}
          {failedAt === i + 1 && (
            <Box sx={{ mt: 0.5 }}>
              <ScriptError out={out} />
            </Box>
          )}
        </Box>
      ))}
      {out.outputs.length === 0 && !out.errorInCheck && <ScriptError out={out} />}
      {out.errorInCheck && (
        <Stack spacing={0.5}>
          <Typography variant="body2" color="text.secondary">
            {t('script.checkFailed', { n: out.errorAt })}
          </Typography>
          <ScriptError out={out} />
        </Stack>
      )}
      <Typography variant="caption" color="text.secondary">
        {t('script.summary', { count: out.outputs.length, ms: out.durationMs })}
      </Typography>
    </Stack>
  )
}

/** Results of the check script: what the participant's script left next to what is expected. */
export function CheckComparison({ got, expected, maxHeight = 240 }: { got?: QueryResult[]; expected?: QueryResult[]; maxHeight?: number }) {
  const { t } = useTranslation()
  const count = Math.max(got?.length ?? 0, expected?.length ?? 0)
  if (count === 0) return null
  return (
    <Stack spacing={2}>
      {Array.from({ length: count }, (_, i) => (
        <Box key={i} sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'minmax(0, 1fr) minmax(0, 1fr)' } }}>
          <Stack spacing={0.5}>
            <Typography variant="body2" color="text.secondary">
              {t('script.checkGot', { n: i + 1 })}
            </Typography>
            {got?.[i] ? <ResultTable result={got[i]} maxHeight={maxHeight} /> : <Typography variant="body2">—</Typography>}
          </Stack>
          <Stack spacing={0.5}>
            <Typography variant="body2" color="text.secondary">
              {t('script.checkExpected', { n: i + 1 })}
            </Typography>
            {expected?.[i] ? <ResultTable result={expected[i]} maxHeight={maxHeight} /> : <Typography variant="body2">—</Typography>}
          </Stack>
        </Box>
      ))}
    </Stack>
  )
}
