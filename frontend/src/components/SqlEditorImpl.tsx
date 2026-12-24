import { forwardRef, useImperativeHandle, useMemo, useRef } from 'react'
import CodeMirror, { EditorView, keymap, Prec, type ReactCodeMirrorRef } from '@uiw/react-codemirror'
import { sql, PostgreSQL, PLSQL } from '@codemirror/lang-sql'
import { useIsDark } from '../util'
import type { SqlEditorHandle, SqlEditorProps } from './SqlEditor'

// A single change bigger than this without a typing/pasting marker looks like
// a drag-and-drop or a scripted insert, not like typing.
const BIG_INSERT = 50

const SqlEditorImpl = forwardRef<SqlEditorHandle, SqlEditorProps>(function SqlEditorImpl(
  { value, onChange, dialect, readOnly, minHeight = 160, maxHeight = 420, onRun, placeholder, onInput, onFocusChange, schema },
  ref,
) {
  const dark = useIsDark()
  const editorRef = useRef<ReactCodeMirrorRef>(null)
  const run = useRef(onRun)
  run.current = onRun
  const input = useRef(onInput)
  input.current = onInput
  const focus = useRef(onFocusChange)
  focus.current = onFocusChange

  useImperativeHandle(
    ref,
    () => ({
      insertText: (text: string) => {
        const view = editorRef.current?.view
        if (!view) return
        const sel = view.state.selection.main
        view.dispatch({
          changes: { from: sel.from, to: sel.to, insert: text },
          selection: { anchor: sel.from + text.length },
          userEvent: 'input.type',
        })
        view.focus()
      },
      focus: () => editorRef.current?.view?.focus(),
    }),
    [],
  )

  const extensions = useMemo(
    () => [
      sql({ dialect: dialect === 'oracle' ? PLSQL : PostgreSQL, upperCaseKeywords: true, schema }),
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
      // Editing telemetry: how much text appeared by typing and by pasting.
      EditorView.updateListener.of((u) => {
        if (!u.docChanged) return
        let typed = 0
        let pasted = 0
        for (const tr of u.transactions) {
          if (!tr.docChanged) continue
          let inserted = 0
          tr.changes.iterChangedRanges((_fromA, _toA, fromB, toB) => {
            inserted += toB - fromB
          })
          if (inserted === 0) continue
          const typedEvent = tr.isUserEvent('input.type') || tr.isUserEvent('input.complete')
          if (tr.isUserEvent('input.paste') || (!typedEvent && inserted > BIG_INSERT)) pasted += inserted
          else typed += inserted
        }
        if (pasted) input.current?.(pasted, true)
        if (typed) input.current?.(typed, false)
      }),
      EditorView.domEventHandlers({
        focus: () => {
          focus.current?.(true)
          return false
        },
        blur: () => {
          focus.current?.(false)
          return false
        },
      }),
    ],
    [dialect, schema],
  )
  return (
    <CodeMirror
      ref={editorRef}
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
})

export default SqlEditorImpl
