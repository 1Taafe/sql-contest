import { useRef, useState, type ChangeEvent } from 'react'
import {
  Alert, Box, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, Paper, Radio, RadioGroup,
  Stack, Tab, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tabs, TextField, Tooltip, Typography,
} from '@mui/material'
import AddIcon from '@mui/icons-material/Add'
import EditIcon from '@mui/icons-material/Edit'
import DeleteIcon from '@mui/icons-material/Delete'
import ReplayIcon from '@mui/icons-material/Replay'
import UploadFileIcon from '@mui/icons-material/UploadFile'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api, get, type DbSchema, type Dbms, type Deployment } from '../api'
import { errorText, useMe, useNotify } from '../util'
import { Loading } from '../App'
import SchemaDiagram, { Mermaid } from '../components/SchemaDiagram'
import PageHeader from '../components/PageHeader'

const allDbms: Dbms[] = ['postgres', 'oracle']

type DiagramMode = 'single' | 'per-dbms'
interface DiagramDraft {
  type: DbSchema['diagramType']
  mermaid: string
  image: string | null // a newly chosen image as a data URL; null keeps the stored one
  imageUrl?: string // an image already stored on the server
}
const emptyDiagram = (): DiagramDraft => ({ type: 'none', mermaid: '', image: null })

function DeploymentChip({ dep }: { dep: Deployment }) {
  const { t } = useTranslation()
  return (
    <Tooltip title={dep.error ?? ''}>
      <Chip size="small" color={dep.status === 'ok' ? 'success' : 'error'} variant="outlined" label={`${t(`dbms.${dep.dbms}`)}: ${t(`schema.status.${dep.status}`)}`} />
    </Tooltip>
  )
}

function readFile(file: File, as: 'text' | 'dataUrl'): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = () => reject(reader.error)
    if (as === 'text') reader.readAsText(file)
    else reader.readAsDataURL(file)
  })
}

