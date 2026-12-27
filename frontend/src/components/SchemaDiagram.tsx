import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { Alert, Box, IconButton, Skeleton, Stack, Tooltip, Typography } from '@mui/material'
import { CenterFocusStrong as CenterFocusStrongIcon, ZoomIn as ZoomInIcon, ZoomOut as ZoomOutIcon } from '@mui/icons-material'
import { useTranslation } from 'react-i18next'
import { useIsDark } from '../util'
import { loadMermaid } from '../mermaid'

const MIN_SCALE = 0.05
const MAX_SCALE = 8

interface View {
  scale: number
  x: number
  y: number
}

/** Keeps the content within the viewport; when it is smaller, lets it slide anywhere inside. */
function clampView(v: View, el: HTMLElement, content: HTMLElement): View {
  const clamp = (pos: number, size: number, viewport: number) => {
    const lo = Math.min(0, viewport - size)
    const hi = Math.max(0, viewport - size)
    return Math.min(hi, Math.max(lo, pos))
  }
  return {
    scale: v.scale,
    x: clamp(v.x, content.offsetWidth * v.scale, el.clientWidth),
    y: clamp(v.y, content.offsetHeight * v.scale, el.clientHeight),
  }
}

/** Zooms keeping the point (px, py) of the viewport stationary. */
function zoomedView(v: View, factor: number, px: number, py: number): View {
  const scale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, v.scale * factor))
  const k = scale / v.scale
  return { scale, x: px - (px - v.x) * k, y: py - (py - v.y) * k }
}

/** Fits the whole diagram into the viewport (scaled down when it is large), centred. */
function fitView(el: HTMLElement, content: HTMLElement): View {
  const fit = Math.min(1, el.clientWidth / content.offsetWidth, el.clientHeight / content.offsetHeight)
  const scale = Math.min(1, Math.max(MIN_SCALE, fit || 1))
  return { scale, x: (el.clientWidth - content.offsetWidth * scale) / 2, y: (el.clientHeight - content.offsetHeight * scale) / 2 }
}

/** Shows the diagram at 100%, centred when it is smaller than the viewport. */
function actualSizeView(el: HTMLElement, content: HTMLElement): View {
  const w = content.offsetWidth
  const h = content.offsetHeight
  if (!w || !h) return { scale: 1, x: 0, y: 0 }
  return clampView(
    { scale: 1, x: w < el.clientWidth ? (el.clientWidth - w) / 2 : 0, y: h < el.clientHeight ? (el.clientHeight - h) / 2 : 0 },
    el,
    content,
  )
}

/**
 * Viewport with wheel zoom, drag pan and pinch zoom around a diagram.
 * height: fixed size, undefined for the default, or 'fill' to occupy the available space.
 * initialFit: 'contain' scales the whole diagram down to fit; 'actual' starts at 100% for readable text.
 */
