import { type Document, isCollection, isMap, isScalar, parse, parseDocument, stringify, YAMLMap } from "yaml"
import { isMap as isPlainMap, type Value, type Values } from "./schema"

export type Path = (string | number)[]

/** Reads a settings file, or returns why it can't be read. */
export function read(content: string): { values: Values; error?: string } {
  const document = parseDocument(content)
  const problem = document.errors[0]
  if (problem) return { values: {}, error: problem.message }
  const values: unknown = document.toJS()
  if (values === null || values === undefined) return { values: {} }
  return isPlainMap(values) ? { values } : { values: {}, error: "The file must hold settings, such as name: value." }
}

/** Changes one setting and keeps comments, order and style. Undefined removes the setting. */
export function edit(content: string, path: Path, value: Value | undefined): string {
  const document = parseDocument(content)
  if (!isMap(document.contents)) document.contents = document.createNode({}) as unknown as typeof document.contents
  const root = document.contents as unknown as YAMLMap
  if (value === undefined) {
    remove(document, path)
  } else {
    prepare(document, path)
    document.setIn(path, document.createNode(value))
  }
  if (root.items.length > 0 && !content.trimStart().startsWith("{")) root.flow = false
  if (root.items.length === 0 && !document.commentBefore && !root.comment) return ""
  return document.toString({ lineWidth: 0, flowCollectionPadding: false, ...styleOf(content) })
}

function remove(document: Document, path: Path) {
  document.deleteIn(path)
  for (let depth = path.length - 1; depth > 0; depth--) {
    const parent = document.getIn(path.slice(0, depth), true)
    if (!isMap(parent) || parent.items.length > 0 || typeof path[depth - 1] === "number") return
    document.deleteIn(path.slice(0, depth))
  }
}

/** Creates missing parents, and replaces empty ones such as "metrics:". */
function prepare(document: Document, path: Path) {
  for (let depth = 1; depth < path.length; depth++) {
    const parent = document.getIn(path.slice(0, depth), true)
    if (isCollection(parent)) continue
    if (parent === undefined || (isScalar(parent) && parent.value === null)) {
      document.setIn(path.slice(0, depth), typeof path[depth] === "number" ? document.createNode([]) : new YAMLMap())
    }
  }
}

function styleOf(content: string) {
  const indent = /^( +)[^\s#-]/m.exec(content)?.[1]?.length ?? 2
  return { indent: Math.min(8, Math.max(2, indent)), indentSeq: !/^( *)[^\s#-][^\n]*:[ \t]*\n\1- /m.test(content) }
}

export function toYaml(value: Value | undefined): string {
  return value === undefined ? "" : stringify(value, { lineWidth: 0 })
}

export function fromYaml(text: string): Value | undefined {
  const value = parse(text) as Value | undefined
  return value ?? undefined
}

