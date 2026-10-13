import { useEffect, useId, useState } from 'react'
import { Alert, Box, Skeleton, Typography } from '@mui/material'
import { useTranslation } from 'react-i18next'
import { useIsDark } from '../util'

/** Renders a Mermaid diagram. The library is large, so it is loaded on demand. */
export function Mermaid({ code }: { code: string }) {
  const { t } = useTranslation()
  const dark = useIsDark()
  const id = 'mermaid' + useId().replace(/[^a-zA-Z0-9]/g, '')
  const [svg, setSvg] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    const timer = setTimeout(async () => {
      try {
        const { default: mermaid } = await import('mermaid')
        mermaid.initialize({ startOnLoad: false, securityLevel: 'strict', theme: dark ? 'dark' : 'default' })
        await mermaid.parse(code)
        const out = await mermaid.render(id, code)
        if (!cancelled) {
          setSvg(out.svg)
          setError('')
        }
      } catch (e) {
        document.getElementById('d' + id)?.remove() // mermaid leaves an error node behind
        if (!cancelled) setError(e instanceof Error ? e.message : String(e))
      }
    }, 300) // debounce while the administrator is typing
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [code, dark, id])

  if (error) {
    return (
      <Alert severity="error" sx={{ whiteSpace: 'pre-wrap', fontFamily: 'monospace' }}>
        {t('schema.mermaidError')}
        {'\n'}
        {error}
      </Alert>
    )
  }
  if (!svg) return <Skeleton variant="rectangular" height={240} />
  return <Box sx={{ overflow: 'auto', textAlign: 'center', '& svg': { maxWidth: '100%', height: 'auto' } }} dangerouslySetInnerHTML={{ __html: svg }} />
}

export interface DiagramSource {
  diagramType: 'none' | 'image' | 'mermaid'
  diagramMermaid?: string
  imageUrl?: string
}

export default function SchemaDiagram({ schema }: { schema: DiagramSource }) {
  const { t } = useTranslation()
  if (schema.diagramType === 'mermaid' && schema.diagramMermaid?.trim()) {
    return <Mermaid code={schema.diagramMermaid} />
  }
  if (schema.diagramType === 'image' && schema.imageUrl) {
    return (
      <Box sx={{ overflow: 'auto', textAlign: 'center' }}>
        {/* Diagrams are usually drawn on white: keep them readable in the dark theme. */}
        <Box component="img" src={schema.imageUrl} alt={t('schema.diagram')} sx={{ maxWidth: '100%', bgcolor: '#fff', borderRadius: 1 }} />
      </Box>
    )
  }
  return <Typography color="text.secondary">{t('schema.noDiagram')}</Typography>
}
