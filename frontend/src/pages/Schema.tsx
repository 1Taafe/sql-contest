import { useEffect } from 'react'
import { useParams } from 'react-router-dom'
import { Alert, Box } from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { get, type ContestDetail } from '../api'
import { errorText } from '../util'
import { Loading } from '../App'
import SchemaDiagram from '../components/SchemaDiagram'

/** Fullscreen diagram viewer, opened in a separate browser tab from the tasks page. */
export default function SchemaPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const q = useQuery({
    queryKey: ['contest', id],
    queryFn: () => get<ContestDetail>(`/contests/${id}`),
    refetchInterval: 60_000,
  })
  const schema = q.data?.schema

  useEffect(() => {
    if (schema) document.title = t('schema.title', { name: schema.name })
  }, [schema, t])

  if (q.isLoading) return <Loading />
  if (q.error || !q.data || !schema) {
    return <Alert severity="error" sx={{ m: 2 }}>{q.error ? errorText(t, q.error) : t('schema.noDiagram')}</Alert>
  }
  return (
    <Box sx={{ position: 'fixed', inset: 0, display: 'flex', flexDirection: 'column' }}>
      <SchemaDiagram schema={schema} height="fill" />
    </Box>
  )
}
