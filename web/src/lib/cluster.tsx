import { useQuery, useQueryClient } from "@tanstack/react-query"
import { createContext, type ReactNode, useContext, useEffect, useState } from "react"
import { api, type Cluster, type ConfigFile, type Job, type Setup } from "./api"
import { edit, type Path, read } from "./edit"
import type { Value, Values } from "./schema"

type ClusterState = {
  setup: Setup
  cluster: Cluster
  /** Files with changes that are not saved yet. */
  unsaved: string[]
  /** The text of a file including unsaved changes, or undefined if there is no such file. */
  text: (path: string) => string | undefined
  values: (path: string) => Values
  write: (path: string, content: string) => void
  change: (file: string, path: Path, value: Value | undefined) => void
  save: () => Promise<void>
  discard: () => void
  remove: (path: string) => Promise<void>
  job: Job | null
  run: (start: () => Promise<Job>) => Promise<void>
  refresh: () => Promise<void>
}

const Context = createContext<ClusterState | null>(null)

export function useCluster() {
  const state = useContext(Context)
  if (!state) throw new Error("useCluster needs a ClusterProvider")
  return state
}

export function ClusterProvider({ setup, name, fallback, children }: { setup: Setup; name: string; fallback: (problem: Error | null) => ReactNode; children: ReactNode }) {
  const client = useQueryClient()
  const { data: cluster, error } = useQuery({ queryKey: ["cluster", name], queryFn: () => api.cluster(name) })
  const [drafts, setDrafts] = useState<Record<string, ConfigFile>>({})
  const unsaved = Object.keys(drafts)

  useEffect(() => {
    if (unsaved.length === 0) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [unsaved.length])

  if (!cluster) return fallback(error)

  const saved = (path: string) => cluster.files.find((file) => file.path === path)
  const text = (path: string) => drafts[path]?.content ?? saved(path)?.content
  const refresh = async () => {
    await Promise.all([
      client.invalidateQueries({ queryKey: ["cluster", name] }),
      client.invalidateQueries({ queryKey: ["clusters"] }),
      client.invalidateQueries({ queryKey: ["live", name] }),
    ])
  }

  // Works on the latest draft, because one click can change several settings.
  const update = (path: string, next: (content: string) => string) => {
    setDrafts((current) => {
      const { [path]: draft, ...others } = current
      const original = saved(path)
      const content = next(draft?.content ?? original?.content ?? "")
      if (original?.content === content) return others
      // The version it was based on stays, so that saving notices an edit made elsewhere.
      return { ...others, [path]: { path, content, version: draft?.version ?? original?.version ?? "" } }
    })
  }

  const state: ClusterState = {
    setup,
    cluster,
    unsaved,
    text,
    values: (path) => read(text(path) ?? "").values,
    write: (path, content) => update(path, () => content),
    change: (file, path, value) => update(file, (content) => edit(content, path, value)),
    save: async () => {
      try {
        for (const draft of Object.values(drafts)) {
          await api.save(name, draft)
          setDrafts(({ [draft.path]: _, ...others }) => others)
        }
      } finally {
        await refresh()
      }
    },
    discard: () => setDrafts({}),
    remove: async (path) => {
      const file = saved(path)
      if (file) await api.remove(name, file)
      setDrafts(({ [path]: _, ...others }) => others)
      await refresh()
    },
    job: cluster.job,
    run: async (start) => {
      const job = await start()
      client.setQueryData(["cluster", name], { ...cluster, job })
    },
    refresh,
  }
  return <Context value={state}>{children}</Context>
}
