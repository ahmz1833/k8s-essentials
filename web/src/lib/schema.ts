export type Value = string | number | boolean | null | Value[] | { [key: string]: Value }
export type Values = { [key: string]: Value }

/** The parts of JSON Schema draft-07 that the forms understand. */
export type Schema = {
  type?: string | string[]
  title?: string
  description?: string
  properties?: Record<string, Schema>
  additionalProperties?: boolean | Schema
  items?: Schema
  required?: string[]
  enum?: Value[]
  default?: Value
  examples?: Value[]
  minimum?: number
  maximum?: number
  "x-ui-widget"?: string
}

export type Kind = "switch" | "choice" | "text" | "number" | "texts" | "items" | "group" | "yaml"

/** Picks the input for a field. Whatever has no input of its own is edited as YAML. */
export function kindOf(schema: Schema): Kind {
  const types = [schema.type ?? []].flat()
  if (schema.enum) return "choice"
  if (types.includes("string")) return "text"
  if (types[0] === "boolean") return "switch"
  if (types[0] === "integer" || types[0] === "number") return "number"
  if (types[0] === "array") {
    const items = schema.items ?? {}
    if (kindOf(items) === "text") return "texts"
    return kindOf(items) === "group" ? "items" : "yaml"
  }
  return schema.properties ? "group" : "yaml"
}

export function isMap(value: unknown): value is Values {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

/** Follows Helm: maps combine, and anything else is replaced. */
export function merge(base: Values, over: Values): Values {
  const merged = { ...base }
  for (const [key, value] of Object.entries(over)) {
    const below = merged[key]
    merged[key] = isMap(below) && isMap(value) ? merge(below, value) : value
  }
  return merged
}