function SchemaDialog({ id, onClose }: { id: number | null; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const { dbms: configured } = useMe()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [scripts, setScripts] = useState<Record<Dbms, string>>({ postgres: '', oracle: '' })
  const [diagramMode, setDiagramMode] = useState<DiagramMode>('single')
  const [singleDiagram, setSingleDiagram] = useState<DiagramDraft>(emptyDiagram)
  const [diagrams, setDiagrams] = useState<Record<Dbms, DiagramDraft>>({ postgres: emptyDiagram(), oracle: emptyDiagram() })
  const [diagramTab, setDiagramTab] = useState<Dbms>(() => configured[0] ?? 'postgres')
  const [tab, setTab] = useState<Dbms>('postgres')
  const [saved, setSaved] = useState<DbSchema | null>(null)
  const scriptInput = useRef<HTMLInputElement>(null)

  const apply = (s: DbSchema) => {
    setSaved(s)
    setName(s.name)
    setDescription(s.description)
    setDiagramMode(s.diagramMode ?? 'single')
    setSingleDiagram({ type: s.diagramType, mermaid: s.diagramMermaid ?? '', image: null, imageUrl: s.imageUrl })
    const nextDiagrams: Record<Dbms, DiagramDraft> = { postgres: emptyDiagram(), oracle: emptyDiagram() }
    for (const d of allDbms) {
      const src = s.diagrams?.[d]
      if (src) {
        nextDiagrams[d] = {
          type: src.diagramType,
          mermaid: src.diagramMermaid ?? '',
          image: null,
          imageUrl: src.imageUrl,
        }
      }
    }
    setDiagrams(nextDiagrams)
    const next: Record<Dbms, string> = { postgres: '', oracle: '' }
    for (const d of s.deployments) next[d.dbms] = d.script ?? ''
    setScripts(next)
  }

  const q = useQuery({
    queryKey: ['schema', id],
    queryFn: async () => {
      const s = await get<DbSchema>(`/admin/schemas/${id}`)
      apply(s)
      return s
    },
    enabled: id !== null,
    staleTime: 0,
    gcTime: 0,
  })

  const save = useMutation({
    mutationFn: () => {
      const diagramFields = diagramMode === 'single'
        ? {
            diagramType: singleDiagram.type,
            diagramMermaid: singleDiagram.mermaid,
            diagramImage: singleDiagram.image,
          }
        : {
            diagrams: Object.fromEntries(allDbms.map((d) => [d, {
              diagramType: diagrams[d].type,
              diagramMermaid: diagrams[d].mermaid,
              diagramImage: diagrams[d].image,
            }])),
          }
      return api<DbSchema>(saved ? 'PUT' : 'POST', saved ? `/admin/schemas/${saved.id}` : '/admin/schemas', {
        name,
        description,
        diagramMode,
        ...diagramFields,
        scripts,
      })
    },
    onSuccess: (s) => {
      apply(s)
      void qc.invalidateQueries({ queryKey: ['schemas'] })
      const failed = s.deployments.some((d) => d.status !== 'ok')
      if (failed || s.warnings?.length) notify(t('schema.savedWithErrors'), 'warning')
      else {
        notify(t('schema.saved'))
        onClose()
      }
    },
    onError: fail,
  })

  const onScriptFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (file) setScripts({ ...scripts, [tab]: await readFile(file, 'text') })
  }
  const currentDiagram = diagramMode === 'single' ? singleDiagram : diagrams[diagramTab]
  const updateCurrentDiagram = (patch: Partial<DiagramDraft>) => {
    if (diagramMode === 'single') setSingleDiagram((prev) => ({ ...prev, ...patch }))
    else setDiagrams((prev) => ({ ...prev, [diagramTab]: { ...prev[diagramTab], ...patch } }))
  }
  const changeDiagramMode = (mode: DiagramMode) => {
    if (mode === diagramMode) return
    if (mode === 'per-dbms' && (singleDiagram.type === 'mermaid' || (singleDiagram.type === 'image' && singleDiagram.image))) {
      // Start per-DBMS drafts from the common diagram when their tabs are still empty.
      const copy: DiagramDraft = { ...singleDiagram, imageUrl: undefined }
      setDiagrams((prev) => {
        const next = { ...prev }
        for (const d of configured.length > 0 ? configured : allDbms) {
          const cur = next[d]
          if (cur.type === 'none' && !cur.mermaid.trim() && !cur.image && !cur.imageUrl) next[d] = { ...copy }
        }
        return next
      })
    }
    setDiagramMode(mode)
  }
  const onImageFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    if (file.size > 3 * 1024 * 1024) {
      notify(t('errors.invalid_image'), 'error')
      return
    }
    updateCurrentDiagram({ image: await readFile(file, 'dataUrl') })
  }

  const deployment = saved?.deployments.find((d) => d.dbms === tab)
  const hasScript = allDbms.some((d) => scripts[d].trim())
  const diagramImageMissing = diagramMode === 'single'
    ? singleDiagram.type === 'image' && !singleDiagram.image && !singleDiagram.imageUrl
    : allDbms.some((d) => diagrams[d].type === 'image' && !diagrams[d].image && !diagrams[d].imageUrl)

  return (
    <Dialog open onClose={save.isPending ? undefined : onClose} maxWidth="lg" fullWidth slotProps={{ paper: { sx: { height: 'calc(100% - 64px)' } } }}>
      <DialogTitle>{t(id === null && !saved ? 'schema.create' : 'schema.edit')}</DialogTitle>
      <DialogContent
        dividers
        sx={{
          // On narrow screens the whole content simply scrolls in one column;
          // the fixed-height two-pane grid squashes grid rows there.
          display: { xs: 'block', md: 'grid' }, gap: 2, flex: 1, minHeight: 0, alignItems: 'stretch',
          gridTemplateColumns: { md: 'minmax(0, 1fr) minmax(0, 1fr)' },
          overflowY: { xs: 'auto', md: 'hidden' },
          overflowX: 'hidden',
        }}
      >
        {q.isLoading ? (
          <Loading inline />
        ) : q.error ? (
          <Alert severity="error">{errorText(t, q.error)}</Alert>
        ) : (
          <>
            {/* On wide screens the form scrolls on its own; the diagram preview always fills the height. */}
            <Stack spacing={2} sx={{ minWidth: 0, minHeight: 0, mb: { xs: 2, md: 0 }, overflowY: { xs: 'visible', md: 'auto' }, overflowX: 'hidden' }}>
              <TextField label={t('common.name')} value={name} onChange={(e) => setName(e.target.value)} required autoFocus />
              <TextField label={t('common.description')} value={description} onChange={(e) => setDescription(e.target.value)} multiline maxRows={4} />

              <Box>
                <Typography variant="subtitle1">{t('schema.scripts')}</Typography>
                <Typography variant="body2" color="text.secondary">
                  {t('schema.scriptsHint')}
                </Typography>
              </Box>
              <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} sx={{ alignItems: { sm: 'center' }, borderBottom: 1, borderColor: 'divider' }}>
                <Tabs
                  value={tab}
                  onChange={(_, v) => setTab(v)}
                  variant="scrollable"
                  scrollButtons="auto"
                  sx={{ flexGrow: 1, minWidth: 0, borderBottom: { xs: 1, sm: 0 }, borderColor: 'divider' }}
                >
                  {allDbms.map((d) => (
                    <Tab key={d} value={d} label={t(`dbms.${d}`) + (scripts[d].trim() ? ' •' : '')} />
                  ))}
                </Tabs>
                <Button startIcon={<UploadFileIcon />} onClick={() => scriptInput.current?.click()} sx={{ alignSelf: { xs: 'flex-start', sm: 'center' }, mb: { xs: 1, sm: 0 } }}>
                  {t('schema.uploadScript')}
                </Button>
                <input ref={scriptInput} type="file" accept=".sql,.txt,text/plain" hidden onChange={onScriptFile} />
              </Stack>
              {!configured.includes(tab) && <Alert severity="warning">{t('schema.dbmsNotConfigured')}</Alert>}
              {deployment && deployment.status !== 'ok' && (
                <Alert severity="error" sx={{ whiteSpace: 'pre-wrap', fontFamily: 'monospace', fontSize: 13 }}>
                  {deployment.error}
                </Alert>
              )}
              {deployment?.status === 'ok' && <Alert severity="success">{t('schema.deployed')}</Alert>}
              <TextField
                value={scripts[tab]}
                onChange={(e) => setScripts({ ...scripts, [tab]: e.target.value })}
                multiline
                minRows={8}
                maxRows={18}
                placeholder={t(`schema.scriptPlaceholder.${tab}`)}
                slotProps={{ htmlInput: { style: { fontFamily: 'monospace', fontSize: 13 }, spellCheck: false } }}
              />
              {saved?.warnings?.map((w) => (
                <Alert key={w} severity="warning">
                  {w}
                </Alert>
              ))}

              <Typography variant="subtitle1">{t('schema.diagram')}</Typography>
              <RadioGroup row value={diagramMode} onChange={(e) => changeDiagramMode(e.target.value as DiagramMode)} sx={{ flexWrap: 'wrap' }}>
                <FormControlLabel value="single" control={<Radio />} label={t('schema.diagramModeSingle')} />
                <FormControlLabel value="per-dbms" control={<Radio />} label={t('schema.diagramModePerDbms')} />
              </RadioGroup>
              <Typography variant="body2" color="text.secondary">
                {t(diagramMode === 'single' ? 'schema.diagramModeSingleHint' : 'schema.diagramModePerDbmsHint')}
              </Typography>
              {diagramMode === 'per-dbms' && (
                <Tabs
                  value={diagramTab}
                  onChange={(_, v: Dbms) => setDiagramTab(v)}
                  variant="scrollable"
                  scrollButtons="auto"
                  sx={{ minHeight: 36, borderBottom: 1, borderColor: 'divider' }}
                >
                  {allDbms.map((d) => (
                    <Tab key={d} value={d} label={t(`dbms.${d}`)} sx={{ minHeight: 36, py: 0.5 }} />
                  ))}
                </Tabs>
              )}
              <RadioGroup row value={currentDiagram.type} onChange={(e) => updateCurrentDiagram({ type: e.target.value as DbSchema['diagramType'] })} sx={{ flexWrap: 'wrap' }}>
                <FormControlLabel value="none" control={<Radio />} label={t('schema.diagramNone')} />
                <FormControlLabel value="image" control={<Radio />} label={t('schema.diagramImage')} />
                <FormControlLabel value="mermaid" control={<Radio />} label={t('schema.diagramMermaid')} />
              </RadioGroup>
              {currentDiagram.type === 'image' && (
                <Box>
                  <Button component="label" variant="outlined" startIcon={<UploadFileIcon />}>
                    {t('schema.uploadImage')}
                    <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden onChange={onImageFile} />
                  </Button>
                </Box>
              )}
              {currentDiagram.type === 'mermaid' && (
                <TextField
                  value={currentDiagram.mermaid}
                  onChange={(e) => updateCurrentDiagram({ mermaid: e.target.value })}
                  multiline
                  minRows={10}
                  maxRows={24}
                  placeholder={'erDiagram\n    DEPARTMENTS ||--o{ EMPLOYEES : has\n    EMPLOYEES {\n        int id PK\n        string name\n    }'}
                  slotProps={{ htmlInput: { style: { fontFamily: 'monospace', fontSize: 13 }, spellCheck: false } }}
                />
              )}
            </Stack>
            {/* On narrow screens the preview gets a fixed height (there is no pane to fill); on wide it fills the pane. */}
            <Box sx={{ minWidth: 0, minHeight: 0, height: { xs: 'clamp(300px, 60vh, 480px)', md: 'auto' }, display: 'flex', flexDirection: 'column' }}>
              {currentDiagram.type === 'image' && (currentDiagram.image || currentDiagram.imageUrl) && (
                <SchemaDiagram schema={{ diagramType: 'image', imageUrl: currentDiagram.image ?? currentDiagram.imageUrl }} height="fill" />
              )}
              {currentDiagram.type === 'image' && !currentDiagram.image && !currentDiagram.imageUrl && (
                <Typography color="text.secondary">{t('schema.noDiagram')}</Typography>
              )}
              {currentDiagram.type === 'mermaid' && (
                <Paper variant="outlined" sx={{ p: 1, minHeight: 240, flex: 1, display: 'flex', flexDirection: 'column' }}>
                  {currentDiagram.mermaid.trim() ? <Mermaid code={currentDiagram.mermaid} height="fill" /> : <Typography color="text.secondary">{t('schema.noDiagram')}</Typography>}
                </Paper>
              )}
              {currentDiagram.type === 'none' && <Typography color="text.secondary">{t('schema.noDiagram')}</Typography>}
            </Box>
          </>
        )}
      </DialogContent>
      <DialogActions>
        <Typography variant="body2" color="text.secondary" sx={{ flexGrow: 1, pl: 2 }}>
          {save.isPending && t('schema.deploying')}
        </Typography>
        <Button onClick={onClose} disabled={save.isPending}>
          {t('common.close')}
        </Button>
        <Button
          variant="contained"
          disabled={save.isPending || !name.trim() || !hasScript || diagramImageMissing}
          onClick={() => save.mutate()}
        >
          {t('schema.saveAndDeploy')}
        </Button>
      </DialogActions>
    </Dialog>
  )
}

