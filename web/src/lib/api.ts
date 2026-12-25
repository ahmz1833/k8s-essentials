import type { Schema, Values } from "./schema"
import { authorization } from "./session"

export type Operator = {
  name: string
  title: string
  description: string
  category: string
  homepage: string
  minKubernetes?: string
  requirements?: string[]
  chart: { repository: string; name: string; version: string; minVersion?: string }
  namespace: string
  requires?: string[]
  values?: Values
  schema: Schema
}

export type ClusterInfo = { name: string; description: string; context: string }

export type Setup = {
  operators: Operator[]
  clusterSchema: Schema
  operatorsSchema: { additionalProperties: Schema }
  charts: Record<"platform" | "tenant", { schema: Schema; defaults: Values }>
  examples: ClusterInfo[]
}

export type ConfigFile = { path: string; content: string; version: string }

export type Job = {
  id: string
  cluster: string
  /** The kubeconfig context it changes, or empty until that is known. */
  context: string
  state: "running" | "confirm" | "done" | "failed" | "cancelled"
  problem?: string
  releases: string[]
  kubeconfigs: string[]
}

export type Cluster = { name: string; files: ConfigFile[]; extras: string[]; problem: string; job: Job | null }

export type Status = {
  kubernetesVersion: string
  nodes: { name: string; ready: boolean; version: string; warnings: string[] }[]
  releases: { name: string; namespace: string; status: string; version: string; wanted?: string; updated: string }[]
  quotas: { namespace: string; hard: Record<string, string> | null; used: Record<string, string> | null }[]
  pods: { namespace: string; name: string; reason: string; restarts: number }[]
  certificates: { namespace: string; name: string; ready: boolean; expires?: string }[]
  databases: { namespace: string; name: string; instances: number; ready: number; backup: boolean; backupFailed: boolean; replica: boolean }[]
  defaultStorageClasses: string[]
  problems: string[]
}

export type AccessEntry = { tenant: string; identity: string; role: string; expires?: string; created?: string }

export type AccessChange = {
  action: "add-user" | "add-pipeline" | "rotate" | "revoke"
  tenant: string
  name: string
  role?: string
  keepOld?: boolean
}

async function send(method: string, path: string, body?: BodyInit, signal?: AbortSignal): Promise<Response> {
  const response = await fetch(`/api/${path}`, { method, body, signal, headers: authorization() })
  if (response.ok) return response
  const text = await response.text()
  let message = text
  try {
    message = (JSON.parse(text) as { error: string }).error
  } catch {
    // Some errors are plain text.
  }
  throw new Error(message)
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  return (await send(method, path, body === undefined ? undefined : JSON.stringify(body))).json() as Promise<T>
}

/** Passes on every line of a job's stream until it ends. */
async function follow(job: string, signal: AbortSignal, onUpdate: (update: { job: Job; log: string }) => void) {
  const response = await send("GET", `jobs/${job}/events`, undefined, signal)
  const reader = response.body!.pipeThrough(new TextDecoderStream()).getReader()
  let rest = ""
  for (;;) {
    const { done, value } = await reader.read()
    if (done) return
    const lines = (rest + value).split("\n")
    rest = lines.pop() ?? ""
    for (const line of lines) onUpdate(JSON.parse(line) as { job: Job; log: string })
  }
}

const filePath = (cluster: string, path: string) => `clusters/${cluster}/files/${path}`

export const api = {
  setup: () => call<Setup>("GET", "setup"),
  contexts: () => call<string[]>("GET", "contexts"),
  clusters: () => call<ClusterInfo[]>("GET", "clusters"),
  addCluster: (body: { name: string; example: string; context: string }) => call("POST", "clusters", body),
  cluster: (name: string) => call<Cluster>("GET", `clusters/${name}`),
  save: (cluster: string, file: ConfigFile) =>
    call<{ version: string; problem: string }>("PUT", filePath(cluster, file.path), { content: file.content, version: file.version }),
  remove: (cluster: string, file: ConfigFile) => call("DELETE", `${filePath(cluster, file.path)}?version=${file.version}`),
  suggestions: (cluster: string) => call<Record<string, string[]>>("GET", `clusters/${cluster}/suggestions`),
  status: (cluster: string) => call<Status>("GET", `clusters/${cluster}/status`),
  access: (cluster: string) => call<AccessEntry[]>("GET", `clusters/${cluster}/access`),
  changeAccess: (cluster: string, change: AccessChange) => call<Job>("POST", `clusters/${cluster}/access`, change),
  apply: (cluster: string, only: string[]) => call<Job>("POST", `clusters/${cluster}/apply`, { only }),
  answer: (job: string, accept: boolean) => call("POST", `jobs/${job}/answer`, { accept }),
  cancel: (job: string) => call("POST", `jobs/${job}/cancel`),
  follow,
}

// Kubeconfigs are fetched with POST, so that no link to one stays in the browser's history.
export async function downloadKubeconfig(path: string, fields: Record<string, string>, name: string) {
  const response = await send("POST", path, new URLSearchParams(fields))
  const link = document.createElement("a")
  link.href = URL.createObjectURL(await response.blob())
  link.download = `${name.replaceAll("/", "_")}.kubeconfig`
  link.click()
  URL.revokeObjectURL(link.href)
}
