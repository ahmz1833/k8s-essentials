import * as monaco from "monaco-editor/editor/editor.api"
import "monaco-editor/editor/contrib/comment/browser/comment"
import "monaco-editor/editor/contrib/find/browser/findController"
import "monaco-editor/editor/contrib/folding/browser/folding"
import EditorWorker from "monaco-editor/editor/editor.worker?worker"
import { conf, language } from "monaco-editor/languages/definitions/yaml/yaml"
import { useEffect, useEffectEvent, useRef } from "react"

// Only YAML is loaded; the full package brings every language.
globalThis.MonacoEnvironment = { getWorker: () => new EditorWorker() }
monaco.languages.register({ id: "yaml" })
monaco.languages.setMonarchTokensProvider("yaml", language)
monaco.languages.setLanguageConfiguration("yaml", conf)

type Props = { label: string; value: string; dark: boolean; onChange: (value: string) => void }

export default function YamlEditor({ label, value, dark, onChange }: Props) {
  const container = useRef<HTMLDivElement>(null)
  const editor = useRef<monaco.editor.IStandaloneCodeEditor>(null)
  const changed = useEffectEvent((text: string) => {
    if (text !== value) onChange(text)
  })
  const initial = useEffectEvent(() => value)

  useEffect(() => {
    if (!container.current) return
    const created = monaco.editor.create(container.current, {
      value: initial(),
      language: "yaml",
      ariaLabel: label,
      automaticLayout: true,
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      tabSize: 2,
      insertSpaces: true,
      fontSize: 13,
      renderWhitespace: "boundary",
      padding: { top: 12, bottom: 12 },
    })
    created.onDidChangeModelContent(() => changed(created.getValue()))
    editor.current = created
    return () => {
      created.getModel()?.dispose()
      created.dispose()
    }
  }, [label])

  useEffect(() => {
    if (editor.current && editor.current.getValue() !== value) editor.current.setValue(value)
  }, [value])

  useEffect(() => monaco.editor.setTheme(dark ? "vs-dark" : "vs"), [dark])

  return <div ref={container} className="h-[calc(100dvh-16rem)] min-h-80 overflow-hidden rounded-xl border" />
}