export default function Schemas() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { notify, fail } = useNotify()
  const [editing, setEditing] = useState<number | null | undefined>(undefined) // undefined: closed, null: new
  const q = useQuery({ queryKey: ['schemas'], queryFn: () => get<DbSchema[]>('/admin/schemas') })

  const redeploy = useMutation({
    mutationFn: (id: number) => api<DbSchema>('POST', `/admin/schemas/${id}/deploy`),
    onSuccess: (s) => {
      void qc.invalidateQueries({ queryKey: ['schemas'] })
      const bad = s.deployments.filter((d) => d.status !== 'ok').map((d) => `${d.dbms}: ${d.error}`)
      const problems = [...bad, ...(s.warnings ?? [])]
      if (problems.length) notify(problems.join('\n'), 'warning')
      else notify(t('schema.redeployed'))
    },
    onError: fail,
  })
  const remove = useMutation({
    mutationFn: (id: number) => api('DELETE', `/admin/schemas/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['schemas'] }),
    onError: fail,
  })

  return (
    <Stack spacing={2}>
      <PageHeader
        title={<Typography variant="h4">{t('nav.schemas')}</Typography>}
        actions={
          <Button variant="contained" startIcon={<AddIcon />} onClick={() => setEditing(null)}>
            {t('schema.create')}
          </Button>
        }
      />
      <Typography color="text.secondary">{t('schema.about')}</Typography>
      {q.error && <Alert severity="error">{errorText(t, q.error)}</Alert>}
      {q.isLoading ? (
        <Loading />
      ) : (
        <TableContainer component={Paper} variant="outlined">
          <Table>
            <TableHead>
              <TableRow>
                <TableCell>{t('common.name')}</TableCell>
                <TableCell>{t('schema.deployments')}</TableCell>
                <TableCell align="right">{t('schema.usedIn')}</TableCell>
                <TableCell />
              </TableRow>
            </TableHead>
            <TableBody>
              {q.data?.map((s) => (
                <TableRow key={s.id} hover>
                  <TableCell>
                    {s.name}
                    <Typography variant="body2" color="text.secondary">
                      {s.description}
                    </Typography>
                  </TableCell>
                  <TableCell>
                    <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap', rowGap: 1 }}>
                      {s.deployments.map((d) => (
                        <DeploymentChip key={d.dbms} dep={d} />
                      ))}
                    </Stack>
                  </TableCell>
                  <TableCell align="right">{s.contests}</TableCell>
                  <TableCell align="right" sx={{ whiteSpace: 'nowrap' }}>
                    <Tooltip title={t('common.edit')}>
                      <IconButton onClick={() => setEditing(s.id)}>
                        <EditIcon />
                      </IconButton>
                    </Tooltip>
                    <Tooltip title={t('schema.redeploy')}>
                      <span>
                        <IconButton disabled={redeploy.isPending} onClick={() => window.confirm(t('schema.redeployConfirm')) && redeploy.mutate(s.id)}>
                          <ReplayIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title={t('common.delete')}>
                      <IconButton onClick={() => window.confirm(t('schema.deleteConfirm', { name: s.name })) && remove.mutate(s.id)}>
                        <DeleteIcon />
                      </IconButton>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
              {q.data?.length === 0 && (
                <TableRow>
                  <TableCell colSpan={4} align="center" sx={{ color: 'text.secondary', py: 4 }}>
                    {t('schema.empty')}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </TableContainer>
      )}
      {editing !== undefined && <SchemaDialog id={editing} onClose={() => setEditing(undefined)} />}
    </Stack>
  )
}
