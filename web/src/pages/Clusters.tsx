import { Loading, Notice, PageHeader } from "@/components/Page"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api, type Setup } from "@/lib/api"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { cn } from "cn"
import { ChevronRight } from "lucide-react"
import { useState } from "react"
import { Link, useLocation } from "wouter"

export function Clusters({ setup }: { setup: Setup }) {
  const { data: clusters, error } = useQuery({ queryKey: ["clusters"], queryFn: api.clusters })
  if (error) return <Notice tone="error">{error.message}</Notice>
  if (!clusters) return <Loading />
  return (
    <main className="mx-auto grid max-w-3xl gap-10 px-6 py-12">
      <div>
        <PageHeader title="Clusters" description="Each cluster is a folder of settings files on this computer." />
        {clusters.length === 0 && <p className="text-sm text-muted-foreground">None yet. Add your first one below.</p>}
        <ul className="grid gap-2">
          {clusters.map((cluster) => (
            <li key={cluster.name}>
              <Link href={`/${cluster.name}`} className="flex items-center gap-4 rounded-xl border bg-card px-5 py-4 transition-colors hover:bg-accent">
                <span className="min-w-0 flex-1">
                  <span className="block font-medium">{cluster.name}</span>
                  <span className="block truncate text-sm text-muted-foreground">{cluster.description || `Context ${cluster.context}`}</span>
                </span>
                <ChevronRight className="size-4 text-muted-foreground" />
              </Link>
            </li>
          ))}
        </ul>
      </div>
      <NewCluster setup={setup} />
    </main>
  )
}

function NewCluster({ setup }: { setup: Setup }) {
  const client = useQueryClient()
  const [, navigate] = useLocation()
  const contexts = useQuery({ queryKey: ["contexts"], queryFn: api.contexts })
  const [name, setName] = useState("")
  const [context, setContext] = useState("")
  const [example, setExample] = useState("")
  const create = useMutation({
    mutationFn: () => api.addCluster({ name, context, example }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["clusters"] })
      navigate(`/${name}`)
    },
  })
  const starts = [{ name: "", description: "Only the connection. Switch on what you need." }, ...setup.examples]
  return (
    <form
      className="grid gap-5 rounded-xl border bg-card p-6"
      onSubmit={(event) => {
        event.preventDefault()
        create.mutate()
      }}
    >
      <h2 className="font-semibold">Add a cluster</h2>
      <div className="grid gap-5 sm:grid-cols-2">
        <div className="grid gap-2">
          <Label htmlFor="name">Name</Label>
          <Input id="name" required pattern="[A-Za-z0-9][A-Za-z0-9._\-]*" value={name} onChange={(event) => setName(event.target.value)} />
        </div>
        <div className="grid gap-2">
          <Label htmlFor="context">Kubeconfig context</Label>
          <Input id="context" required list="contexts" value={context} onChange={(event) => setContext(event.target.value)} />
          <datalist id="contexts">
            {contexts.data?.map((option) => (
              <option key={option} value={option} />
            ))}
          </datalist>
        </div>
      </div>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-medium">Start from</legend>
        {starts.map((start) => (
          <label key={start.name} className={cn("flex cursor-pointer gap-3 rounded-lg border p-3 text-sm", example === start.name && "border-primary bg-primary/5")}>
            <input type="radio" name="example" className="mt-1 accent-primary" checked={example === start.name} onChange={() => setExample(start.name)} />
            <span>
              <span className="block font-medium">{start.name || "Empty"}</span>
              <span className="text-muted-foreground">{start.description}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {create.error && <Notice tone="error">{create.error.message}</Notice>}
      <Button type="submit" className="justify-self-start" disabled={create.isPending}>
        Add cluster
      </Button>
    </form>
  )
}
