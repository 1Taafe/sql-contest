import { forwardRef, lazy, Suspense } from 'react'
import { Box, Skeleton } from '@mui/material'
import type { Dbms } from '../api'

export interface SqlEditorHandle {
  /** Inserts text at the editor cursor, replacing the current selection. */
  insertText: (text: string) => void
  focus: () => void
}

export interface SqlEditorProps {
  value: string
  onChange?: (value: string) => void
  dialect?: Dbms
  readOnly?: boolean
  minHeight?: number
  maxHeight?: number
  /** Called on Ctrl+Enter / Cmd+Enter. */
  onRun?: () => void
  placeholder?: string
  /** Editing telemetry: characters inserted in one change, by typing or by pasting. */
  onInput?: (chars: number, pasted: boolean) => void
  onFocusChange?: (focused: boolean) => void
  /** Table and column names from the database schema for SQL autocomplete. */
  schema?: Record<string, string[]>
}

// CodeMirror is loaded on demand: guests and the home page do not need it.
const Impl = lazy(() => import('./SqlEditorImpl'))

const SqlEditor = forwardRef<SqlEditorHandle, SqlEditorProps>(function SqlEditor(props, ref) {
  return (
    <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, overflow: 'hidden', fontSize: 14 }}>
      <Suspense fallback={<Skeleton variant="rectangular" height={props.minHeight ?? 160} />}>
        <Impl {...props} ref={ref} />
      </Suspense>
    </Box>
  )
})

export default SqlEditor
