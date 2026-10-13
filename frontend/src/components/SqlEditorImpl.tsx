import { useMemo, useRef } from 'react'
import CodeMirror, { EditorView, keymap, Prec } from '@uiw/react-codemirror'
import { sql, PostgreSQL, PLSQL } from '@codemirror/lang-sql'
import { useIsDark } from '../util'
import type { SqlEditorProps } from './SqlEditor'

export default function SqlEditorImpl({ value, onChange, dialect, readOnly, minHeight = 160, maxHeight = 420, onRun, placeholder }: SqlEditorProps) {
  const dark = useIsDark()
  const run = useRef(onRun)
  run.current = onRun
  const extensions = useMemo(
    () => [
      sql({ dialect: dialect === 'oracle' ? PLSQL : PostgreSQL, upperCaseKeywords: true }),
      Prec.highest(
        // Ctrl+Enter everywhere, plus Cmd+Enter on macOS.
        keymap.of(
          ['Ctrl-Enter', 'Mod-Enter'].map((key) => ({
            key,
            run: () => {
              run.current?.()
              return true
            },
          })),
        ),
      ),
      EditorView.lineWrapping,
    ],
    [dialect],
  )
  return (
    <CodeMirror
      value={value}
      onChange={onChange}
      extensions={extensions}
      theme={dark ? 'dark' : 'light'}
      readOnly={readOnly}
      editable={!readOnly}
      minHeight={`${minHeight}px`}
      maxHeight={`${maxHeight}px`}
      placeholder={placeholder}
      basicSetup={{ foldGutter: false, highlightActiveLine: !readOnly, highlightActiveLineGutter: !readOnly }}
    />
  )
}