function Zoomable({
  children,
  height,
  initialFit = 'contain',
}: {
  children: ReactNode
  height?: number | string | 'fill'
  initialFit?: 'contain' | 'actual'
}) {
  const { t } = useTranslation()
  const viewportRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const [view, setView] = useState<View>({ scale: 1, x: 0, y: 0 })
  const viewRef = useRef(view)
  viewRef.current = view
  const [grabbing, setGrabbing] = useState(false)
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const pinch = useRef<{ dist: number; x: number; y: number } | null>(null)
  // Until the user zooms or pans themselves, re-fit whenever the content size changes
  // (rendering finishes, the administrator keeps typing) so the whole diagram stays visible.
  const interacted = useRef(false)

  // Fit the diagram on mount and after every content size change until the user takes over.
  useEffect(() => {
    const el = viewportRef.current
    const content = contentRef.current
    if (!el || !content) return
    const initial = () => (initialFit === 'actual' ? actualSizeView(el, content) : fitView(el, content))
    const ro = new ResizeObserver(() => {
      if (interacted.current) {
        setView((v) => clampView(v, el, content))
      } else {
        setView(initial())
      }
    })
    ro.observe(content)
    ro.observe(el)
    return () => ro.disconnect()
  }, [initialFit])

  // React attaches wheel listeners as passive; preventDefault needs a native one.
  useEffect(() => {
    const el = viewportRef.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      // Firefox reports lines instead of pixels
      const d = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY
      if (!d) return
      e.preventDefault()
      const rect = el.getBoundingClientRect()
      const content = contentRef.current
      if (!content) return
      interacted.current = true
      setView((v) => clampView(zoomedView(v, Math.exp(-d * 0.0025), e.clientX - rect.left, e.clientY - rect.top), el, content))
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [])

  const fill = height === 'fill'

  const zoomBy = (factor: number) => {
    const el = viewportRef.current
    const content = contentRef.current
    if (!el || !content) return
    interacted.current = true
    setView((v) => clampView(zoomedView(v, factor, el.clientWidth / 2, el.clientHeight / 2), el, content))
  }
  const reset = () => {
    const el = viewportRef.current
    const content = contentRef.current
    if (!el || !content) return
    setView(fitView(el, content))
  }

  return (
    <Box sx={{ position: 'relative', ...(fill && { display: 'flex', flexDirection: 'column', flex: 1, minHeight: 300 }) }}>
      <Box
        ref={viewportRef}
        sx={{
          ...(fill ? { flex: 1, minHeight: 0 } : { height: height ?? 'clamp(300px, 60vh, 480px)' }),
          overflow: 'hidden',
          touchAction: 'none', // pointer events handle touch themselves
          userSelect: 'none',
          cursor: grabbing ? 'grabbing' : 'grab',
        }}
        onPointerDown={(e) => {
          if (e.pointerType === 'mouse' && e.button !== 0) return
          viewportRef.current?.setPointerCapture(e.pointerId)
          pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
          if (pointers.current.size === 1) setGrabbing(true)
          if (pointers.current.size === 2) {
            const [a, b] = [...pointers.current.values()]
            const rect = viewportRef.current!.getBoundingClientRect()
            pinch.current = {
              dist: Math.hypot(a.x - b.x, a.y - b.y),
              x: (a.x + b.x) / 2 - rect.left,
              y: (a.y + b.y) / 2 - rect.top,
            }
          }
        }}
        onPointerMove={(e) => {
          const prev = pointers.current.get(e.pointerId)
          const el = viewportRef.current
          const content = contentRef.current
          if (!prev || !el || !content) return
          interacted.current = true
          const rect = el.getBoundingClientRect()
          if (pointers.current.size === 2 && pinch.current) {
            pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
            const [a, b] = [...pointers.current.values()]
            const dist = Math.hypot(a.x - b.x, a.y - b.y)
            const cx = (a.x + b.x) / 2 - rect.left
            const cy = (a.y + b.y) / 2 - rect.top
            // follow the fingers, then zoom around their centre
            const v = viewRef.current
            const moved = { scale: v.scale, x: v.x + cx - pinch.current.x, y: v.y + cy - pinch.current.y }
            const factor = pinch.current.dist > 0 ? dist / pinch.current.dist : 1
            setView(clampView(zoomedView(moved, factor, cx, cy), el, content))
            pinch.current = { dist, x: cx, y: cy }
          } else {
            const v = viewRef.current
            setView(clampView({ scale: v.scale, x: v.x + e.clientX - prev.x, y: v.y + e.clientY - prev.y }, el, content))
            pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
          }
        }}
        onPointerUp={(e) => {
          pointers.current.delete(e.pointerId)
          if (pointers.current.size < 2) pinch.current = null
          if (pointers.current.size === 0) setGrabbing(false)
        }}
        onPointerCancel={(e) => {
          pointers.current.delete(e.pointerId)
          if (pointers.current.size < 2) pinch.current = null
          if (pointers.current.size === 0) setGrabbing(false)
        }}
      >
        <div
          ref={contentRef}
          style={{
            transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})`,
            transformOrigin: '0 0',
            willChange: 'transform',
          }}
        >
          {children}
        </div>
      </Box>
      <Stack
        direction="row"
        sx={{
          position: 'absolute',
          top: 8,
          right: 8,
          alignItems: 'center',
          bgcolor: 'background.paper',
          borderRadius: 1,
          boxShadow: 1,
          p: 0.25,
        }}
      >
        <Tooltip title={t('schema.zoomOut')}>
          <IconButton size="small" onClick={() => zoomBy(1 / 1.25)} aria-label={t('schema.zoomOut')}>
            <ZoomOutIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        <Typography variant="caption" sx={{ minWidth: 44, textAlign: 'center', color: 'text.secondary' }}>
          {Math.round(view.scale * 100)}%
        </Typography>
        <Tooltip title={t('schema.zoomIn')}>
          <IconButton size="small" onClick={() => zoomBy(1.25)} aria-label={t('schema.zoomIn')}>
            <ZoomInIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        <Tooltip title={t('schema.zoomReset')}>
          <IconButton size="small" onClick={reset} aria-label={t('schema.zoomReset')}>
            <CenterFocusStrongIcon fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>
    </Box>
  )
}

/** Neutral grayscale Mermaid theme: minimal cards and lines in both color schemes. */
function mermaidTheme(dark: boolean) {
  const mono = 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace'
  const common = {
    darkMode: dark ? 'true' : 'false',
    strokeWidth: 1,
    radius: 8,
    fontSize: 13,
    fontFamily: mono,
  }
  if (dark) {
    return {
      ...common,
      background: '#101418',
      primaryColor: '#23262a',
      secondaryColor: '#1b1e22',
      tertiaryColor: '#1b1e22',
      primaryTextColor: '#eef0f2',
      primaryBorderColor: '#4b5058',
      lineColor: '#d6d9de',
      textColor: '#eef0f2',
      nodeTextColor: '#eef0f2',
      mainBkg: '#23262a',
      nodeBorder: '#4b5058',
      rowOdd: '#2a2e33',
      rowEven: '#25282d',
      erRowOddTextColor: '#eef0f2',
      erRowEvenTextColor: '#eef0f2',
      edgeLabelBackground: '#181b1f',
      erEdgeLabelBackground: '#181b1f',
      erEdgeLabelColor: '#eef0f2',
      erMarkerFill: '#101418',
      clusterBkg: '#181b1f',
      clusterBorder: '#4b5058',
      titleColor: '#eef0f2',
    }
  }
  return {
    ...common,
    background: '#ffffff',
    primaryColor: '#f4f4f5',
    secondaryColor: '#fafafa',
    tertiaryColor: '#fafafa',
    primaryTextColor: '#18181b',
    primaryBorderColor: '#d4d4d8',
    lineColor: '#52525b',
    textColor: '#18181b',
    nodeTextColor: '#18181b',
    mainBkg: '#f4f4f5',
    nodeBorder: '#a1a1aa',
    rowOdd: '#ffffff',
    rowEven: '#f7f7f8',
    erRowOddTextColor: '#18181b',
    erRowEvenTextColor: '#18181b',
    edgeLabelBackground: '#ffffff',
    erEdgeLabelBackground: '#ffffff',
    erEdgeLabelColor: '#18181b',
    erMarkerFill: '#ffffff',
    clusterBkg: '#fafafa',
    clusterBorder: '#d4d4d8',
    titleColor: '#18181b',
  }
}

/** Post-styling for the SVG Mermaid emits: rounded cards, bold titles, muted column kinds. */
function mermaidCss(id: string, dark: boolean) {
  const muted = dark ? '#8d949e' : '#71717a'
  return `
#${id} g.node { clip-path: inset(0 round 8px); }
#${id} g.node rect.outer-path { rx: 8px; ry: 8px; }
#${id} g.node text.name { font-weight: 700; }
#${id} text.attribute-type, #${id} text.attribute-keys, #${id} text.attribute-comment { fill: ${muted}; }
#${id} .marker circle { fill: transparent; }
`
}

/** Renders a Mermaid diagram. The library is large, so it is loaded on demand. */
export function Mermaid({
  code,
  height,
  initialFit,
}: {
  code: string
  height?: number | string | 'fill'
  initialFit?: 'contain' | 'actual'
}) {
  const { t } = useTranslation()
  const dark = useIsDark()
  const id = 'mermaid' + useId().replace(/[^a-zA-Z0-9]/g, '')
  const [svg, setSvg] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    const timer = setTimeout(async () => {
      try {
        const mermaid = await loadMermaid()
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: 'strict',
          theme: 'base',
          themeVariables: mermaidTheme(dark),
        })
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
  return (
    <Zoomable height={height} initialFit={initialFit}>
      <style>{mermaidCss(id, dark)}</style>
      <Box sx={{ textAlign: 'center', '& svg': { maxWidth: '100%', height: 'auto' } }} dangerouslySetInnerHTML={{ __html: svg }} />
    </Zoomable>
  )
}

export interface DiagramSource {
  diagramType: 'none' | 'image' | 'mermaid'
  diagramMermaid?: string
  imageUrl?: string
}

export default function SchemaDiagram({
  schema,
  height,
  initialFit,
}: {
  schema: DiagramSource
  height?: number | string | 'fill'
  initialFit?: 'contain' | 'actual'
}) {
  const { t } = useTranslation()
  if (schema.diagramType === 'mermaid' && schema.diagramMermaid?.trim()) {
    return <Mermaid code={schema.diagramMermaid} height={height} initialFit={initialFit} />
  }
  if (schema.diagramType === 'image' && schema.imageUrl) {
    return (
      <Zoomable height={height} initialFit={initialFit}>
        {/* Diagrams are usually drawn on white: keep them readable in the dark theme. */}
        <Box
          component="img"
          src={schema.imageUrl}
          alt={t('schema.diagram')}
          draggable={false}
          sx={{ maxWidth: '100%', bgcolor: '#fff', borderRadius: 1 }}
        />
      </Zoomable>
    )
  }
  return <Typography color="text.secondary">{t('schema.noDiagram')}</Typography>
}
