import { JobDialog } from "@/components/JobDialog"
import { Loading, Notice } from "@/components/Page"
import { Button } from "@/components/ui/button"
import { api, type Setup } from "@/lib/api"
import { ClusterProvider, useCluster, useDrafts } from "@/lib/cluster"
import { useTheme } from "@/lib/theme"
import { Access } from "@/pages/Access"
import { Clusters } from "@/pages/Clusters"
import { ClusterSettings, Platform, Tenant, TenantDefaults, Tenants } from "@/pages/Files"
import { Operators } from "@/pages/Operators"
import { Overview } from "@/pages/Overview"
import { useQuery } from "@tanstack/react-query"
import { cn } from "cn"
import { Boxes, ChevronsUpDown, Gauge, KeyRound, Layers, Moon, Settings, Sun, Users } from "lucide-react"
import { useState } from "react"
import { Link, Route, Router, Switch, useLocation } from "wouter"
import { useHashLocation } from "wouter/use-hash-location"

export function App() {
  const { data: setup, error } = useQuery({ queryKey: ["setup"], queryFn: api.setup, staleTime: Number.POSITIVE_INFINITY })
  const drafts = useDrafts()
  if (error) return <Failure problem={error} />
  if (!setup) return <Centered />
  return (
    <Router hook={useHashLocation}>
      <Switch>
        <Route path="/">
          <Clusters setup={setup} />
        </Route>
        <Route path="/:cluster" nest>
          {({ cluster }) => <ClusterPages key={cluster} setup={setup} name={cluster ?? ""} drafts={drafts} />}
        </Route>
      </Switch>
    </Router>
  )
}

function Centered() {
  return (
    <div className="grid h-dvh place-items-center">
      <Loading />
    </div>
  )
}

function ClusterPages({ setup, name, drafts }: { setup: Setup; name: string; drafts: ReturnType<typeof useDrafts> }) {
  return (
    <ClusterProvider setup={setup} name={name} drafts={drafts} fallback={(problem) => (problem ? <Failure problem={problem} /> : <Centered />)}>
      <Shell name={name} />
    </ClusterProvider>
  )
}

function Failure({ problem }: { problem: Error }) {
  return (
    <div className="mx-auto max-w-2xl p-10">
      <Notice tone="error">{problem.message}</Notice>
    </div>
  )
}

const pages = [
  { path: "/", title: "Overview", icon: Gauge },
  { path: "/operators", title: "Operators", icon: Boxes },
  { path: "/platform", title: "Platform", icon: Layers },
  { path: "/tenants", title: "Tenants", icon: Users },
  { path: "/access", title: "Access", icon: KeyRound },
  { path: "/settings", title: "Cluster settings", icon: Settings },
]

function Shell({ name }: { name: string }) {
  const [location] = useLocation()
  const { dark, toggle } = useTheme()
  const { cluster } = useCluster()
  const { data: suggestions = {} } = useQuery({ queryKey: ["live", name, "suggestions"], queryFn: () => api.suggestions(name) })
  return (
    <div className="md:grid md:grid-cols-[15rem_minmax(0,1fr)]">
      <aside className="flex flex-col gap-4 border-b bg-card p-4 md:sticky md:top-0 md:h-dvh md:border-r md:border-b-0">
        <Link href="~/" className="flex items-center gap-3 rounded-lg px-2 py-1.5 hover:bg-accent" title="All clusters">
          <img src="/icon.svg" alt="" className="size-7" />
          <span className="min-w-0 flex-1 truncate font-medium">{name}</span>
          <ChevronsUpDown className="size-4 text-muted-foreground" />
        </Link>
        <nav className="flex gap-1 overflow-x-auto md:grid">
          {pages.map(({ path, title, icon: Icon }) => {
            const active = path === "/" ? location === "/" || location === "" : location.startsWith(path)
            return (
              <Link
                key={path}
                href={path}
                aria-current={active ? "page" : undefined}
                className={cn("flex shrink-0 items-center gap-3 rounded-lg px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-foreground", active && "bg-accent font-medium text-foreground")}
              >
                <Icon className="size-4" /> {title}
              </Link>
            )
          })}
        </nav>
        <Button variant="ghost" size="sm" className="mt-auto hidden justify-start text-muted-foreground md:flex" onClick={toggle}>
          {dark ? <Sun /> : <Moon />} {dark ? "Light" : "Dark"} theme
        </Button>
      </aside>
      <div className="flex min-h-dvh min-w-0 flex-col">
        <ActionBar />
        <main className="mx-auto w-full max-w-5xl flex-1 px-6 py-8">
          {cluster.problem && (
            <div className="mb-6">
              <Notice title="These settings can't be applied yet">{cluster.problem}</Notice>
            </div>
          )}
          <Switch>
            <Route path="/operators">
              <Operators suggestions={suggestions} />
            </Route>
            <Route path="/platform">
              <Platform suggestions={suggestions} />
            </Route>
            <Route path="/tenants">
              <Tenants />
            </Route>
            <Route path="/tenants/defaults">
              <TenantDefaults suggestions={suggestions} />
            </Route>
            <Route path="/tenants/:name">{({ name: tenant }) => <Tenant key={tenant} name={tenant ?? ""} suggestions={suggestions} />}</Route>
            <Route path="/access">
              <Access />
            </Route>
            <Route path="/settings">
              <ClusterSettings suggestions={suggestions} />
            </Route>
            <Route>
              <Overview />
            </Route>
          </Switch>
        </main>
      </div>
    </div>
  )
}

function ActionBar() {
  const { cluster, unsaved, save, discard, job, run } = useCluster()
  // An open question or a kubeconfig nobody downloaded must stay reachable.
  const pending = job !== null && (job.state === "running" || job.state === "confirm" || job.kubeconfigs.length > 0)
  const [closed, setClosed] = useState(() => (job && !pending ? job.id : ""))
  const [problem, setProblem] = useState("")
  const [busy, setBusy] = useState(false)
  const attempt = async (action: () => Promise<void>) => {
    setBusy(true)
    setProblem("")
    await action().catch((error: Error) => setProblem(error.message))
    setBusy(false)
  }
  const reopen = pending && closed === job.id
  return (
    <div className="sticky top-0 z-10 border-b bg-background/90 px-6 py-3 backdrop-blur">
      <div className="mx-auto flex max-w-5xl flex-wrap items-center gap-2">
        <p className={cn("min-w-0 flex-1 truncate text-sm", problem ? "text-destructive" : "text-muted-foreground")} role="status" title={problem || undefined}>
          {problem || (unsaved.length > 0 ? `Not saved: ${unsaved.join(", ")}` : "All changes are saved to your files")}
        </p>
        {unsaved.length > 0 && (
          <>
            <Button variant="ghost" size="sm" disabled={busy} onClick={discard}>
              Discard
            </Button>
            <Button size="sm" disabled={busy} onClick={() => void attempt(save)}>
              Save
            </Button>
          </>
        )}
        {reopen && (
          <Button size="sm" variant="outline" onClick={() => setClosed("")}>
            {job.kubeconfigs.length > 0 ? "Download the kubeconfig" : "Change in progress"}
          </Button>
        )}
        {unsaved.length === 0 && !reopen && (
          <Button size="sm" disabled={busy || cluster.problem !== ""} onClick={() => void attempt(() => run(() => api.apply(cluster.name, [])))}>
            Review and apply
          </Button>
        )}
      </div>
      {job && closed !== job.id && <JobDialog key={job.id} initial={job} onClose={() => setClosed(job.id)} />}
    </div>
  )
}
