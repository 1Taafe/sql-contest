import { useEffect, useMemo, useState } from 'react'
import {
  Box, Chip, Collapse, IconButton, InputAdornment, Paper, Stack, Tab, Tabs, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import CloseIcon from '@mui/icons-material/Close'
import ExpandLessIcon from '@mui/icons-material/ExpandLess'
import ExpandMoreIcon from '@mui/icons-material/ExpandMore'
import OpenInNewIcon from '@mui/icons-material/OpenInNew'
import SearchIcon from '@mui/icons-material/Search'
import { useTranslation } from 'react-i18next'
import type { SchemaInfo } from '../api'
import { parseMermaidEr, type ParsedSchema, type SchemaColumn } from '../schema'
import SchemaDiagram from './SchemaDiagram'

export type SchemaPanelMode = 'tables' | 'diagram'

interface SchemaPanelProps {
  schema: SchemaInfo
  parsed?: ParsedSchema
  mode: SchemaPanelMode
  onModeChange: (mode: SchemaPanelMode) => void
  onClose?: () => void
  onOpenFullscreen: () => void
  /** When provided, table and column names can be inserted into the SQL editor. */
  onInsert?: (text: string) => void
}

function ColumnRow({ column, onInsert }: { column: SchemaColumn; onInsert?: (text: string) => void }) {
  const { t } = useTranslation()
  return (
    <Box
      onDoubleClick={() => onInsert?.(column.name)}
      sx={{
        display: 'flex',
        flexWrap: 'wrap',
        alignItems: 'center',
        gap: 0.5,
        px: 1,
        py: 0.35,
        mx: 0.5,
        borderRadius: 1,
        cursor: onInsert ? 'pointer' : 'default',
        '&:hover': { bgcolor: 'action.hover' },
      }}
    >
      <Typography component="span" sx={{ fontFamily: 'monospace', fontWeight: 600, fontSize: 13, overflowWrap: 'anywhere', minWidth: 0 }}>
        {column.name}
      </Typography>
      {column.keys.map((key) => (
        <Chip
          key={key}
          size="small"
          variant="outlined"
          color={key === 'PK' ? 'primary' : key === 'FK' ? 'secondary' : 'default'}
          label={key}
          sx={{ height: 18, '& .MuiChip-label': { px: 0.5, fontSize: 10, fontWeight: 700 } }}
        />
      ))}
      {column.notNull && (
        <Chip
          size="small"
          variant="outlined"
          label="NOT NULL"
          sx={{ height: 18, '& .MuiChip-label': { px: 0.5, fontSize: 10, fontWeight: 700 } }}
        />
      )}
      <Typography component="span" variant="caption" color="text.secondary" sx={{ fontFamily: 'monospace', overflowWrap: 'anywhere' }}>
        {column.type}
      </Typography>
      {column.references && (
        <Typography component="span" variant="caption" color="secondary.main" sx={{ fontFamily: 'monospace', overflowWrap: 'anywhere' }}>
          → {column.references.table}.{column.references.column}
        </Typography>
      )}
      {column.comment && (
        <Typography component="span" variant="caption" color="text.secondary" sx={{ overflowWrap: 'anywhere' }}>
          · {column.comment}
        </Typography>
      )}
      {onInsert && (
        <Tooltip title={t('schema.insertColumn')}>
          <IconButton
            size="small"
            aria-label={t('schema.insertColumn')}
            onClick={(e) => {
              e.stopPropagation()
              onInsert(column.name)
            }}
            sx={{ ml: 'auto', p: 0.25 }}
          >
            <AddIcon sx={{ fontSize: 14 }} />
          </IconButton>
        </Tooltip>
      )}
    </Box>
  )
}

/** The persistent participant-facing schema browser: table cards plus the ER diagram. */
export default function SchemaPanel({
  schema,
  parsed,
  mode,
  onModeChange,
  onClose,
  onOpenFullscreen,
  onInsert,
}: SchemaPanelProps) {
  const { t } = useTranslation()
  const parsedSchema = useMemo(
    () => parsed ?? parseMermaidEr(schema.diagramType === 'mermaid' ? schema.diagramMermaid ?? '' : ''),
    [parsed, schema],
  )
  const hasTables = parsedSchema.tables.length > 0
  const hasDiagram =
    (schema.diagramType === 'mermaid' && !!schema.diagramMermaid?.trim()) ||
    (schema.diagramType === 'image' && !!schema.imageUrl)
  const effectiveMode: SchemaPanelMode = mode === 'diagram'
    ? (hasDiagram ? 'diagram' : 'tables')
    : (hasTables ? 'tables' : 'diagram')

  const [query, setQuery] = useState('')
  const [selectedTable, setSelectedTable] = useState<string | null>(null)
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})

  useEffect(() => {
    setQuery('')
    setSelectedTable(null)
    const next: Record<string, boolean> = {}
    for (const table of parsedSchema.tables) next[table.name] = true
    setExpanded(next)
  }, [parsedSchema])

  const q = query.trim().toLowerCase()
  const visibleTables = parsedSchema.tables.filter(
    (table) =>
      !q ||
      table.name.toLowerCase().includes(q) ||
      table.columns.some(
        (column) =>
          column.name.toLowerCase().includes(q) ||
          column.type.toLowerCase().includes(q) ||
          column.comment.toLowerCase().includes(q),
      ),
  )
  const relatedTables = useMemo(() => {
    if (!selectedTable) return null
    const table = parsedSchema.tables.find((item) => item.name === selectedTable)
    return new Set([selectedTable, ...(table?.related ?? [])])
  }, [parsedSchema, selectedTable])

  return (
    <Box sx={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0, minWidth: 0 }}>
      <Stack
        direction="row"
        spacing={0.5}
        sx={{ alignItems: 'center', px: 1.5, py: 1, borderBottom: 1, borderColor: 'divider', minWidth: 0 }}
      >
        <Typography variant="subtitle1" noWrap sx={{ flexGrow: 1, minWidth: 0 }}>
          {t('schema.title', { name: schema.name })}
        </Typography>
        <Tooltip title={t('schema.openNewTab')}>
          <IconButton size="small" onClick={onOpenFullscreen} aria-label={t('schema.openNewTab')}>
            <OpenInNewIcon fontSize="small" />
          </IconButton>
        </Tooltip>
        {onClose && (
          <Tooltip title={t('schema.hide')}>
            <IconButton size="small" onClick={onClose} aria-label={t('schema.hide')}>
              <CloseIcon fontSize="small" />
            </IconButton>
          </Tooltip>
        )}
      </Stack>

      {hasTables && hasDiagram && (
        <Tabs
          value={effectiveMode}
          onChange={(_, value: SchemaPanelMode) => onModeChange(value)}
          variant="fullWidth"
          sx={{ minHeight: 40, borderBottom: 1, borderColor: 'divider' }}
        >
          <Tab value="tables" label={t('schema.tables')} sx={{ minHeight: 40, py: 0.5 }} />
          <Tab value="diagram" label={t('schema.relations')} sx={{ minHeight: 40, py: 0.5 }} />
        </Tabs>
      )}

      {effectiveMode === 'tables' ? (
        hasTables ? (
          <>
            <Box sx={{ p: 1.5, pb: 1 }}>
              <TextField
                size="small"
                fullWidth
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('schema.search')}
                slotProps={{
                  input: {
                    startAdornment: (
                      <InputAdornment position="start">
                        <SearchIcon fontSize="small" />
                      </InputAdornment>
                    ),
                  },
                }}
              />
            </Box>
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden', minWidth: 0, px: 1.5, pb: 1.5 }}>
              {visibleTables.length === 0 ? (
                <Typography variant="body2" color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>
                  {t('schema.emptySearch')}
                </Typography>
              ) : (
                <Stack spacing={1}>
                  {visibleTables.map((table) => {
                    const isSelected = selectedTable === table.name
                    const isRelated = !!relatedTables?.has(table.name)
                    const open = q ? true : (expanded[table.name] ?? true)
                    return (
                      <Paper
                        key={table.name}
                        variant="outlined"
                        sx={{
                          overflow: 'hidden',
                          opacity: relatedTables && !isRelated ? 0.5 : 1,
                          borderColor: isSelected ? 'primary.main' : relatedTables && isRelated ? 'primary.light' : 'divider',
                          transition: 'opacity 0.15s',
                        }}
                      >
                        <Stack
                          direction="row"
                          spacing={0.5}
                          sx={{ alignItems: 'center', px: 0.5, py: 0.35, bgcolor: isSelected ? 'action.selected' : 'action.hover' }}
                        >
                          <IconButton
                            size="small"
                            onClick={() => setExpanded((prev) => ({ ...prev, [table.name]: !open }))}
                            aria-label={open ? t('schema.collapseTable') : t('schema.expandTable')}
                          >
                            {open ? <ExpandLessIcon fontSize="small" /> : <ExpandMoreIcon fontSize="small" />}
                          </IconButton>
                          <Box
                            component="button"
                            type="button"
                            onClick={(e) => {
                              if (e.detail > 1) return
                              setSelectedTable((prev) => (prev === table.name ? null : table.name))
                            }}
                            onDoubleClick={() => onInsert?.(table.name)}
                            title={onInsert ? t('schema.insertTable') : undefined}
                            sx={{
                              flexGrow: 1,
                              minWidth: 0,
                              textAlign: 'left',
                              border: 0,
                              p: 0,
                              bgcolor: 'transparent',
                              color: 'inherit',
                              font: 'inherit',
                              cursor: 'pointer',
                            }}
                          >
                            <Typography variant="subtitle2" noWrap sx={{ fontFamily: 'monospace', fontWeight: 700 }}>
                              {table.name}
                            </Typography>
                          </Box>
                          {onInsert && (
                            <Tooltip title={t('schema.insertTable')}>
                              <IconButton
                                size="small"
                                aria-label={t('schema.insertTable')}
                                onClick={() => onInsert(table.name)}
                                sx={{ p: 0.25 }}
                              >
                                <AddIcon fontSize="small" />
                              </IconButton>
                            </Tooltip>
                          )}
                        </Stack>
                        <Collapse in={open}>
                          <Box sx={{ py: 0.5 }}>
                            {table.columns.map((column) => (
                              <ColumnRow key={column.name} column={column} onInsert={onInsert} />
                            ))}
                            {table.related.length > 0 && (
                              <Box sx={{ px: 1, pt: 0.5, display: 'flex', gap: 0.5, flexWrap: 'wrap', alignItems: 'center' }}>
                                <Typography variant="caption" color="text.secondary">
                                  {t('schema.links')}:
                                </Typography>
                                {table.related.map((name) => (
                                  <Chip
                                    key={name}
                                    size="small"
                                    variant="outlined"
                                    label={name}
                                    onClick={() => setSelectedTable(name)}
                                    sx={{ height: 20, maxWidth: '100%', fontFamily: 'monospace', '& .MuiChip-label': { px: 0.75, fontSize: 11, overflow: 'hidden', textOverflow: 'ellipsis' } }}
                                  />
                                ))}
                              </Box>
                            )}
                          </Box>
                        </Collapse>
                      </Paper>
                    )
                  })}
                </Stack>
              )}
            </Box>
          </>
        ) : (
          <Typography color="text.secondary" sx={{ p: 2 }}>
            {t('schema.noDiagram')}
          </Typography>
        )
      ) : (
        <Box sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', p: 1 }}>
          {hasDiagram ? (
            <SchemaDiagram schema={schema} height="fill" initialFit="actual" />
          ) : (
            <Typography color="text.secondary">{t('schema.noDiagram')}</Typography>
          )}
        </Box>
      )}
    </Box>
  )
}
