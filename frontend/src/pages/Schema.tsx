import { useEffect, useMemo } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { Alert, Box } from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type ContestDetail, type Dbms } from '../api'
import { errorText } from '../util'
import { Loading } from '../App'
import SchemaDiagram from '../components/SchemaDiagram'
import { withSchemaDiagram } from '../schema'

/** Fullscreen diagram viewer, opened in a separate browser tab from the tasks page. */
export default function SchemaPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const [params] = useSearchParams()
  const dbms = params.get('dbms') ?? undefined
  const q = useQuery({
    queryKey: ['contest', id],
    queryFn: () => get<ContestDetail>(`/contests/${id}`),
    refetchInterval: 60_000,
  })
  const schema = q.data?.schema
  const shown = useMemo(
    () => (schema ? withSchemaDiagram(schema, dbms as Dbms | undefined) : undefined),
    [schema, dbms],
  )

  useEffect(() => {
    if (shown) document.title = t('schema.title', { name: shown.name })
  }, [shown, t])

  if (q.isLoading) return <Loading />
  if (q.error || !q.data || !shown) {
    return <Alert severity="error" sx={{ m: 2 }}>{q.error ? errorText(t, q.error) : t('schema.noDiagram')}</Alert>
  }
  return (
    <Box sx={{ position: 'fixed', inset: 0, display: 'flex', flexDirection: 'column' }}>
      <SchemaDiagram schema={shown} height="fill" />
    </Box>
  )
}
