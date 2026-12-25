import { type Document, isCollection, isMap, isNode, isScalar, isSeq, type Node, parse, parseDocument, stringify, visit, YAMLMap } from "yaml"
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
  try {
    return change(parseDocument(content), content, path, value)
  } catch {
    // Another setting refers to this one with an alias, so each gets its own copy.
    return change(withoutAliases(parseDocument(content)), content, path, value)
  }
}

function change(document: Document, content: string, path: Path, value: Value | undefined): string {
  if (!isMap(document.contents)) document.contents = document.createNode({}) as unknown as typeof document.contents
  const root = document.contents as unknown as YAMLMap
  if (value === undefined) {
    remove(document, path)
  } else {
    prepare(document, path)
    document.setIn(path, updated(document, document.getIn(path, true), value))
  }
  if (root.items.length > 0 && !content.trimStart().startsWith("{")) root.flow = false
  if (root.items.length === 0 && !document.commentBefore && !root.comment) return ""
  return document.toString({ lineWidth: 0, flowCollectionPadding: false, ...styleOf(content) })
}

/** Reuses the nodes that are already there, because they hold the comments. */
function updated(document: Document, node: unknown, value: Value): Node {
  if (isScalar(node) && (value === null || typeof value !== "object")) {
    node.value = value
    return node
  }
  if (isMap(node) && isPlainMap(value)) {
    for (const key of Object.keys(node.toJS(document) as Values)) if (!(key in value)) node.delete(key)
    for (const [key, item] of Object.entries(value)) node.set(key, updated(document, node.get(key, true), item))
    return node
  }
  if (isSeq(node) && Array.isArray(value)) {
    const old = node.items.map((item) => ({ item, text: JSON.stringify(isNode(item) ? item.toJS(document) : item) }))
    const sameLength = old.length === value.length
    node.items = value.map((item, index) => {
      if (sameLength) return updated(document, old[index]?.item, item)
      const same = old.findIndex(({ text }) => text === JSON.stringify(item))
      return same < 0 ? document.createNode(item) : old.splice(same, 1)[0]?.item
    })
    return node
  }
  return document.createNode(value)
}

function withoutAliases(document: Document) {
  visit(document, { Alias: (_, alias) => alias.resolve(document)?.clone() as Node | undefined })
  visit(document, {
    Node: (_, node) => {
      if ("anchor" in node) delete node.anchor
    },
  })
  return document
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

